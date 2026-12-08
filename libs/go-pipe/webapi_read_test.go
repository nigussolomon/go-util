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

func newReadAPI(t *testing.T) (*Engine, *gin.Engine) {
	t.Helper()
	gin.SetMode(gin.TestMode)
	eng := newTestEngine(t, nil)
	router := gin.New()
	eng.RegisterRoutes(router.Group("/"), RouteOptions{})
	return eng, router
}

func csvTestDefinition(t *testing.T) PipeDefinition {
	t.Helper()
	csv := writeCSV(t, "id,name\n1,Ann\n")
	return mustParse(t, strings.Replace(tEngineCSV, "__PATH__", csv, 1))
}

// Phase 0: GET /pipes/:id returns a single pipe and 404 for an unknown id.
func TestGetPipeRoute(t *testing.T) {
	eng, router := newReadAPI(t)
	defer eng.Close()

	def := csvTestDefinition(t)
	pipe, err := eng.Register(context.Background(), def)
	if err != nil {
		t.Fatal(err)
	}

	w := httptest.NewRecorder()
	req, _ := http.NewRequest(http.MethodGet, "/pipes/"+pipe.ID, nil)
	router.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", w.Code, w.Body.String())
	}
	var got Pipe
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got.ID != pipe.ID || got.Name != def.Name || got.Version != pipe.Version || got.Status != "disabled" {
		t.Fatalf("unexpected pipe: %+v (want %+v)", got, pipe)
	}

	w = httptest.NewRecorder()
	req, _ = http.NewRequest(http.MethodGet, "/pipes/does-not-exist", nil)
	router.ServeHTTP(w, req)
	if w.Code != http.StatusNotFound {
		t.Fatalf("unknown pipe: expected 404, got %d", w.Code)
	}
}

// Phase 0: GET /pipes/:id/runs returns an ordered run list with counts.
func TestListRunsRoute(t *testing.T) {
	eng, router := newReadAPI(t)
	defer eng.Close()

	def := csvTestDefinition(t)
	pipe, err := eng.Register(context.Background(), def)
	if err != nil {
		t.Fatal(err)
	}
	if err := eng.Enable(context.Background(), pipe.ID); err != nil {
		t.Fatal(err)
	}
	first, err := eng.Run(context.Background(), pipe.ID)
	if err != nil {
		t.Fatal(err)
	}
	second, err := eng.Run(context.Background(), pipe.ID)
	if err != nil {
		t.Fatal(err)
	}

	w := httptest.NewRecorder()
	req, _ := http.NewRequest(http.MethodGet, "/pipes/"+pipe.ID+"/runs", nil)
	router.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", w.Code, w.Body.String())
	}
	var body struct {
		Runs []Run `json:"runs"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if len(body.Runs) != 2 {
		t.Fatalf("expected 2 runs, got %d", len(body.Runs))
	}
	// Newest first, and each run carries only counts/metadata.
	if body.Runs[0].ID != second.ID || body.Runs[1].ID != first.ID {
		t.Fatalf("runs not newest-first: %+v", body.Runs)
	}
	if body.Runs[0].Counts.Written != 1 || body.Runs[0].PipeID != pipe.ID {
		t.Fatalf("unexpected run: %+v", body.Runs[0])
	}

	w = httptest.NewRecorder()
	req, _ = http.NewRequest(http.MethodGet, "/pipes/does-not-exist/runs", nil)
	router.ServeHTTP(w, req)
	if w.Code != http.StatusNotFound {
		t.Fatalf("unknown pipe runs: expected 404, got %d", w.Code)
	}
}

// Phase 0: GET /pipes/:id/definition returns the stored definition as JSON.
func TestGetDefinitionRoute(t *testing.T) {
	eng, router := newReadAPI(t)
	defer eng.Close()

	def := csvTestDefinition(t)
	pipe, err := eng.Register(context.Background(), def)
	if err != nil {
		t.Fatal(err)
	}

	w := httptest.NewRecorder()
	req, _ := http.NewRequest(http.MethodGet, "/pipes/"+pipe.ID+"/definition", nil)
	router.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", w.Code, w.Body.String())
	}
	var got PipeDefinition
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got.Name != def.Name || got.Version != 1 || got.Source.Type != "csv" ||
		len(got.Schema.Fields) != len(def.Schema.Fields) {
		t.Fatalf("unexpected definition: %+v", got)
	}

	w = httptest.NewRecorder()
	req, _ = http.NewRequest(http.MethodGet, "/pipes/does-not-exist/definition", nil)
	router.ServeHTTP(w, req)
	if w.Code != http.StatusNotFound {
		t.Fatalf("unknown pipe definition: expected 404, got %d", w.Code)
	}
}

// Editing a pipe's definition bumps the version and preserves its enabled status.
func TestUpdateDefinitionRoute(t *testing.T) {
	eng, router := newReadAPI(t)
	defer eng.Close()

	def := csvTestDefinition(t)
	pipe, err := eng.Register(context.Background(), def)
	if err != nil {
		t.Fatal(err)
	}
	if err := eng.Enable(context.Background(), pipe.ID); err != nil {
		t.Fatal(err)
	}

	// Change the landing table.
	edited := def
	edited.Mapping.Target.Table = "stg_csv_edited"

	w := httptest.NewRecorder()
	body, _ := json.Marshal(edited)
	req, _ := http.NewRequest(http.MethodPut, "/pipes/"+pipe.ID+"/definition", bytes.NewReader(body))
	router.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("update: %d %s", w.Code, w.Body.String())
	}
	var updated Pipe
	if err := json.Unmarshal(w.Body.Bytes(), &updated); err != nil {
		t.Fatal(err)
	}
	if updated.ID != pipe.ID || updated.Version != 2 || updated.Status != "enabled" {
		t.Fatalf("unexpected updated pipe: %+v", updated)
	}

	// The stored definition reflects the edit.
	w = httptest.NewRecorder()
	req, _ = http.NewRequest(http.MethodGet, "/pipes/"+pipe.ID+"/definition", nil)
	router.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("get definition: %d", w.Code)
	}
	var got PipeDefinition
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got.Mapping.Target.Table != "stg_csv_edited" || got.Version != 1 {
		t.Fatalf("definition not updated: %+v", got)
	}

	// Invalid definition is rejected without changing the version.
	w = httptest.NewRecorder()
	req, _ = http.NewRequest(http.MethodPut, "/pipes/"+pipe.ID+"/definition", strings.NewReader("version: 99\n"))
	router.ServeHTTP(w, req)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("invalid update: expected 400, got %d", w.Code)
	}
	check, err := eng.GetPipe(context.Background(), pipe.ID)
	if err != nil || check.Version != 2 {
		t.Fatalf("version changed on invalid update: %+v %v", check, err)
	}

	// Unknown pipe is a 404.
	w = httptest.NewRecorder()
	req, _ = http.NewRequest(http.MethodPut, "/pipes/missing/definition", bytes.NewReader(body))
	router.ServeHTTP(w, req)
	if w.Code != http.StatusNotFound {
		t.Fatalf("missing pipe update: expected 404, got %d", w.Code)
	}
}
