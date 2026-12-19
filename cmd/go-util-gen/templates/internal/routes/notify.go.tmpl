package routes

import "github.com/gin-gonic/gin"

// registerNotify wires the go-notify endpoints and, when configured, its
// WebSocket stream under /api.
func registerNotify(api *gin.RouterGroup, d Deps) {
	if d.Notify == nil {
		return
	}
	group := api.Group("", d.Auth.JWTMiddleware())
	d.Notify.RegisterRoutes(group)
	d.Notify.RegisterSocket(api)
}
