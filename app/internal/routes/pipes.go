package routes

import (
	"net/http"

	"github.com/gin-gonic/gin"
	gopipe "github.com/nigussolomon/go-util/libs/go-pipe"
)

// registerPipes attaches go-pipe's JWT-gated admin API and public UI, plus a
// root redirect so the embedded console is discoverable from the demo root.
func registerPipes(router *gin.Engine, api *gin.RouterGroup, d Deps) {
	if d.Pipe == nil {
		return
	}
	authed := api.Group("", d.Auth.JWTMiddleware())
	d.Pipe.RegisterRoutes(authed, gopipe.RouteOptions{})
	d.Pipe.MountWebUI(api)
	router.GET("/", func(c *gin.Context) {
		c.Redirect(http.StatusFound, "/api/pipes/ui/")
	})
}
