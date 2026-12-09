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

func newDataAPI(t *testing.T, auth Authorizer) (*Engine, *gin.Engine) {
	t.Helper()
	gin.SetMode(gin.TestMode)
	db := newDB(t, "data-api")
	db.Exec(`CREATE TABLE accounts (id TEXT PRIMARY KEY, name TEXT, cents BIGINT)`)
	db.Exec(`INSERT INTO accounts VALUES ('a', 'Ann', 1250), ('b', 'Bob', 9999)`)
	eng, err := New(Options{
		DataDB: db, ControlDB: newDB(t, "control-api"), AuditSink: &captureSink{},
		Secrets:    fakeSecrets{"secret:PIPE_SECRET_KEY": "bootstrap"},
		Authorizer: auth, Controller: &ControllerOptions{Path: "pipes"},
	})
	if err != nil {
		t.Fatal(err)
	}
	router := gin.New()
	eng.RegisterRoutes(router.Group("/"), RouteOptions{})
	return eng, router
}

func TestDataExplorerRoutes(t *testing.T) {
	eng, router := newDataAPI(t, nil)
	defer eng.Close()

	// tables
	w := httptest.NewRecorder()
	req, _ := http.NewRequest(http.MethodGet, "/data/tables", nil)
	router.ServeHTTP(w, req)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "accounts") {
		t.Fatalf("tables: %d %s", w.Code, w.Body.String())
	}

	// schema
	w = httptest.NewRecorder()
	req, _ = http.NewRequest(http.MethodGet, "/data/tables/accounts/schema", nil)
	router.ServeHTTP(w, req)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "cents") {
		t.Fatalf("schema: %d %s", w.Code, w.Body.String())
	}

	// rows
	w = httptest.NewRecorder()
	req, _ = http.NewRequest(http.MethodGet, "/data/tables/accounts/rows?limit=10&orderBy=id&order=ASC", nil)
	router.ServeHTTP(w, req)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "Ann") {
		t.Fatalf("rows: %d %s", w.Code, w.Body.String())
	}

	// query
	body, _ := json.Marshal(map[string]string{"sql": "SELECT name, cents FROM accounts ORDER BY cents"})
	w = httptest.NewRecorder()
	req, _ = http.NewRequest(http.MethodPost, "/data/query", bytes.NewReader(body))
	router.ServeHTTP(w, req)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "Bob") {
		t.Fatalf("query: %d %s", w.Code, w.Body.String())
	}

	// rejected write
	body, _ = json.Marshal(map[string]string{"sql": "DROP TABLE accounts"})
	w = httptest.NewRecorder()
	req, _ = http.NewRequest(http.MethodPost, "/data/query", bytes.NewReader(body))
	router.ServeHTTP(w, req)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("DROP should be rejected: %d %s", w.Code, w.Body.String())
	}
	var check int64
	eng.opts.DataDB.Table("accounts").Count(&check)
	if check != 2 {
		t.Fatalf("data changed after rejected query: %d", check)
	}

	// audit: action + hash only, no query text or result values
	_ = eng.Close()
	audit := eng.opts.AuditSink
	if s, ok := audit.(*captureSink); ok {
		found := false
		for _, r := range s.records() {
			if r.Action == "data.query.ran" {
				found = true
				detailsJSON, _ := json.Marshal(r.Details)
				if len(r.EntityID) != 64 || strings.Contains(string(detailsJSON), "Bob") ||
					strings.Contains(string(detailsJSON), "SELECT") {
					t.Fatalf("audit leaked query/data: %+v", r)
				}
			}
		}
		if !found {
			t.Fatal("data.query.ran was not audited")
		}
	}
}

func TestDataExplorerPermissionGate(t *testing.T) {
	eng, router := newDataAPI(t, fakeAuthorizer{deny: map[string]bool{PermDataRead: true}})
	defer eng.Close()
	w := httptest.NewRecorder()
	req, _ := http.NewRequest(http.MethodGet, "/data/tables", nil)
	router.ServeHTTP(w, req)
	if w.Code != http.StatusForbidden {
		t.Fatalf("expected 403, got %d", w.Code)
	}
	_ = context.Background // keep context import used if refactored
}
