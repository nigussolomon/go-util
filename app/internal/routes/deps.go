// Package routes groups the demo API's route registration by controller, so
// app.New only wires services and delegates all HTTP surface here.
package routes

import (
	"github.com/nigussolomon/go-util-demo/internal/app/modules/posts"
	"github.com/nigussolomon/go-util-demo/internal/config"

	"github.com/gin-gonic/gin"
	goaudit "github.com/nigussolomon/go-util/libs/go-audit"
	goauth "github.com/nigussolomon/go-util/libs/go-auth"
	gobot "github.com/nigussolomon/go-util/libs/go-bot"
	gocrud "github.com/nigussolomon/go-util/libs/go-crud"
	gofile "github.com/nigussolomon/go-util/libs/go-file"
	gonotify "github.com/nigussolomon/go-util/libs/go-notify"
	gopipe "github.com/nigussolomon/go-util/libs/go-pipe"
	"gorm.io/gorm"
)

// Deps carries the wired services each route file needs.
type Deps struct {
	Config      config.Config
	DB          *gorm.DB
	Auth        *goauth.Service
	Audit       *gocrud.AuditService
	Prometheus  *goaudit.PrometheusClient
	Telemetry   *goaudit.Telemetry
	Posts       *posts.Controller
	Files       *gofile.Service
	Notify      *gonotify.Service
	Pipe        *gopipe.Engine
	Bot         *gobot.Service
	Permissions map[string]string
	Generated   GeneratedDeps
}

// requireOrPass applies a permission check when one was resolved; otherwise it
// leaves the request to the group-level JWT middleware.
func requireOrPass(d Deps, permission string) gin.HandlerFunc {
	if permission == "" {
		return func(c *gin.Context) { c.Next() }
	}
	return d.Auth.Require(permission)
}

// DepsEnd keeps the struct above readable; no-op marker for generated docs.

// Register attaches every route group to the given router under /api.
func Register(router *gin.Engine, d Deps) {
	api := router.Group("/api")
	registerBase(router, api, d)
	registerAuth(api, d)
	registerPosts(api, d)
	registerGeneratedModules(api, d)
	registerFiles(api, d)
	registerNotify(api, d)
	registerPipes(api, d)
	registerBots(api, d)
	registerAudit(api, d)
	registerSwagger(router, d)
}
