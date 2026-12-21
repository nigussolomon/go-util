package routes

import (
	"net/http"

	"github.com/gin-gonic/gin"
	goaudit "github.com/nigussolomon/go-util/libs/go-audit"
	gocrud "github.com/nigussolomon/go-util/libs/go-crud"
	goerror "github.com/nigussolomon/go-util/libs/go-error"
)

// registerAudit installs the admin-only, unscoped audit trail. Unlike
// /api/<resource>/auditlogs (scoped to one resource by go-crud), this returns
// every entity's events — including auth — from one endpoint.
func registerAudit(api *gin.RouterGroup, d Deps) {
	api.GET("/observability/metrics", d.Auth.JWTMiddleware(), d.Auth.Require("admin.access"), goaudit.PrometheusMetricsHandler(d.Prometheus))
	api.GET("/observability/stream", d.Auth.JWTMiddleware(), d.Auth.Require("admin.access"), goaudit.ObservabilityStreamHandler(d.Prometheus, d.Telemetry))
	api.GET("/auditlogs", d.Auth.JWTMiddleware(), d.Auth.Require("admin.access"), func(c *gin.Context) {
		var query gocrud.AuditLogQuery
		if err := c.ShouldBindQuery(&query); err != nil {
			c.Error(goerror.Keyed(http.StatusBadRequest, goerror.CRUDInvalidFilter, nil))
			c.Abort()
			return
		}
		result, err := d.Audit.FindAll(query)
		if err != nil {
			c.Error(err)
			c.Abort()
			return
		}
		c.JSON(http.StatusOK, gin.H{
			"message": "Fetched audit logs",
			"data":    result.Data,
			"meta":    result.Meta,
			"status":  "success",
		})
	})

	api.GET("/auditlogs/filters", d.Auth.JWTMiddleware(), d.Auth.Require("admin.access"), func(c *gin.Context) {
		filters, err := d.Audit.DistinctFilters()
		if err != nil {
			c.Error(err)
			c.Abort()
			return
		}
		c.JSON(http.StatusOK, gin.H{
			"message": "Fetched audit filters",
			"data":    filters,
			"status":  "success",
		})
	})
}
