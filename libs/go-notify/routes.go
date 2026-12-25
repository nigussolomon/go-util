package go_notify

import (
	"fmt"
	"net/http"
	"reflect"
	"strings"

	"github.com/gin-gonic/gin"
	goerror "github.com/nigussolomon/go-util/libs/go-error"
)

// RegisterRoutes wires the notification endpoints onto an API group.
func (s *Service) RegisterRoutes(rg *gin.RouterGroup) {
	if s.opts.Controller != nil && !s.opts.Controller.Enable {
		return
	}
	path := "notify"
	if s.opts.Controller != nil && s.opts.Controller.Path != "" {
		path = s.opts.Controller.Path
	}
	group := rg.Group("/" + trimSlash(path))
	permissions := NotifyPermissions{}
	if s.opts.Controller != nil {
		permissions = s.opts.Controller.Permissions
	}
	authorize := func(permission string) gin.HandlerFunc {
		if s.opts.Authorizer == nil || permission == "" {
			return func(c *gin.Context) {
				c.Error(goerror.Keyed(http.StatusForbidden, goerror.AuthPermissionDenied, nil))
				c.Abort()
			}
		}
		return s.opts.Authorizer.Require(permission)
	}

	group.POST("/devices", authorize(permissions.Devices), s.handleRegisterDevice)
	group.GET("/devices", authorize(permissions.Devices), s.handleListDevices)
	group.DELETE("/devices", authorize(permissions.Devices), s.handleUnregisterDevice)
	group.POST("/push", authorize(permissions.Push), s.handlePush)
	group.POST("/email", authorize(permissions.Email), s.handleEmail)
	group.GET("/history", authorize(permissions.History), s.handleHistoryRoute)
	group.GET("/mine", authorize(permissions.Mine), s.handleMineRoute)
}

func (s *Service) currentUser(c *gin.Context) *NotifyUser {
	if s.opts.CurrentUserResolver != nil {
		user := s.opts.CurrentUserResolver(c)
		if user == nil || user.ID == nil || fmt.Sprint(user.ID) == "" {
			return nil
		}
		return user
	}
	if c == nil {
		return nil
	}
	value, ok := c.Get("goauth.user")
	if !ok || value == nil {
		return nil
	}
	reflected := reflect.ValueOf(value)
	for reflected.Kind() == reflect.Ptr {
		if reflected.IsNil() {
			return nil
		}
		reflected = reflected.Elem()
	}
	if reflected.Kind() != reflect.Struct {
		return nil
	}
	id := reflected.FieldByName("ID")
	if !id.IsValid() || !id.CanInterface() || id.Interface() == nil || fmt.Sprint(id.Interface()) == "" {
		return nil
	}
	user := &NotifyUser{ID: id.Interface(), Raw: value}
	if perms := reflected.FieldByName("Permissions"); perms.IsValid() && perms.CanInterface() {
		if values, ok := perms.Interface().([]string); ok {
			user.Permissions = values
		}
	}
	return user
}

func (s *Service) requireUser(c *gin.Context) (*NotifyUser, bool) {
	user := s.currentUser(c)
	if user == nil {
		c.Error(goerror.Keyed(http.StatusUnauthorized, goerror.AuthUnauthorized, nil))
		c.Abort()
		return nil, false
	}
	return user, true
}

// targetUserID resolves the recipient for push/email history. Only admins may
// target another user; everyone else is forced to their own ID even if they
// supply a userId in the request.
func (s *Service) targetUserID(user *NotifyUser, supplied string) string {
	caller := fmt.Sprint(user.ID)
	if supplied == "" || !s.isAdmin(user) {
		return caller
	}
	return supplied
}

func (s *Service) isAdmin(user *NotifyUser) bool {
	if s.opts.AdminPermission == "" {
		return false
	}
	for _, permission := range user.Permissions {
		if permission == s.opts.AdminPermission {
			return true
		}
	}
	return false
}

