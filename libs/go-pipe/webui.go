package gopipe

import (
	"io/fs"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
)

// WebUIOptions configures the embedded UI mount.
type WebUIOptions struct {
	// Path is the group-relative path for the UI. Default "pipes/ui", so passing
	// the root router group used with RegisterRoutes yields /pipes/ui/.
	Path string
}

// MountWebUI serves the embedded React SPA. It is opt-in: call it with the same
// root router group used for RegisterRoutes to expose the UI alongside the API.
// Asset paths are served from the embedded FS; any other path falls back to
// index.html so client-side routing survives a refresh.
func (e *Engine) MountWebUI(rg *gin.RouterGroup, opts ...WebUIOptions) {
	path := "pipes/ui"
	if len(opts) > 0 && opts[0].Path != "" {
		path = opts[0].Path
	}
	grp := rg.Group(path)
	files := http.FileServer(http.FS(webuiSub))

	grp.GET("/*path", func(c *gin.Context) {
		requested := strings.TrimPrefix(c.Param("path"), "/")
		// Serve a real asset when one exists. The traversal guard is belt-and-
		// braces; http.FS also rejects invalid paths.
		if requested != "" && !strings.Contains(requested, "..") {
			if _, err := fs.Stat(webuiSub, requested); err == nil {
				c.Request.URL.Path = "/" + requested
				files.ServeHTTP(c.Writer, c.Request)
				return
			}
		}
		// SPA fallback: unknown paths render the app shell.
		if len(webuiIndex) == 0 {
			c.Status(http.StatusInternalServerError)
			return
		}
		c.Data(http.StatusOK, "text/html; charset=utf-8", webuiIndex)
	})
}
