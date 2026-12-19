package routes

import "github.com/gin-gonic/gin"

// registerBots attaches go-bot's public webhook route, go-auth-guarded
// management/ops API, and embedded UI. The UI is linked from the root response.
func registerBots(api *gin.RouterGroup, d Deps) {
	if d.Bot == nil {
		return
	}
	authed := api.Group("", d.Auth.JWTMiddleware())
	d.Bot.RegisterManagementRoutes(authed)
	d.Bot.RegisterWebhookRoutes(api)
	d.Bot.MountWebUI(api)
}
