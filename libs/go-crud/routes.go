package gocrud

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"reflect"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/go-playground/validator/v10"
	goerror "github.com/nigussolomon/go-util/libs/go-error"
)

var validate = validator.New()

// RegisterRoutes wires all enabled CRUD endpoints onto a gin router group.
func RegisterRoutes[E any, C any, U any](rg *gin.RouterGroup, service *Service[E, C, U], opts RouteOptions) {
	singular := opts.EntityName
	if singular == "" {
		singular = entityName[E]()
	}
	plural := opts.EntityNamePlural
	if plural == "" {
		plural = pluralize(singular)
	}
	service.SetDisplayNames(singular, plural, opts.ResponseMessage)
	path := opts.Path
	if path == "" {
		path = strings.ToLower(plural)
	}

	group := rg.Group("/" + strings.Trim(path, "/"))
	for _, middleware := range opts.Middleware {
		group.Use(middleware)
	}

	disabled := map[Endpoint]bool{}
	for _, endpoint := range service.opts.DisabledEndpoints {
		disabled[endpoint] = true
	}

	permissionFor := func(endpoint Endpoint) gin.HandlerFunc {
		if opts.Authorizer == nil {
			return passthrough
		}
		permission := permissionByEndpoint(opts.Permissions, endpoint)
		if permission == "" {
			return passthrough
		}
		return opts.Authorizer.Require(permission)
	}

	message := func(verb string, name string) string {
		if opts.ResponseMessage != "" {
			return opts.ResponseMessage
		}
		return successMessage(verb, name)
	}

	if !disabled[FindAll] {
		group.GET("", permissionFor(FindAll), func(c *gin.Context) {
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
				cursorResult, err := service.FindAllWithCursor(c, query)
				if err != nil {
					c.Error(err)
					c.Abort()
					return
				}
				Respond(c, http.StatusOK, message("fetch", plural), cursorResult.Data, cursorResult.Meta)
				return
			}
			result, err := service.FindAll(c, query)
			if err != nil {
				c.Error(err)
				c.Abort()
				return
			}
			Respond(c, http.StatusOK, message("fetch", plural), result.Data, result.Meta)
		})
	}

	if !disabled[FindAuditLogs] {
		group.GET("/auditlogs", permissionFor(FindAuditLogs), func(c *gin.Context) {
			var query AuditLogQuery
			if err := c.ShouldBindQuery(&query); err != nil {
				c.Error(goerror.Keyed(http.StatusBadRequest, goerror.CRUDInvalidFilter, nil))
				c.Abort()
				return
			}
			result, err := service.FindAuditLogs(c, query)
			if err != nil {
				c.Error(err)
				c.Abort()
				return
			}
			Respond(c, http.StatusOK, message("fetch", "audit logs"), result.Data, result.Meta)
		})
	}

	if !disabled[FindMine] && opts.EnableFindMine {
		group.GET("/mine", permissionFor(FindMine), func(c *gin.Context) {
			user := service.currentUser(c)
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
			result, err := service.FindMine(c, fmt.Sprint(user.ID), query)
			if err != nil {
				c.Error(err)
				c.Abort()
				return
			}
			Respond(c, http.StatusOK, message("fetch", plural), result.Data, result.Meta)
		})
	}

	if !disabled[ChangeStatus] && service.opts.StatusPipeline != nil {
		group.POST("/:id/status", permissionFor(ChangeStatus), func(c *gin.Context) {
			body, err := readBodyLimit(c, service.opts.MaxBodyBytes)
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
			entity, err := service.ChangeStatus(c, c.Param("id"), dto.Status)
			if err != nil {
				c.Error(err)
				c.Abort()
				return
			}
			Respond(c, http.StatusOK, message("change status of", singular), entity, nil)
		})
	}

	if service.opts.ApprovalPipeline != nil {
		if !disabled[GetApproval] {
			group.GET("/:id/approval", permissionFor(GetApproval), func(c *gin.Context) {
				result, err := service.GetApproval(c, c.Param("id"))
				if err != nil {
					c.Error(err)
					c.Abort()
					return
				}
				Respond(c, http.StatusOK, message("fetch", "approval"), result, nil)
			})
		}
		approvalAction := func(endpoint Endpoint, action string, handler func(*gin.Context) (any, error)) {
			if disabled[endpoint] {
				return
			}
			group.POST("/:id/approval/"+action, permissionFor(endpoint), func(c *gin.Context) {
				result, err := handler(c)
				if err != nil {
					c.Error(err)
					c.Abort()
					return
				}
				Respond(c, http.StatusOK, message(action, "approval"), result, nil)
			})
		}
		approvalAction(SubmitApproval, "submit", func(c *gin.Context) (any, error) {
			return service.SubmitApproval(c, c.Param("id"))
		})
		approvalAction(ApproveApproval, "approve", func(c *gin.Context) (any, error) {
			return service.ApproveApproval(c, c.Param("id"))
		})
		approvalAction(RejectApproval, "reject", func(c *gin.Context) (any, error) {
			return service.RejectApproval(c, c.Param("id"))
		})
		approvalAction(RequestModification, "request-modification", func(c *gin.Context) (any, error) {
			body, err := readBodyLimit(c, service.opts.MaxBodyBytes)
			if err != nil {
				return nil, goerror.Keyed(http.StatusBadRequest, goerror.ValidationFailed, nil)
			}
			var payload RequestModificationPayload
			if err := json.Unmarshal(body, &payload); err != nil {
				return nil, goerror.Keyed(http.StatusBadRequest, goerror.ValidationFailed, nil)
			}
			return service.RequestModification(c, c.Param("id"), payload)
		})
		approvalAction(ResubmitApproval, "resubmit", func(c *gin.Context) (any, error) {
			return service.ResubmitApproval(c, c.Param("id"))
		})
	}

	if !disabled[FindOne] {
		group.GET("/:id", permissionFor(FindOne), func(c *gin.Context) {
			entity, err := service.FindOne(c, c.Param("id"))
			if err != nil {
				c.Error(err)
				c.Abort()
				return
			}
			Respond(c, http.StatusOK, message("fetch", singular), entity, nil)
		})
	}

	if !disabled[Create] {
		group.POST("", permissionFor(Create), func(c *gin.Context) {
			body, err := readBodyLimit(c, service.opts.MaxBodyBytes)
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
			entity, err := service.Create(c, payload, body)
			if err != nil {
				c.Error(err)
				c.Abort()
				return
			}
			Respond(c, http.StatusCreated, message("create", singular), entity, nil)
		})
	}

	if !disabled[Update] {
		group.PATCH("/:id", permissionFor(Update), func(c *gin.Context) {
			body, err := readBodyLimit(c, service.opts.MaxBodyBytes)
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
			entity, err := service.Update(c, c.Param("id"), payload, body)
			if err != nil {
				c.Error(err)
				c.Abort()
				return
			}
			Respond(c, http.StatusOK, message("update", singular), entity, nil)
		})
	}

	if !disabled[Remove] {
		group.DELETE("/:id", permissionFor(Remove), func(c *gin.Context) {
			deleted, err := service.Remove(c, c.Param("id"))
			if err != nil {
				c.Error(err)
				c.Abort()
				return
			}
			Respond(c, http.StatusOK, message("delete", singular), deleted, nil)
		})
	}
}

