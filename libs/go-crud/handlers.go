package gocrud

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"

	"github.com/gin-gonic/gin"
	goerror "github.com/nigussolomon/go-util/libs/go-error"
)

// entityNames resolves the singular/plural display names, mirroring RegisterRoutes.
func (s *Service[E, C, U]) entityNames() (singular, plural string) {
	return s.entitySingular, s.entityPlural
}

// itemMessage returns the success message for an item-scoped verb.
func (s *Service[E, C, U]) itemMessage(verb string) string {
	if s.responseMessage != "" {
		return s.responseMessage
	}
	singular, _ := s.entityNames()
	return successMessage(verb, singular)
}

// listMessage returns the success message for a list-scoped verb.
func (s *Service[E, C, U]) listMessage(verb string) string {
	if s.responseMessage != "" {
		return s.responseMessage
	}
	_, plural := s.entityNames()
	return successMessage(verb, plural)
}

// HandleList serves GET /{path} — paginated/sorted/cursor list (no permission
// checks; the caller wires authorization middleware). It is the consumer-facing
// building block for hand-tuned swag docs (see docs/PLAN-SWAGGER.md §5.3).
func (s *Service[E, C, U]) HandleList(c *gin.Context) {
	query, err := ParseListQuery(c)
	if err != nil {
		c.Error(err)
		c.Abort()
		return
	}
	useCursor := query.Cursor != "" ||
		(c.Request != nil && c.Request.URL.Query().Has("cursor")) ||
		c.Query("pagination") == "cursor"
	if useCursor {
		cursorResult, err := s.FindAllWithCursor(c, query)
		if err != nil {
			c.Error(err)
			c.Abort()
			return
		}
		Respond(c, http.StatusOK, s.listMessage("fetch"), cursorResult.Data, cursorResult.Meta)
		return
	}
	result, err := s.FindAll(c, query)
	if err != nil {
		c.Error(err)
		c.Abort()
		return
	}
	Respond(c, http.StatusOK, s.listMessage("fetch"), result.Data, result.Meta)
}

// HandleListMine serves GET /{path}/mine — the caller's own items.
func (s *Service[E, C, U]) HandleListMine(c *gin.Context) {
	user := s.currentUser(c)
	if user == nil {
		c.Error(unauthorized())
		c.Abort()
		return
	}
	query, err := ParseListQuery(c)
	if err != nil {
		c.Error(err)
		c.Abort()
		return
	}
	result, err := s.FindMine(c, fmt.Sprint(user.ID), query)
	if err != nil {
		c.Error(err)
		c.Abort()
		return
	}
	Respond(c, http.StatusOK, s.listMessage("fetch"), result.Data, result.Meta)
}

// HandleAuditLogs serves GET /{path}/auditlogs.
func (s *Service[E, C, U]) HandleAuditLogs(c *gin.Context) {
	var query AuditLogQuery
	if err := c.ShouldBindQuery(&query); err != nil {
		c.Error(goerror.Keyed(http.StatusBadRequest, goerror.CRUDInvalidFilter, nil))
		c.Abort()
		return
	}
	result, err := s.FindAuditLogs(c, query)
	if err != nil {
		c.Error(err)
		c.Abort()
		return
	}
	Respond(c, http.StatusOK, successMessage("fetch", "audit logs"), result.Data, result.Meta)
}

// HandleChangeStatus serves POST /{path}/:id/status.
func (s *Service[E, C, U]) HandleChangeStatus(c *gin.Context) {
	body, err := readBodyLimit(c, s.opts.MaxBodyBytes)
	if err != nil {
		c.Error(goerror.Keyed(http.StatusBadRequest, goerror.ValidationFailed, nil))
		c.Abort()
		return
	}
	var dto struct {
		Status string `json:"status"`
	}
	if err := json.Unmarshal(body, &dto); err != nil || dto.Status == "" {
		c.Error(goerror.Keyed(http.StatusBadRequest, goerror.ValidationFailed, nil))
		c.Abort()
		return
	}
	entity, err := s.ChangeStatus(c, c.Param("id"), dto.Status)
	if err != nil {
		c.Error(err)
		c.Abort()
		return
	}
	Respond(c, http.StatusOK, s.itemMessage("change status of"), entity, nil)
}

// HandleGetApproval serves GET /{path}/:id/approval.
func (s *Service[E, C, U]) HandleGetApproval(c *gin.Context) {
	result, err := s.GetApproval(c, c.Param("id"))
	if err != nil {
		c.Error(err)
		c.Abort()
		return
	}
	Respond(c, http.StatusOK, s.itemMessage("fetch")+" approval", result, nil)
}

// HandleSubmitApproval serves POST /{path}/:id/approval/submit.
func (s *Service[E, C, U]) HandleSubmitApproval(c *gin.Context) {
	result, err := s.SubmitApproval(c, c.Param("id"))
	if err != nil {
		c.Error(err)
		c.Abort()
		return
	}
	Respond(c, http.StatusOK, s.itemMessage("submit")+" approval", result, nil)
}

