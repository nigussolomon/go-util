package goauth

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
	goerror "github.com/nigussolomon/go-util/libs/go-error"
	"gorm.io/gorm"
)

func (s *Service) setImpersonationCookies(c *gin.Context, access string) {
	cfg, ok := s.cookieConfig()
	if !ok {
		return
	}
	c.SetSameSite(cfg.SameSite)
	domain := cfg.Domain
	if s.impersonationEnabled() && s.opts.Impersonation.CookieDomain != "" {
		domain = s.opts.Impersonation.CookieDomain
	}
	c.SetCookie(cfg.AccessName, access, int(s.impersonationTTL().Seconds()), cfg.Path, domain, cfg.Secure, true)
	c.SetCookie(cfg.RefreshName, "", -1, cfg.Path, domain, cfg.Secure, true)
}

func (s *Service) adminURL() string {
	if s.impersonationEnabled() && s.opts.Impersonation.AdminURL != "" {
		return s.opts.Impersonation.AdminURL
	}
	return "/"
}

func (s *Service) targetIsImpersonatable(user any, id, actorID any, portal string) error {
	if !s.isActive(user) {
		return goerror.Keyed(http.StatusBadRequest, goerror.ValidationFailed, nil)
	}
	if fmt.Sprint(actorID) == fmt.Sprint(id) {
		return goerror.Keyed(http.StatusBadRequest, goerror.ValidationFailed, nil)
	}
	var links []UserRole
	if err := s.db.Preload("Role").Where("user_id = ?", fmt.Sprint(id)).Find(&links).Error; err != nil {
		return err
	}
	if len(links) == 0 {
		return goerror.Keyed(http.StatusBadRequest, goerror.ValidationFailed, nil)
	}
	for _, link := range links {
		if link.Role == nil {
			return goerror.Keyed(http.StatusBadRequest, goerror.ValidationFailed, nil)
		}
		roleType := NormalizeRoleType(link.Role.Type)
		if roleType == RoleTypeSystem || !portalAllowsRoleType(portal, roleType) {
			return goerror.Keyed(http.StatusBadRequest, goerror.ValidationFailed, nil)
		}
	}
	if _, err := s.activeImpersonation(fmt.Sprint(id)); err == nil {
		return goerror.Keyed(http.StatusConflict, goerror.ValidationFailed, nil)
	} else if !errors.Is(err, gorm.ErrRecordNotFound) {
		return err
	}
	return nil
}

// handleStartImpersonation godoc
// @Summary      Start impersonating a non-admin user
// @Tags         impersonation
// @Security     Bearer
// @Router       /auth/impersonate/{userId} [post]
func (s *Service) handleStartImpersonation(c *gin.Context) {
	actor := CurrentUser(c)
	if actor == nil || !hasPermission(actor, "admin.impersonate") {
		s.emitAudit(c, "impersonation.start", false)
		abortError(c, goerror.Keyed(http.StatusForbidden, goerror.AuthPermissionDenied, nil))
		return
	}
	body, _ := readBody(c)
	var input struct {
		Portal string `json:"portal"`
	}
	_ = json.Unmarshal(body, &input)
	if input.Portal == "" {
		input.Portal = "admin"
	}
	id := c.Param("userId")
	target, err := s.userByID(convertID(s.schema, id))
	if err != nil {
		abortError(c, err)
		return
	}
	targetID := fmt.Sprint(s.schema.primaryKey(target))
	if err := s.targetIsImpersonatable(target, targetID, actor.ID, input.Portal); err != nil {
		s.emitAudit(c, "impersonation.start", false)
		abortError(c, err)
		return
	}
	access := s.cookieToken(c, false)
	refresh := s.cookieToken(c, true)
	if access == "" || refresh == "" {
		abortError(c, goerror.Keyed(http.StatusBadRequest, goerror.ValidationFailed, nil))
		return
	}
	encrypted, err := s.encryptTokens(Tokens{AccessToken: access, RefreshToken: refresh, ExpiresIn: 3600})
	if err != nil {
		abortError(c, err)
		return
	}
	record := Impersonation{
		ActorID: fmt.Sprint(actor.ID), TargetID: targetID, Portal: input.Portal,
		EncryptedTokens: encrypted, ExpiresAt: time.Now().UTC().Add(s.impersonationTTL()),
	}
	if err := s.db.Create(&record).Error; err != nil {
		abortError(c, err)
		return
	}
	tokens, err := s.signImpersonationTokens(target, record.ActorID, record.Portal, fmt.Sprint(record.ID))
	if err != nil {
		abortError(c, err)
		return
	}
	s.setImpersonationCookies(c, tokens.AccessToken)
	s.emitAudit(c, "impersonation.start", true)
	active := &AuthUser{
		ID: convertID(s.schema, targetID), ImpersonatedBy: record.ActorID,
		Portal: record.Portal, SessionID: fmt.Sprint(record.ID),
	}
	respond(c, http.StatusOK, "Impersonation started", map[string]any{
		"status": s.impersonationStatus(active),
		// Return the admin portal; impersonation is always started and stopped
		// from the admin app, which is the only configured redirect target.
		"url": s.adminURL(),
	})
}