// @Summary Register a device token
// @Tags notify
// @Security Bearer
// @Accept json
// @Produce json
// @Param request body RegisterDeviceDTO true "Device token"
// @Success 201 {object} map[string]interface{}
// @Failure 400 {object} map[string]interface{}
// @Failure 401 {object} map[string]interface{}
// @Router /notify/devices [post]
func (s *Service) handleRegisterDevice(c *gin.Context) {
	user, ok := s.requireUser(c)
	if !ok {
		return
	}
	var dto RegisterDeviceDTO
	if err := c.ShouldBindJSON(&dto); err != nil {
		c.Error(goerror.Keyed(http.StatusBadRequest, goerror.ValidationFailed, nil))
		c.Abort()
		return
	}
	record, err := s.RegisterDeviceToken(fmt.Sprint(user.ID), dto.Token, dto.Platform, dto.DeviceID)
	if err != nil {
		c.Error(err)
		c.Abort()
		return
	}
	respond(c, http.StatusCreated, "Device token registered", record)
}

// @Summary List registered device tokens
// @Tags notify
// @Security Bearer
// @Produce json
// @Success 200 {object} map[string]interface{}
// @Failure 401 {object} map[string]interface{}
// @Router /notify/devices [get]
func (s *Service) handleListDevices(c *gin.Context) {
	user, ok := s.requireUser(c)
	if !ok {
		return
	}
	tokens, err := s.ListDeviceTokens(fmt.Sprint(user.ID))
	if err != nil {
		c.Error(err)
		c.Abort()
		return
	}
	respond(c, http.StatusOK, "Device tokens fetched", tokens)
}

// @Summary Remove a registered device token
// @Tags notify
// @Security Bearer
// @Accept json
// @Produce json
// @Param request body UnregisterDeviceDTO true "Device token"
// @Success 200 {object} map[string]interface{}
// @Failure 400 {object} map[string]interface{}
// @Failure 401 {object} map[string]interface{}
// @Router /notify/devices [delete]
func (s *Service) handleUnregisterDevice(c *gin.Context) {
	user, ok := s.requireUser(c)
	if !ok {
		return
	}
	var dto UnregisterDeviceDTO
	if err := c.ShouldBindJSON(&dto); err != nil {
		c.Error(goerror.Keyed(http.StatusBadRequest, goerror.ValidationFailed, nil))
		c.Abort()
		return
	}
	deleted, err := s.UnregisterDeviceToken(fmt.Sprint(user.ID), dto.Token)
	if err != nil {
		c.Error(err)
		c.Abort()
		return
	}
	respond(c, http.StatusOK, "Device token removed", map[string]any{"deleted": deleted})
}

// @Summary Send a push notification
// @Tags notify
// @Security Bearer
// @Accept json
// @Produce json
// @Param request body SendPushDTO true "Push notification"
// @Success 200 {object} map[string]interface{}
// @Failure 400 {object} map[string]interface{}
// @Failure 401 {object} map[string]interface{}
// @Router /notify/push [post]
func (s *Service) handlePush(c *gin.Context) {
	user, ok := s.requireUser(c)
	if !ok {
		return
	}
	var dto SendPushDTO
	if err := c.ShouldBindJSON(&dto); err != nil {
		c.Error(goerror.Keyed(http.StatusBadRequest, goerror.ValidationFailed, nil))
		c.Abort()
		return
	}
	userID := s.targetUserID(user, dto.UserID)
	eventID := strings.TrimSpace(dto.EventID)
	if eventID == "" {
		eventID = strings.TrimSpace(c.GetHeader("Idempotency-Key"))
	}
	result, err := s.PushWithEvent(userID, eventID, PushPayload{
		Title: dto.Title, Body: dto.Body, ImageURL: dto.ImageURL,
		ClickAction: dto.ClickAction, Data: dto.Data,
	})
	if err != nil {
		c.Error(err)
		c.Abort()
		return
	}
	respond(c, http.StatusOK, "Push sent", result)
}

