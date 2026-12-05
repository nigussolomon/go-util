// Package api demonstrates how a consumer wires go-crud's generic, standalone
// handlers (Service[E,C,U].HandleXxx) with concrete entity/DTO types and swag
// annotations — the Go equivalent of nest-util's CreateNestedCrudController(...).
// Copy this file as a template for your own entities (see docs/requirements/go-crud.md).
package api

import (
	"github.com/gin-gonic/gin"
	gocrud "github.com/nigussolomon/go-crud"

	"github.com/nigussolomon/go-util-demo/internal/model"
)

// PostController is the canonical, swagger-annotated CRUD controller for Post.
type PostController struct {
	service *gocrud.Service[model.Post, model.CreatePostDTO, model.UpdatePostDTO]
}

// NewPostController builds a PostController over a go-crud service for Post.
func NewPostController(service *gocrud.Service[model.Post, model.CreatePostDTO, model.UpdatePostDTO]) *PostController {
	return &PostController{service: service}
}

// List godoc
// @Summary      List posts
// @Description  Returns a paginated, sortable, optionally cursor-paged list of posts. The response is wrapped as { message, data, meta, status } where data is the array below.
// @Tags         posts
// @Produce      json
// @Security     Bearer
// @Param        page query int false "Page number" example(1)
// @Param        limit query int false "Page size" example(20)
// @Param        orderBy query string false "Sort field (e.g. createdAt, title)" example(title)
// @Param        orderDirection query string false "asc or desc" example(desc)
// @Param        cursor query string false "Cursor token for keyset pagination" example(eyJpZCI6MjB9)
// @Success      200 {array} model.Post "Posts"
// @Failure      401 {object} goerror.AppError "Unauthorized"
// @Router       /posts [get]
func (ctrl *PostController) List(c *gin.Context) { ctrl.service.HandleList(c) }

// Create godoc
// @Summary      Create a post
// @Description  Creates a new post owned by the caller. Response wraps the post as { message, data, meta, status }.
// @Tags         posts
// @Accept       json
// @Produce      json
// @Security     Bearer
// @Param        payload body model.CreatePostDTO true "Post to create"
// @Success      201 {object} model.Post "Created post"
// @Failure      400 {object} goerror.AppError "Validation failed"
// @Failure      401 {object} goerror.AppError "Unauthorized"
// @Router       /posts [post]
func (ctrl *PostController) Create(c *gin.Context) { ctrl.service.HandleCreate(c) }

// ListMine godoc
// @Summary      List my posts
// @Description  Returns the caller's own posts. Response wraps the array as { message, data, meta, status }.
// @Tags         posts
// @Produce      json
// @Security     Bearer
// @Param        page query int false "Page number" example(1)
// @Param        limit query int false "Page size" example(20)
// @Param        orderBy query string false "Sort field" example(createdAt)
// @Param        orderDirection query string false "asc or desc" example(desc)
// @Success      200 {array} model.Post "Caller's posts"
// @Failure      401 {object} goerror.AppError "Unauthorized"
// @Router       /posts/mine [get]
func (ctrl *PostController) ListMine(c *gin.Context) { ctrl.service.HandleListMine(c) }

// AuditLogs godoc
// @Summary      List post audit logs
// @Description  Returns the audit trail for posts. Response wraps the array as { message, data, meta, status }.
// @Tags         posts
// @Produce      json
// @Security     Bearer
// @Param        user_id query string false "Filter by user" example(1)
// @Param        page query int false "Page number" example(1)
// @Param        limit query int false "Page size" example(20)
// @Success      200 {array} gocrud.AuditLog "Audit logs"
// @Failure      401 {object} goerror.AppError "Unauthorized"
// @Router       /posts/auditlogs [get]
func (ctrl *PostController) AuditLogs(c *gin.Context) { ctrl.service.HandleAuditLogs(c) }

// ChangeStatus godoc
// @Summary      Change post status
// @Description  Moves a post through the configured status pipeline. Response wraps the post as { message, data, meta, status }.
// @Tags         posts
// @Accept       json
// @Produce      json
// @Security     Bearer
// @Param        id path string true "Post ID" example(7)
// @Param        payload body ChangeStatusRequest true "Target status"
// @Success      200 {object} model.Post "Updated post"
// @Failure      400 {object} goerror.AppError "Invalid transition"
// @Failure      401 {object} goerror.AppError "Unauthorized"
// @Router       /posts/{id}/status [post]
func (ctrl *PostController) ChangeStatus(c *gin.Context) { ctrl.service.HandleChangeStatus(c) }

// GetApproval godoc
// @Summary      Get post approval state
// @Description  Returns the current approval status and modification history.
// @Tags         posts
// @Produce      json
// @Security     Bearer
// @Param        id path string true "Post ID" example(7)
// @Success      200 {object} gocrud.ApprovalView "Approval state"
// @Failure      401 {object} goerror.AppError "Unauthorized"
// @Router       /posts/{id}/approval [get]
func (ctrl *PostController) GetApproval(c *gin.Context) { ctrl.service.HandleGetApproval(c) }