func (s *Service) impersonationStatus(user *AuthUser) ImpersonationStatus {
	if user == nil || user.ImpersonatedBy == "" {
		return ImpersonationStatus{}
	}
	var record Impersonation
	if err := s.db.First(&record, user.SessionID).Error; err != nil {
		return ImpersonationStatus{}
	}
	return ImpersonationStatus{
		Active: true, ActorID: user.ImpersonatedBy, TargetID: fmt.Sprint(user.ID),
		Portal: user.Portal, ExpiresAt: record.ExpiresAt.Format(time.RFC3339),
	}
}

// handleImpersonationStatus godoc
// @Summary      Get the active impersonation session
// @Tags         impersonation
// @Security     Bearer
// @Router       /auth/impersonate/status [get]
func (s *Service) handleImpersonationStatus(c *gin.Context) {
	respond(c, http.StatusOK, "Impersonation status", s.impersonationStatus(CurrentUser(c)))
}

// handleStopImpersonation godoc
// @Summary      Stop impersonating and restore the admin session
// @Tags         impersonation
// @Security     Bearer
// @Router       /auth/impersonate/stop [post]
func (s *Service) handleStopImpersonation(c *gin.Context) {
	user := CurrentUser(c)
	if user == nil || user.ImpersonatedBy == "" {
		abortError(c, goerror.Keyed(http.StatusBadRequest, goerror.ValidationFailed, nil))
		return
	}
	var record Impersonation
	if err := s.db.First(&record, user.SessionID).Error; err != nil {
		s.emitAudit(c, "impersonation.stop", false)
		abortError(c, err)
		return
	}
	if record.RevokedAt != nil {
		s.emitAudit(c, "impersonation.stop", false)
		abortError(c, goerror.Keyed(http.StatusBadRequest, goerror.ValidationFailed, nil))
		return
	}
	tokens, err := s.decryptTokens(record.EncryptedTokens)
	if err != nil {
		abortError(c, err)
		return
	}
	now := time.Now().UTC()
	res := s.db.Model(&Impersonation{}).Where("id = ? AND revoked_at IS NULL", record.ID).Update("revoked_at", now)
	if res.Error != nil {
		abortError(c, res.Error)
		return
	}
	if res.RowsAffected != 1 {
		s.emitAudit(c, "impersonation.stop", false)
		abortError(c, goerror.Keyed(http.StatusBadRequest, goerror.ValidationFailed, nil))
		return
	}
	s.setSessionCookies(c, tokens)
	s.emitAudit(c, "impersonation.stop", true)
	respond(c, http.StatusOK, "Impersonation stopped", map[string]any{"url": s.adminURL()})
}