// HandleApproveApproval serves POST /{path}/:id/approval/approve.
func (s *Service[E, C, U]) HandleApproveApproval(c *gin.Context) {
	result, err := s.ApproveApproval(c, c.Param("id"))
	if err != nil {
		c.Error(err)
		c.Abort()
		return
	}
	Respond(c, http.StatusOK, successMessage("approve", "approval"), result, nil)
}

// HandleRejectApproval serves POST /{path}/:id/approval/reject.
func (s *Service[E, C, U]) HandleRejectApproval(c *gin.Context) {
	result, err := s.RejectApproval(c, c.Param("id"))
	if err != nil {
		c.Error(err)
		c.Abort()
		return
	}
	Respond(c, http.StatusOK, successMessage("reject", "approval"), result, nil)
}

// HandleRequestModification serves POST /{path}/:id/approval/request-modification.
func (s *Service[E, C, U]) HandleRequestModification(c *gin.Context) {
	body, err := readBodyLimit(c, s.opts.MaxBodyBytes)
	if err != nil {
		c.Error(goerror.Keyed(http.StatusBadRequest, goerror.ValidationFailed, nil))
		c.Abort()
		return
	}
	var payload RequestModificationPayload
	if err := json.Unmarshal(body, &payload); err != nil {
		c.Error(goerror.Keyed(http.StatusBadRequest, goerror.ValidationFailed, nil))
		c.Abort()
		return
	}
	result, err := s.RequestModification(c, c.Param("id"), payload)
	if err != nil {
		c.Error(err)
		c.Abort()
		return
	}
	Respond(c, http.StatusOK, successMessage("request modification for", "approval"), result, nil)
}

// HandleResubmitApproval serves POST /{path}/:id/approval/resubmit.
func (s *Service[E, C, U]) HandleResubmitApproval(c *gin.Context) {
	result, err := s.ResubmitApproval(c, c.Param("id"))
	if err != nil {
		c.Error(err)
		c.Abort()
		return
	}
	Respond(c, http.StatusOK, successMessage("resubmit", "approval"), result, nil)
}

// HandleFindOne serves GET /{path}/:id.
func (s *Service[E, C, U]) HandleFindOne(c *gin.Context) {
	entity, err := s.FindOne(c, c.Param("id"))
	if err != nil {
		c.Error(err)
		c.Abort()
		return
	}
	Respond(c, http.StatusOK, s.itemMessage("fetch"), entity, nil)
}

// HandleCreate serves POST /{path} — validates the create DTO and persists.
func (s *Service[E, C, U]) HandleCreate(c *gin.Context) {
	body, err := readBodyLimit(c, s.opts.MaxBodyBytes)
	if err != nil {
		c.Error(goerror.Keyed(http.StatusBadRequest, goerror.ValidationFailed, nil))
		c.Abort()
		return
	}
	c.Request.Body = io.NopCloser(bytes.NewReader(body))

	var payload C
	if err := json.Unmarshal(body, &payload); err != nil {
		c.Error(goerror.Keyed(http.StatusBadRequest, goerror.ValidationFailed, nil))
		c.Abort()
		return
	}
	if err := validateDTO(payload); err != nil {
		c.Error(err)
		c.Abort()
		return
	}
	entity, err := s.Create(c, payload, body)
	if err != nil {
		c.Error(err)
		c.Abort()
		return
	}
	Respond(c, http.StatusCreated, s.itemMessage("create"), entity, nil)
}

// HandleUpdate serves PATCH /{path}/:id — validates the update DTO and persists.
func (s *Service[E, C, U]) HandleUpdate(c *gin.Context) {
	body, err := readBodyLimit(c, s.opts.MaxBodyBytes)
	if err != nil {
		c.Error(goerror.Keyed(http.StatusBadRequest, goerror.ValidationFailed, nil))
		c.Abort()
		return
	}
	c.Request.Body = io.NopCloser(bytes.NewReader(body))

	var payload U
	if err := json.Unmarshal(body, &payload); err != nil {
		c.Error(goerror.Keyed(http.StatusBadRequest, goerror.ValidationFailed, nil))
		c.Abort()
		return
	}
	if err := validateDTO(payload); err != nil {
		c.Error(err)
		c.Abort()
		return
	}
	entity, err := s.Update(c, c.Param("id"), payload, body)
	if err != nil {
		c.Error(err)
		c.Abort()
		return
	}
	Respond(c, http.StatusOK, s.itemMessage("update"), entity, nil)
}

// HandleRemove serves DELETE /{path}/:id.
func (s *Service[E, C, U]) HandleRemove(c *gin.Context) {
	deleted, err := s.Remove(c, c.Param("id"))
	if err != nil {
		c.Error(err)
		c.Abort()
		return
	}
	Respond(c, http.StatusOK, s.itemMessage("delete"), deleted, nil)
}
