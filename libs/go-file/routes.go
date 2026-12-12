package gofile

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"

	"github.com/gin-gonic/gin"
	goerror "github.com/nigussolomon/go-util/libs/go-error"
)

// RegisterRoutes wires the file endpoints onto a gin router group.
// Mount it on a parent group (e.g. r.Group("/api")) to get /api/<Controller.Path>/...
// paths (default "/files"). Each endpoint delegates to a named handler on *Service —
// those handlers carry the swag annotations that generate the OpenAPI document.
func RegisterRoutes(rg *gin.RouterGroup, s *Service) {
	if s.opts.Controller == nil {
		return
	}
	group := rg.Group("/" + trimSlash(s.opts.Controller.Path))
	for _, middleware := range s.opts.Controller.Middleware {
		group.Use(middleware)
	}
	permissions := s.opts.Controller.Permissions
	authorize := func(permission string) gin.HandlerFunc {
		if s.opts.Authorizer == nil || permission == "" {
			return func(c *gin.Context) { c.Next() }
		}
		return s.opts.Authorizer.Require(permission)
	}

	group.POST("/upload-url", authorize(permissions.Upload), s.handleRequestUploadURL)
	group.POST("/confirm", authorize(permissions.Upload), s.handleConfirmUpload)
	group.GET("", authorize(permissions.List), s.handleList)
	group.GET("/mine", authorize(permissions.List), s.handleListMine)
	group.POST("/attachments", authorize(permissions.Upload), s.handleAttachFile)
	group.GET("/attachments", authorize(permissions.List), s.handleListAttachments)
	group.DELETE("/attachments/:id", authorize(permissions.Remove), s.handleDetachFile)
	group.GET("/:id/download", authorize(permissions.Download), s.handleDownloadURL)
	group.GET("/:id/verify", authorize(permissions.Download), s.handleVerifyFile)
	group.GET("/:id", authorize(permissions.Download), s.handleGetFile)
	group.PATCH("/:id", authorize(permissions.Upload), s.handleUpdateFile)
	group.DELETE("/:id", authorize(permissions.Remove), s.handleDeleteFile)
}

// respondFile renders the canonical gofile success envelope.
func respondFile(c *gin.Context, status int, message string, data any, meta any) {
	c.JSON(status, gin.H{"message": message, "data": data, "meta": meta, "status": "success"})
}

func currentUserID(c *gin.Context, s *Service) (string, bool) {
	user := s.currentUser(c)
	if user == nil {
		c.Error(unauthorized())
		c.Abort()
		return "", false
	}
	return fmt.Sprint(user.ID), true
}

const defaultMaxBodyBytes int64 = 64 << 10 // 64 KiB

func readBody(c *gin.Context, maxBytes int64) ([]byte, error) {
	if c == nil || c.Request == nil || c.Request.Body == nil {
		return nil, nil
	}
	if maxBytes <= 0 {
		maxBytes = defaultMaxBodyBytes
	}
	return io.ReadAll(http.MaxBytesReader(c.Writer, c.Request.Body, maxBytes))
}

func badRequest() error {
	return goerror.Keyed(http.StatusBadRequest, goerror.ValidationFailed, nil)
}

func unauthorized() error {
	return goerror.Keyed(http.StatusUnauthorized, goerror.AuthUnauthorized, nil)
}

// --- Handlers ---------------------------------------------------------------

// handleRequestUploadURL godoc
// @Summary      Request a presigned upload URL
// @Description  Issues a presigned S3 upload URL for a new file owned by the caller.
// @Tags         files
// @Accept       json
// @Produce      json
// @Security     Bearer
// @Param        payload body RequestUploadDTO true "Upload request"
// @Success      200 {object} PresignedUploadResult "Presigned upload URL"
// @Failure      400 {object} goerror.AppError "Invalid payload"
// @Failure      401 {object} goerror.AppError "Unauthorized"
// @Router       /files/upload-url [post]
func (s *Service) handleRequestUploadURL(c *gin.Context) {
	id, ok := currentUserID(c, s)
	if !ok {
		return
	}
	var dto RequestUploadDTO
	body, err := readBody(c, s.opts.MaxBodyBytes)
	if err != nil || json.Unmarshal(body, &dto) != nil {
		c.Error(badRequest())
		c.Abort()
		return
	}
	result, err := s.RequestUpload(c, dto, id)
	if err != nil {
		c.Error(err)
		c.Abort()
		return
	}
	respondFile(c, http.StatusOK, "Upload URL generated", result, nil)
}