// @Summary Send an email notification
// @Tags notify
// @Security Bearer
// @Accept json
// @Produce json
// @Param request body SendEmailDTO true "Email notification"
// @Success 200 {object} map[string]interface{}
// @Failure 400 {object} map[string]interface{}
// @Failure 401 {object} map[string]interface{}
// @Router /notify/email [post]
func (s *Service) handleEmail(c *gin.Context) {
	user, ok := s.requireUser(c)
	if !ok {
		return
	}
	var dto SendEmailDTO
	if err := c.ShouldBindJSON(&dto); err != nil {
		c.Error(goerror.Keyed(http.StatusBadRequest, goerror.ValidationFailed, nil))
		c.Abort()
		return
	}
	userID := s.targetUserID(user, dto.UserID)
	eventID := strings.TrimSpace(dto.EventID)
	if eventID == "" {
		eventID = strings.TrimSpace(c.GetHeader("Idempotency-Key"))
	}
	err := s.EmailWithEvent(EmailPayload{
		To: dto.To, Subject: dto.Subject, Text: dto.Text, HTML: dto.HTML,
		CC: dto.CC, BCC: dto.BCC, ReplyTo: dto.ReplyTo,
	}, userID, eventID)
	if err != nil {
		c.Error(err)
		c.Abort()
		return
	}
	respond(c, http.StatusOK, "Email sent", map[string]any{"success": true})
}

// @Summary List notification history
// @Tags notify
// @Security Bearer
// @Produce json
// @Param channel query string false "Notification channel" Enums(push,email)
// @Param page query int false "Page number"
// @Param limit query int false "Page size"
// @Success 200 {object} map[string]interface{}
// @Failure 400 {object} map[string]interface{}
// @Failure 401 {object} map[string]interface{}
// @Router /notify/history [get]
func (s *Service) handleHistoryRoute(c *gin.Context) {
	s.listHistory(c, false)
}

// @Summary List the current user's notification history
// @Tags notify
// @Security Bearer
// @Produce json
// @Param channel query string false "Notification channel" Enums(push,email)
// @Param page query int false "Page number"
// @Param limit query int false "Page size"
// @Success 200 {object} map[string]interface{}
// @Failure 400 {object} map[string]interface{}
// @Failure 401 {object} map[string]interface{}
// @Router /notify/mine [get]
func (s *Service) handleMineRoute(c *gin.Context) {
	s.listHistory(c, true)
}

func (s *Service) listHistory(c *gin.Context, mine bool) {
	user, ok := s.requireUser(c)
	if !ok {
		return
	}
	var dto NotifyHistoryDTO
	if err := c.ShouldBindQuery(&dto); err != nil {
		c.Error(goerror.Keyed(http.StatusBadRequest, goerror.ValidationFailed, nil))
		c.Abort()
		return
	}
	if dto.Channel != "" && dto.Channel != "push" && dto.Channel != "email" {
		c.Error(goerror.Keyed(http.StatusBadRequest, goerror.ValidationFailed, nil))
		c.Abort()
		return
	}
	result, err := s.GetNotifications(NotifyHistoryQuery{
		UserID: fmt.Sprint(user.ID), Channel: dto.Channel, Page: dto.Page, Limit: dto.Limit,
	})
	if err != nil {
		c.Error(err)
		c.Abort()
		return
	}
	respond(c, http.StatusOK, "Notifications fetched", result)
}

func respond(c *gin.Context, status int, message string, data any) {
	c.JSON(status, gin.H{"message": message, "data": data, "status": "success"})
}

func trimSlash(value string) string {
	for len(value) > 0 && value[0] == '/' {
		value = value[1:]
	}
	for len(value) > 0 && value[len(value)-1] == '/' {
		value = value[:len(value)-1]
	}
	return value
}
