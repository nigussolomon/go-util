// Package routes groups the demo API's route registration by controller, so
// app.New only wires services and delegates all HTTP surface here.
package routes

import (
	"github.com/nigussolomon/go-util-demo/internal/app/modules/posts"
	"github.com/nigussolomon/go-util-demo/internal/config"

	"github.com/gin-gonic/gin"
	goauth "github.com/nigussolomon/go-util/libs/go-auth"
	gocrud "github.com/nigussolomon/go-util/libs/go-crud"
	gofile "github.com/nigussolomon/go-util/libs/go-file"
	gopipe "github.com/nigussolomon/go-util/libs/go-pipe"
	"gorm.io/gorm"
)

// Deps carries the wired services each route file needs.
type Deps struct {
	Config      config.Config
	DB          *gorm.DB
	Auth        *goauth.Service
	Audit       *gocrud.AuditService
	Posts       *posts.Controller
	Files       *gofile.Service
	Pipe        *gopipe.Engine
	Permissions map[string]string
}

// Register attaches every route group to the given router under /api.
func Register(router *gin.Engine, d Deps) {
	api := router.Group("/api")
	registerBase(api, d)
	registerAuth(api, d)
	registerPosts(api, d)
	registerFiles(api, d)
	registerPipes(router, api, d)
	registerAudit(api, d)
	registerSwagger(router, d)
}