func passthrough(c *gin.Context) { c.Next() }

func validateDTO(payload any) error {
	if payload == nil {
		return nil
	}
	value := reflect.ValueOf(payload)
	if value.Kind() == reflect.Ptr {
		if value.IsNil() {
			return nil
		}
		value = value.Elem()
	}
	if value.Kind() != reflect.Struct {
		return nil
	}
	if err := validate.Struct(value.Interface()); err != nil {
		return goerror.Keyed(http.StatusBadRequest, goerror.ValidationFailed, nil)
	}
	return nil
}

func permissionByEndpoint(permissions Permissions, endpoint Endpoint) string {
	switch endpoint {
	case FindAll:
		return permissions.FindAll
	case FindOne:
		return permissions.FindOne
	case Create:
		return permissions.Create
	case Update:
		return permissions.Update
	case Remove:
		return permissions.Remove
	case FindMine:
		return permissions.FindMine
	case ChangeStatus:
		return permissions.ChangeStatus
	case FindAuditLogs:
		return permissions.FindAuditLogs
	case GetApproval:
		return permissions.GetApproval
	case SubmitApproval:
		return permissions.SubmitApproval
	case ApproveApproval:
		return permissions.ApproveApproval
	case RejectApproval:
		return permissions.RejectApproval
	case RequestModification:
		return permissions.RequestModification
	case ResubmitApproval:
		return permissions.ResubmitApproval
	}
	return ""
}

const defaultMaxBodyBytes int64 = 1 << 20 // 1 MiB

func readBodyLimit(c *gin.Context, maxBytes int64) ([]byte, error) {
	if c == nil || c.Request == nil || c.Request.Body == nil {
		return nil, nil
	}
	if maxBytes <= 0 {
		maxBytes = defaultMaxBodyBytes
	}
	return io.ReadAll(http.MaxBytesReader(c.Writer, c.Request.Body, maxBytes))
}
