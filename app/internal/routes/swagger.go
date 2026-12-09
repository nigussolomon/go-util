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
	router.GET("/swagger/*any", ginSwagger.WrapHandler(swaggerFiles.Handler,
		ginSwagger.PersistAuthorization(d.Config.Debug)))
}
