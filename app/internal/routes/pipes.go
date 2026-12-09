package routes

import (
	"github.com/gin-gonic/gin"
	gopipe "github.com/nigussolomon/go-util/libs/go-pipe"
)

// registerPipes attaches go-pipe's JWT-gated admin API and public UI. The UI
// is linked from the root JSON response but is not force-redirected to.
func registerPipes(api *gin.RouterGroup, d Deps) {
	if d.Pipe == nil {
		return
	}
	authed := api.Group("", d.Auth.JWTMiddleware())
	d.Pipe.RegisterRoutes(authed, gopipe.RouteOptions{})
	d.Pipe.MountWebUI(api)
}
