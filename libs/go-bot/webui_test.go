package gobot

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
)

func webUIRouter(t *testing.T) *gin.Engine {
	t.Helper()
	service, _, _ := newTestService(t)
	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.Group("/api")
	service.MountWebUI(router.Group("/api"))
	return router
}

func TestWebUIMountServesIndexAndAssets(t *testing.T) {
	router := webUIRouter(t)
	req := httptest.NewRequest(http.MethodGet, "/api/bots/ui/", nil)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "go-bot") {
		t.Fatalf("index: %d %s", rec.Code, rec.Body.String()[:min(120, rec.Body.Len())])
	}

	req = httptest.NewRequest(http.MethodGet, "/api/bots/ui/assets/", nil)
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "<div id=\"root\">") || strings.Contains(rec.Body.String(), "<pre>") {
		t.Fatalf("directory path should fall back to SPA index, not directory listing: %d %s", rec.Code, rec.Body.String()[:min(120, rec.Body.Len())])
	}
}

func TestWebUISPAFallbackAndTraversalGuard(t *testing.T) {
	router := webUIRouter(t)
	for _, path := range []string{"/api/bots/ui/bots/abc", "/api/bots/ui/unknown-route"} {
		req := httptest.NewRequest(http.MethodGet, path, nil)
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "<div id=\"root\">") {
			t.Fatalf("fallback %s: %d", path, rec.Code)
		}
	}
	req := httptest.NewRequest(http.MethodGet, "/api/bots/ui/../../etc/passwd", nil)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || strings.Contains(rec.Body.String(), "root:") {
		t.Fatalf("traversal guard failed: %d %s", rec.Code, rec.Body.String())
	}
}

func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}