// handleConfirmUpload godoc
// @Summary      Confirm an upload
// @Description  Marks a previously requested upload as confirmed after the client finishes the S3 put.
// @Tags         files
// @Accept       json
// @Produce      json
// @Security     Bearer
// @Param        payload body ConfirmUploadDTO true "Confirmation"
// @Success      200 {object} File "Confirmed file record"
// @Failure      400 {object} goerror.AppError "Invalid payload"
// @Failure      401 {object} goerror.AppError "Unauthorized"
// @Router       /files/confirm [post]
func (s *Service) handleConfirmUpload(c *gin.Context) {
	if _, ok := currentUserID(c, s); !ok {
		return
	}
	var dto ConfirmUploadDTO
	body, err := readBody(c, s.opts.MaxBodyBytes)
	if err != nil || json.Unmarshal(body, &dto) != nil {
		c.Error(badRequest())
		c.Abort()
		return
	}
	file, err := s.ConfirmUpload(c, dto)
	if err != nil {
		c.Error(err)
		c.Abort()
		return
	}
	respondFile(c, http.StatusOK, "Upload confirmed", file, nil)
}

// handleList godoc
// @Summary      List all files
// @Description  Returns a paginated list of files (admin/visible scope).
// @Tags         files
// @Produce      json
// @Security     Bearer
// @Param        page query int false "Page number" example(1)
// @Param        limit query int false "Page size" example(20)
// @Param        orderBy query string false "Sort field" example(createdAt)
// @Param        orderDirection query string false "asc or desc" example(desc)
// @Success      200 {object} ListResult "Paginated files"
// @Failure      401 {object} goerror.AppError "Unauthorized"
// @Router       /files [get]
func (s *Service) handleList(c *gin.Context) {
	var query ListQuery
	if err := c.ShouldBindQuery(&query); err != nil {
		c.Error(badRequest())
		c.Abort()
		return
	}
	result, err := s.FindAll(c, query)
	if err != nil {
		c.Error(err)
		c.Abort()
		return
	}
	respondFile(c, http.StatusOK, "Files fetched successfully", result.Data, result.Meta)
}

// handleListMine godoc
// @Summary      List my files
// @Description  Returns a paginated list of files owned by the caller.
// @Tags         files
// @Produce      json
// @Security     Bearer
// @Param        page query int false "Page number" example(1)
// @Param        limit query int false "Page size" example(20)
// @Param        orderBy query string false "Sort field" example(createdAt)
// @Param        orderDirection query string false "asc or desc" example(desc)
// @Success      200 {object} ListResult "Paginated files"
// @Failure      401 {object} goerror.AppError "Unauthorized"
// @Router       /files/mine [get]
func (s *Service) handleListMine(c *gin.Context) {
	id, ok := currentUserID(c, s)
	if !ok {
		return
	}
	var query ListQuery
	if err := c.ShouldBindQuery(&query); err != nil {
		c.Error(badRequest())
		c.Abort()
		return
	}
	result, err := s.FindMine(c, id, query)
	if err != nil {
		c.Error(err)
		c.Abort()
		return
	}
	respondFile(c, http.StatusOK, "Files fetched successfully", result.Data, result.Meta)
}

// handleDownloadURL godoc
// @Summary      Get a download URL
// @Description  Issues a presigned S3 download URL for a file.
// @Tags         files
// @Produce      json
// @Security     Bearer
// @Param        id path string true "File ID" example(9f1c2e3a-6b7d-4c8e-9f01-2a3b4c5d6e7f)
// @Success      200 {object} PresignedDownloadResult "Presigned download URL"
// @Failure      401 {object} goerror.AppError "Unauthorized"
// @Failure      404 {object} goerror.AppError "File not found"
// @Router       /files/{id}/download [get]
func (s *Service) handleDownloadURL(c *gin.Context) {
	url, err := s.GetDownloadURL(c, c.Param("id"))
	if err != nil {
		c.Error(err)
		c.Abort()
		return
	}
	respondFile(c, http.StatusOK, "Download URL generated", PresignedDownloadResult{DownloadURL: url}, nil)
}

