package gopipe

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
)

func projectEngine(t *testing.T, auth Authorizer) (*Engine, *gin.Engine) {
	t.Helper()
	gin.SetMode(gin.TestMode)
	sink := &captureSink{}
	eng, err := New(Options{
		DataDB: newDB(t, "data"), ControlDB: newDB(t, "control"),
		AuditSink: sink, Secrets: fakeSecrets{"secret:PIPE_SECRET_KEY": "bootstrap"},
		Authorizer: auth, Controller: &ControllerOptions{Path: "pipes"},
	})
	if err != nil {
		t.Fatal(err)
	}
	router := gin.New()
	eng.RegisterRoutes(router.Group("/"), RouteOptions{})
	return eng, router
}

func TestProjectCRUDAndAssignment(t *testing.T) {
	eng, router := projectEngine(t, nil)
	defer eng.Close()

	body, _ := json.Marshal(map[string]string{"name": "Analytics", "description": "training data", "color": "#8b95e8"})
	w := httptest.NewRecorder()
	req, _ := http.NewRequest(http.MethodPost, "/projects", bytes.NewReader(body))
	router.ServeHTTP(w, req)
	if w.Code != http.StatusCreated {
		t.Fatalf("create: %d %s", w.Code, w.Body.String())
	}
	var project ProjectInfo
	if err := json.Unmarshal(w.Body.Bytes(), &project); err != nil {
		t.Fatal(err)
	}
	if project.Name != "Analytics" || project.ID == "" {
		t.Fatalf("project=%+v", project)
	}

	// Register a pipe and assign it.
	def := mustParse(t, `
version: 1
name: p1
source: {type: csv, connection: {path: /tmp/x.csv, hasHeader: true}}
schema: {fields: [{name: id, type: string, key: natural}]}
mapping:
  target: {table: t}
  identity: {remote: id, local: id}
  fields: [{remote: id, local: id, type: string}]
`)
	pipe, err := eng.Register(context.Background(), def)
	if err != nil {
		t.Fatal(err)
	}

	assignBody, _ := json.Marshal(map[string]string{"projectId": project.ID})
	w = httptest.NewRecorder()
	req, _ = http.NewRequest(http.MethodPut, "/pipes/"+pipe.ID+"/project", bytes.NewReader(assignBody))
	router.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("assign: %d %s", w.Code, w.Body.String())
	}
	var assigned Pipe
	if err := json.Unmarshal(w.Body.Bytes(), &assigned); err != nil {
		t.Fatal(err)
	}
	if assigned.ProjectID != project.ID {
		t.Fatalf("assigned.ProjectID=%q", assigned.ProjectID)
	}

	// Project list reflects the pipe count.
	w = httptest.NewRecorder()
	req, _ = http.NewRequest(http.MethodGet, "/projects", nil)
	router.ServeHTTP(w, req)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"PipeCount":1`) {
		t.Fatalf("list: %d %s", w.Code, w.Body.String())
	}

	// Filtered pipe list.
	w = httptest.NewRecorder()
	req, _ = http.NewRequest(http.MethodGet, "/pipes?projectId="+project.ID, nil)
	router.ServeHTTP(w, req)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "p1") {
		t.Fatalf("filter: %d %s", w.Code, w.Body.String())
	}

	// Delete unassigns the pipe, never deletes it.
	w = httptest.NewRecorder()
	req, _ = http.NewRequest(http.MethodDelete, "/projects/"+project.ID, nil)
	router.ServeHTTP(w, req)
	if w.Code != http.StatusNoContent {
		t.Fatalf("delete: %d %s", w.Code, w.Body.String())
	}
	check, err := eng.GetPipe(context.Background(), pipe.ID)
	if err != nil || check.ProjectID != "" {
		t.Fatalf("pipe after project delete: %+v %v", check, err)
	}

	// Audit: actions only, no payload.
	_ = eng.Close()
	sink := eng.opts.AuditSink.(*captureSink)
	for _, action := range []string{"project.created", "project.deleted", "pipe.project.assigned"} {
		if _, ok := sink.find(action); !ok {
			t.Fatalf("missing audit action %q", action)
		}
	}
}

func TestProjectPermissionGate(t *testing.T) {
	eng, router := projectEngine(t, fakeAuthorizer{deny: map[string]bool{PermProjectsRead: true}})
	defer eng.Close()
	w := httptest.NewRecorder()
	req, _ := http.NewRequest(http.MethodGet, "/projects", nil)
	router.ServeHTTP(w, req)
	if w.Code != http.StatusForbidden {
		t.Fatalf("expected 403, got %d", w.Code)
	}
}