// SubmitApproval godoc
// @Summary      Submit post for approval
// @Tags         posts
// @Produce      json
// @Security     Bearer
// @Param        id path string true "Post ID" example(7)
// @Success      200 {object} gocrud.ApprovalStatus "Approval state"
// @Failure      401 {object} goerror.AppError "Unauthorized"
// @Router       /posts/{id}/approval/submit [post]
func (ctrl *PostController) SubmitApproval(c *gin.Context) { ctrl.service.HandleSubmitApproval(c) }

// ApproveApproval godoc
// @Summary      Approve a post
// @Tags         posts
// @Produce      json
// @Security     Bearer
// @Param        id path string true "Post ID" example(7)
// @Success      200 {object} gocrud.ApprovalStatus "Approval state"
// @Failure      401 {object} goerror.AppError "Unauthorized"
// @Router       /posts/{id}/approval/approve [post]
func (ctrl *PostController) ApproveApproval(c *gin.Context) { ctrl.service.HandleApproveApproval(c) }

// RejectApproval godoc
// @Summary      Reject a post
// @Tags         posts
// @Produce      json
// @Security     Bearer
// @Param        id path string true "Post ID" example(7)
// @Success      200 {object} gocrud.ApprovalStatus "Approval state"
// @Failure      401 {object} goerror.AppError "Unauthorized"
// @Router       /posts/{id}/approval/reject [post]
func (ctrl *PostController) RejectApproval(c *gin.Context) { ctrl.service.HandleRejectApproval(c) }

// RequestModification godoc
// @Summary      Request modifications to a post
// @Tags         posts
// @Accept       json
// @Produce      json
// @Security     Bearer
// @Param        id path string true "Post ID" example(7)
// @Param        payload body gocrud.RequestModificationPayload true "Requested modifications"
// @Success      200 {object} gocrud.ApprovalStatus "Approval state"
// @Failure      401 {object} goerror.AppError "Unauthorized"
// @Router       /posts/{id}/approval/request-modification [post]
func (ctrl *PostController) RequestModification(c *gin.Context) {
	ctrl.service.HandleRequestModification(c)
}

// ResubmitApproval godoc
// @Summary      Resubmit a post for approval
// @Tags         posts
// @Produce      json
// @Security     Bearer
// @Param        id path string true "Post ID" example(7)
// @Success      200 {object} gocrud.ApprovalStatus "Approval state"
// @Failure      401 {object} goerror.AppError "Unauthorized"
// @Router       /posts/{id}/approval/resubmit [post]
func (ctrl *PostController) ResubmitApproval(c *gin.Context) { ctrl.service.HandleResubmitApproval(c) }

// GetOne godoc
// @Summary      Get a post
// @Description  Returns a single post by ID. Response wraps the post as { message, data, meta, status }.
// @Tags         posts
// @Produce      json
// @Security     Bearer
// @Param        id path string true "Post ID" example(7)
// @Success      200 {object} model.Post "Post"
// @Failure      401 {object} goerror.AppError "Unauthorized"
// @Failure      404 {object} goerror.AppError "Post not found"
// @Router       /posts/{id} [get]
func (ctrl *PostController) GetOne(c *gin.Context) { ctrl.service.HandleFindOne(c) }

// Update godoc
// @Summary      Update a post
// @Description  Updates a post. Response wraps the post as { message, data, meta, status }.
// @Tags         posts
// @Accept       json
// @Produce      json
// @Security     Bearer
// @Param        id path string true "Post ID" example(7)
// @Param        payload body model.UpdatePostDTO true "Fields to update"
// @Success      200 {object} model.Post "Updated post"
// @Failure      400 {object} goerror.AppError "Validation failed"
// @Failure      401 {object} goerror.AppError "Unauthorized"
// @Router       /posts/{id} [patch]
func (ctrl *PostController) Update(c *gin.Context) { ctrl.service.HandleUpdate(c) }

// Delete godoc
// @Summary      Delete a post
// @Description  Deletes a post. Response wraps the deleted record as { message, data, meta, status }.
// @Tags         posts
// @Produce      json
// @Security     Bearer
// @Param        id path string true "Post ID" example(7)
// @Success      200 {object} model.Post "Deleted post"
// @Failure      401 {object} goerror.AppError "Unauthorized"
// @Router       /posts/{id} [delete]
func (ctrl *PostController) Delete(c *gin.Context) { ctrl.service.HandleRemove(c) }

// ChangeStatusRequest is the request body for changing a post's status.
type ChangeStatusRequest struct {
	Status string `json:"status" example:"pending"`
}
