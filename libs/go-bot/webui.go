package gobot

import (
	"io/fs"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
)

// WebUIOptions configures the embedded UI mount.
type WebUIOptions struct {
	// Path is group-relative. Default comes from Controller.WebUIPath ("bots/ui").
	Path string
}

// MountWebUI serves the embedded SPA. It is opt-in: pass the same root router
// group used for the management routes. Real assets are served from the
// embedded FS; any other path falls back to index.html for client-side routing.
func (s *Service) MountWebUI(rg *gin.RouterGroup, opts ...WebUIOptions) {
	path := s.opts.Controller.WebUIPath
	if path == "" {
		path = "bots/ui"
	}
	if len(opts) > 0 && opts[0].Path != "" {
		path = opts[0].Path
	}
	grp := rg.Group(path)
	files := http.FileServer(http.FS(webuiSub))

	grp.GET("/*path", func(c *gin.Context) {
		requested := strings.TrimPrefix(c.Param("path"), "/")
		if requested != "" && !strings.Contains(requested, "..") {
			if info, err := fs.Stat(webuiSub, requested); err == nil && !info.IsDir() {
				c.Request.URL.Path = "/" + requested
				files.ServeHTTP(c.Writer, c.Request)
				return
			}
		}
		if len(webuiIndex) == 0 {
			c.Status(http.StatusInternalServerError)
			return
		}
		c.Data(http.StatusOK, "text/html; charset=utf-8", webuiIndex)
	})
}
