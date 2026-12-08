package gopipe

import (
	"io/fs"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
)

func webuiTestRouter(t *testing.T, opts ...WebUIOptions) (*Engine, *gin.Engine) {
	t.Helper()
	gin.SetMode(gin.TestMode)
	eng := newTestEngine(t, nil)
	router := gin.New()
	eng.MountWebUI(router.Group("/"), opts...)
	return eng, router
}

func findWebUIAsset(t *testing.T, ext string) string {
	t.Helper()
	entries, err := fs.ReadDir(webuiSub, "assets")
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if !e.IsDir() && strings.HasSuffix(e.Name(), ext) {
			return e.Name()
		}
	}
	t.Fatalf("no %s asset in embedded webui", ext)
	return ""
}

func TestMountWebUIServesShellAssetsAndFallback(t *testing.T) {
	eng, router := webuiTestRouter(t)
	defer eng.Close()

	// SPA root.
	w := httptest.NewRecorder()
	req, _ := http.NewRequest(http.MethodGet, "/pipes/ui/", nil)
	router.ServeHTTP(w, req)
	if w.Code != http.StatusOK || !strings.Contains(w.Header().Get("Content-Type"), "text/html") {
		t.Fatalf("root: %d %q", w.Code, w.Header().Get("Content-Type"))
	}
	if !strings.Contains(w.Body.String(), `id="root"`) {
		t.Fatal("root did not serve the SPA shell")
	}

	// Real JS asset, with a JavaScript content type.
	js := findWebUIAsset(t, ".js")
	w = httptest.NewRecorder()
	req, _ = http.NewRequest(http.MethodGet, "/pipes/ui/assets/"+js, nil)
	router.ServeHTTP(w, req)
	if w.Code != http.StatusOK || !strings.Contains(w.Header().Get("Content-Type"), "javascript") {
		t.Fatalf("asset %s: %d %q", js, w.Code, w.Header().Get("Content-Type"))
	}
	if w.Body.Len() == 0 {
		t.Fatal("asset body empty")
	}

	// Client-side route falls back to index.html.
	w = httptest.NewRecorder()
	req, _ = http.NewRequest(http.MethodGet, "/pipes/ui/pipes/abc", nil)
	router.ServeHTTP(w, req)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `id="root"`) {
		t.Fatalf("SPA fallback: %d %s", w.Code, w.Body.String())
	}
}

func TestMountWebUICustomPath(t *testing.T) {
	eng, router := webuiTestRouter(t, WebUIOptions{Path: "custom/ui"})
	defer eng.Close()

	w := httptest.NewRecorder()
	req, _ := http.NewRequest(http.MethodGet, "/custom/ui/", nil)
	router.ServeHTTP(w, req)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `id="root"`) {
		t.Fatalf("custom mount: %d %s", w.Code, w.Body.String())
	}
}

func TestMountWebUIAlongsideAPI(t *testing.T) {
	gin.SetMode(gin.TestMode)
	eng := newTestEngine(t, nil)
	defer eng.Close()
	router := gin.New()
	eng.RegisterRoutes(router.Group("/"), RouteOptions{})
	eng.MountWebUI(router.Group("/"))

	// API still responds.
	w := httptest.NewRecorder()
	req, _ := http.NewRequest(http.MethodGet, "/pipes", nil)
	router.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("API regressed: %d %s", w.Code, w.Body.String())
	}

	// UI responds from a sibling path.
	w = httptest.NewRecorder()
	req, _ = http.NewRequest(http.MethodGet, "/pipes/ui/", nil)
	router.ServeHTTP(w, req)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `id="root"`) {
		t.Fatalf("UI alongside API: %d %s", w.Code, w.Body.String())
	}
}

// The built bundle must call every admin endpoint the UI drives. This keeps a
// future UI rebuild from silently dropping a screen's API wiring.
func TestWebUIBundleCallsAdminAPI(t *testing.T) {
	js := findWebUIAsset(t, ".js")
	data, err := fs.ReadFile(webuiSub, "assets/"+js)
	if err != nil {
		t.Fatal(err)
	}
	for _, fragment := range []string{"/runs", "/definition", "/audit", "/enable", "/disable", "/run"} {
		if !strings.Contains(string(data), fragment) {
			t.Errorf("bundle missing API call %q", fragment)
		}
	}
}
