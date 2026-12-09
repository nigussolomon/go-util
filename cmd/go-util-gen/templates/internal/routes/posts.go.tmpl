package routes

import (
	"github.com/gin-gonic/gin"
)

// requireOrPass applies a permission check when one was resolved; otherwise it
// leaves the request to the group-level JWT middleware (mirrors go-crud's
// permissionFor behavior for endpoints with no configured permission).
func requireOrPass(d Deps, permission string) gin.HandlerFunc {
	if permission == "" {
		return func(c *gin.Context) { c.Next() }
	}
	return d.Auth.Require(permission)
}

// registerPosts wires the swagger-annotated PostController to go-crud's handlers.
func registerPosts(api *gin.RouterGroup, d Deps) {
	group := api.Group("/posts", d.Auth.JWTMiddleware())
	p := d.Posts
	perm := d.Permissions

	group.GET("", requireOrPass(d, perm["findAll"]), p.List)
	group.POST("", requireOrPass(d, perm["create"]), p.Create)
	group.GET("/mine", requireOrPass(d, perm["findMine"]), p.ListMine)
	group.GET("/auditlogs", requireOrPass(d, perm["findAuditLogs"]), p.AuditLogs)
	group.POST("/:id/status", requireOrPass(d, perm["changeStatus"]), p.ChangeStatus)
	group.GET("/:id/approval", requireOrPass(d, perm["getApproval"]), p.GetApproval)
	group.POST("/:id/approval/submit", requireOrPass(d, perm["submitApproval"]), p.SubmitApproval)
	group.POST("/:id/approval/approve", requireOrPass(d, perm["approveApproval"]), p.ApproveApproval)
	group.POST("/:id/approval/reject", requireOrPass(d, perm["rejectApproval"]), p.RejectApproval)
	group.POST("/:id/approval/request-modification", requireOrPass(d, perm["requestModification"]), p.RequestModification)
	group.POST("/:id/approval/resubmit", requireOrPass(d, perm["resubmitApproval"]), p.ResubmitApproval)
	group.GET("/:id", requireOrPass(d, perm["findOne"]), p.GetOne)
	group.PATCH("/:id", requireOrPass(d, perm["update"]), p.Update)
	group.DELETE("/:id", requireOrPass(d, perm["remove"]), p.Delete)
}
