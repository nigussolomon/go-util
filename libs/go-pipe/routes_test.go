package gopipe

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
)

// fakeAuthorizer denies permissions present in its deny set; otherwise allows.
type fakeAuthorizer struct {
	deny map[string]bool
}

func (f fakeAuthorizer) Require(perm string) gin.HandlerFunc {
	return func(c *gin.Context) {
		if f.deny[perm] {
			c.AbortWithStatus(http.StatusForbidden)
			return
		}
		c.Next()
	}
}

func newTestEngine(t *testing.T, auth Authorizer) *Engine {
	t.Helper()
	dir := t.TempDir()
	dataDB, err := gorm.Open(sqlite.Open(filepath.Join(dir, "data.db")), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	controlDB, err := gorm.Open(sqlite.Open(filepath.Join(dir, "control.db")), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	eng, err := New(Options{
		DataDB:     dataDB,
		ControlDB:  controlDB,
		AuditSink:  &captureSink{},
		Secrets:    fakeSecrets{},
		Authorizer: auth,
		Controller: &ControllerOptions{Path: "pipes", Permissions: PipePermissions{
			List:   "pipe:list",
			Upload: "pipe:upload",
			Run:    "pipe:run",
		}},
	})
	if err != nil {
		t.Fatal(err)
	}
	return eng
}

func TestRoutesPermissionGateDenies(t *testing.T) {
	gin.SetMode(gin.TestMode)
	eng := newTestEngine(t, fakeAuthorizer{deny: map[string]bool{"pipe:list": true}})
	r := gin.New()
	eng.RegisterRoutes(r.Group("/"), RouteOptions{})

	w := httptest.NewRecorder()
	req, _ := http.NewRequest(http.MethodGet, "/pipes", nil)
	r.ServeHTTP(w, req)
	if w.Code != http.StatusForbidden {
		t.Fatalf("expected 403 when permission denied, got %d", w.Code)
	}
}

func TestRoutesPermissionGateAllows(t *testing.T) {
	gin.SetMode(gin.TestMode)
	eng := newTestEngine(t, fakeAuthorizer{})
	r := gin.New()
	eng.RegisterRoutes(r.Group("/"), RouteOptions{})

	w := httptest.NewRecorder()
	req, _ := http.NewRequest(http.MethodGet, "/pipes", nil)
	r.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("expected 200 when allowed, got %d", w.Code)
	}
}

func TestRoutesUploadValidatesBeforeRegistering(t *testing.T) {
	gin.SetMode(gin.TestMode)
	eng := newTestEngine(t, fakeAuthorizer{})
	r := gin.New()
	eng.RegisterRoutes(r.Group("/"), RouteOptions{})

	// Invalid definition must be rejected with 400 and never registered.
	w := httptest.NewRecorder()
	req, _ := http.NewRequest(http.MethodPost, "/pipes", bytes.NewBufferString("version: 99\nname: x\n"))
	r.ServeHTTP(w, req)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for invalid definition, got %d", w.Code)
	}
	list, _ := eng.List(nil)
	if len(list) != 0 {
		t.Fatalf("invalid upload must not register a pipe")
	}

	// Valid definition registers (201).
	w = httptest.NewRecorder()
	req, _ = http.NewRequest(http.MethodPost, "/pipes", bytes.NewBufferString(validYAML))
	r.ServeHTTP(w, req)
	if w.Code != http.StatusCreated {
		t.Fatalf("expected 201 for valid definition, got %d", w.Code)
	}
	list, _ = eng.List(nil)
	if len(list) != 1 {
		t.Fatalf("expected 1 registered pipe, got %d", len(list))
	}
}
