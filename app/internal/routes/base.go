package routes

import (
	"context"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
)

// registerBase installs the root info and health endpoints. Root is a plain
// JSON response — it deliberately does not redirect to any admin UI.
func registerBase(router *gin.Engine, api *gin.RouterGroup, d Deps) {
	router.GET("/", func(c *gin.Context) {
		info := gin.H{
			"name":   "go-util-demo",
			"status": "ok",
			"health": "/api/health",
		}
		info["swagger"] = "/swagger/index.html"
		if d.Pipe != nil {
			info["pipes"] = "/api/pipes/ui/"
		}
		info["notify"] = "/api/notify"
		if d.Bot != nil {
			info["bots"] = "/api/bots/ui/"
		}
		c.JSON(http.StatusOK, info)
	})
	api.GET("/health", func(c *gin.Context) {
		if sqlDB, err := d.DB.DB(); err == nil {
			pingCtx, cancel := context.WithTimeout(c.Request.Context(), 2*time.Second)
			defer cancel()
			if err := sqlDB.PingContext(pingCtx); err != nil {
				c.JSON(http.StatusServiceUnavailable, gin.H{"status": "degraded"})
				return
			}
		}
		pipesEnabled := false
		pipesEnabled = d.Pipe != nil
		botsEnabled := false
		botsEnabled = d.Bot != nil
		c.JSON(http.StatusOK, gin.H{
			"status": "ok",
			"features": gin.H{
				"pipes": pipesEnabled,
				"bots":  botsEnabled,
			},
		})
	})
}
