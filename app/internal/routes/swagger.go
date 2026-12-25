package routes

import (
	"github.com/gin-gonic/gin"
	swaggerFiles "github.com/swaggo/files"
	ginSwagger "github.com/swaggo/gin-swagger"
)

// registerSwagger serves the generated Swagger UI when enabled.
func registerSwagger(router *gin.Engine, d Deps) {
	if !d.Config.Debug && !d.Config.EnableSwagger {
		return
	}
	// Keep the Authorize token across page refreshes in dev only. Swagger UI writes
	// it to browser localStorage; non-dev environments always opt out.
	persist := d.Config.AppEnv == "dev" || d.Config.AppEnv == "development"
	router.GET("/swagger/*any", ginSwagger.WrapHandler(swaggerFiles.Handler,
		ginSwagger.PersistAuthorization(persist)))
}