// handleGetFile godoc
// @Summary      Get a file
// @Description  Returns a file's metadata record.
// @Tags         files
// @Produce      json
// @Security     Bearer
// @Param        id path string true "File ID" example(9f1c2e3a-6b7d-4c8e-9f01-2a3b4c5d6e7f)
// @Success      200 {object} File "File record"
// @Failure      401 {object} goerror.AppError "Unauthorized"
// @Failure      404 {object} goerror.AppError "File not found"
// @Router       /files/{id} [get]
func (s *Service) handleGetFile(c *gin.Context) {
	file, err := s.GetFile(c, c.Param("id"))
	if err != nil {
		c.Error(err)
		c.Abort()
		return
	}
	respondFile(c, http.StatusOK, "File fetched successfully", file, nil)
}

// handleUpdateFile godoc
// @Summary      Update a file
// @Description  Updates a file's description and tags.
// @Tags         files
// @Accept       json
// @Produce      json
// @Security     Bearer
// @Param        id path string true "File ID" example(9f1c2e3a-6b7d-4c8e-9f01-2a3b4c5d6e7f)
// @Param        payload body UpdateFileDTO true "File update"
// @Success      200 {object} File "Updated file record"
// @Failure      400 {object} goerror.AppError "Invalid payload"
// @Failure      401 {object} goerror.AppError "Unauthorized"
// @Failure      404 {object} goerror.AppError "File not found"
// @Router       /files/{id} [patch]
func (s *Service) handleUpdateFile(c *gin.Context) {
	var dto UpdateFileDTO
	body, err := readBody(c, s.opts.MaxBodyBytes)
	if err != nil || json.Unmarshal(body, &dto) != nil {
		c.Error(badRequest())
		c.Abort()
		return
	}
	file, err := s.UpdateFile(c, c.Param("id"), dto)
	if err != nil {
		c.Error(err)
		c.Abort()
		return
	}
	respondFile(c, http.StatusOK, "File updated successfully", file, nil)
}

// handleDeleteFile godoc
// @Summary      Delete a file
// @Description  Deletes a file's metadata and backing S3 object.
// @Tags         files
// @Produce      json
// @Security     Bearer
// @Param        id path string true "File ID" example(9f1c2e3a-6b7d-4c8e-9f01-2a3b4c5d6e7f)
// @Success      200 {object} File "Deleted file record"
// @Failure      401 {object} goerror.AppError "Unauthorized"
// @Failure      404 {object} goerror.AppError "File not found"
// @Router       /files/{id} [delete]
func (s *Service) handleDeleteFile(c *gin.Context) {
	deleted, err := s.DeleteFile(c, c.Param("id"))
	if err != nil {
		c.Error(err)
		c.Abort()
		return
	}
	respondFile(c, http.StatusOK, "File deleted successfully", deleted, nil)
}

func (s *Service) handleVerifyFile(c *gin.Context) {
	valid, checksum, err := s.VerifyFile(c, c.Param("id"))
	if err != nil {
		c.Error(err)
		c.Abort()
		return
	}
	respondFile(c, http.StatusOK, "File verification complete", map[string]any{
		"valid": valid, "checksum": checksum,
	}, nil)
}

func (s *Service) handleAttachFile(c *gin.Context) {
	var dto AttachFileDTO
	body, err := readBody(c, s.opts.MaxBodyBytes)
	if err != nil || json.Unmarshal(body, &dto) != nil {
		c.Error(badRequest())
		c.Abort()
		return
	}
	attachment, err := s.Attach(c, dto)
	if err != nil {
		c.Error(err)
		c.Abort()
		return
	}
	respondFile(c, http.StatusCreated, "File attached", attachment, nil)
}

func (s *Service) handleListAttachments(c *gin.Context) {
	items, err := s.ListAttachments(c, c.Query("entityType"), c.Query("entityId"))
	if err != nil {
		c.Error(err)
		c.Abort()
		return
	}
	respondFile(c, http.StatusOK, "Attachments fetched", items, nil)
}

func (s *Service) handleDetachFile(c *gin.Context) {
	if err := s.Detach(c, c.Param("id")); err != nil {
		c.Error(err)
		c.Abort()
		return
	}
	respondFile(c, http.StatusOK, "Attachment removed", nil, nil)
}
