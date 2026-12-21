package goauth

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
	goerror "github.com/nigussolomon/go-util/libs/go-error"
	"gorm.io/gorm"
)

type telegramInitDataRequest struct {
	BotID    string `json:"botId,omitempty"`
	InitData string `json:"initData" validate:"required"`
}

type telegramIdentityResponse struct {
	BotID          string `json:"botId"`
	TelegramUserID string `json:"telegramUserId"`
	Username       string `json:"username,omitempty"`
	FirstName      string `json:"firstName,omitempty"`
	LastName       string `json:"lastName,omitempty"`
}

// handleTelegramVerify validates Mini App initData and returns a short-lived
// link token that may be submitted by normal registration or Google callback.
// It never creates or authenticates a user.
// @Summary Verify Telegram Mini App initData
// @Tags authentication
// @Accept json
// @Produce json
// @Param payload body telegramInitDataRequest true "Telegram initData"
// @Success 200 {object} map[string]any
// @Failure 400 {object} goerror.AppError
// @Router /auth/telegram/verify [post]
func (s *Service) handleTelegramVerify(c *gin.Context) {
	if !s.telegramEnabled() {
		abortError(c, goerror.Keyed(http.StatusBadRequest, goerror.AuthPermissionDenied, nil))
		return
	}
	var input telegramInitDataRequest
	if err := c.ShouldBindJSON(&input); err != nil {
		abortError(c, goerror.Keyed(http.StatusBadRequest, goerror.ValidationFailed, nil))
		return
	}
	identity, err := s.VerifyTelegramInitData(c.Request.Context(), input.BotID, input.InitData)
	if err != nil {
		abortError(c, goerror.Keyed(http.StatusUnauthorized, goerror.AuthUnauthorized, nil))
		return
	}
	linkToken, err := s.createTelegramLinkToken(identity)
	if err != nil {
		abortError(c, err)
		return
	}
	respond(c, http.StatusOK, "Telegram identity verified", map[string]any{
		"linkToken": linkToken,
		"identity": telegramIdentityResponse{
			BotID:          identity.BotID,
			TelegramUserID: identity.TelegramUserID,
			Username:       identity.Username,
			FirstName:      identity.FirstName,
			LastName:       identity.LastName,
		},
	})
}

// handleTelegramLogin performs silent Mini App login for an already linked
// Telegram identity. Unknown identities receive a link token and must register.
// @Summary Login from Telegram Mini App
// @Tags authentication
// @Accept json
// @Produce json
// @Param payload body telegramInitDataRequest true "Telegram initData"
// @Success 200 {object} map[string]any
// @Failure 400 {object} goerror.AppError
// @Router /auth/telegram/login [post]
func (s *Service) handleTelegramLogin(c *gin.Context) {
	if !s.telegramEnabled() {
		abortError(c, goerror.Keyed(http.StatusBadRequest, goerror.AuthPermissionDenied, nil))
		return
	}
	var input telegramInitDataRequest
	if err := c.ShouldBindJSON(&input); err != nil {
		abortError(c, goerror.Keyed(http.StatusBadRequest, goerror.ValidationFailed, nil))
		return
	}
	identity, err := s.VerifyTelegramInitData(c.Request.Context(), input.BotID, input.InitData)
	if err != nil {
		abortError(c, goerror.Keyed(http.StatusUnauthorized, goerror.AuthUnauthorized, nil))
		return
	}
	linkToken, err := s.createTelegramLinkToken(identity)
	if err != nil {
		abortError(c, err)
		return
	}
	user, err := s.findTelegramUser(c, identity.BotID, identity.TelegramUserID)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			respond(c, http.StatusOK, "Telegram identity is not linked", map[string]any{
				"needsRegistration": true,
				"linkToken":         linkToken,
				"identity": telegramIdentityResponse{
					BotID:          identity.BotID,
					TelegramUserID: identity.TelegramUserID,
					Username:       identity.Username,
					FirstName:      identity.FirstName,
					LastName:       identity.LastName,
				},
			})
			return
		}
		abortError(c, err)
		return
	}
	if !s.isActive(user) {
		s.emitAudit(c, "telegram.login", false)
		abortError(c, goerror.Keyed(http.StatusUnauthorized, goerror.AuthUnauthorized, nil))
		return
	}
	if !s.portalAllowed(c, user) {
		abortError(c, goerror.Keyed(http.StatusForbidden, goerror.AuthPermissionDenied, nil))
		return
	}
	if s.mfaEnabled(user) {
		abortError(c, goerror.Keyed(http.StatusBadRequest, goerror.AuthPermissionDenied, nil))
		return
	}
	tokens, err := s.issueTokens(user)
	if err != nil {
		s.emitAudit(c, "telegram.login", false)
		abortError(c, err)
		return
	}
	s.setAuditUser(c, user)
	s.emitAudit(c, "telegram.login", true)
	s.setSessionCookies(c, tokens)
	respond(c, http.StatusOK, "Telegram login succeeded", tokens)
}

// handleTelegramLink links an already verified Telegram identity to the
// authenticated consumer user.
// @Summary Link Telegram identity
// @Tags authentication
// @Accept json
// @Produce json
// @Param payload body telegramInitDataRequest true "Telegram initData"
// @Success 200 {object} map[string]any
// @Security Bearer
// @Router /auth/telegram/link [post]
func (s *Service) handleTelegramLink(c *gin.Context) {
	if !s.telegramEnabled() {
		abortError(c, goerror.Keyed(http.StatusBadRequest, goerror.AuthPermissionDenied, nil))
		return
	}
	auth := CurrentUser(c)
	if auth == nil {
		abortError(c, goerror.Keyed(http.StatusUnauthorized, goerror.AuthUnauthorized, nil))
		return
	}
	var input telegramInitDataRequest
	if err := c.ShouldBindJSON(&input); err != nil {
		abortError(c, goerror.Keyed(http.StatusBadRequest, goerror.ValidationFailed, nil))
		return
	}
	identity, err := s.VerifyTelegramInitData(c.Request.Context(), input.BotID, input.InitData)
	if err != nil {
		abortError(c, goerror.Keyed(http.StatusUnauthorized, goerror.AuthUnauthorized, nil))
		return
	}
	if err := s.LinkTelegramUser(c.Request.Context(), fmt.Sprint(auth.ID), identity); err != nil {
		abortError(c, err)
		return
	}
	s.emitAudit(c, "telegram.link", true)
	respond(c, http.StatusOK, "Telegram identity linked", map[string]any{"linked": true})
}

// LinkTelegramUser links a verified identity to a consumer user ID.
func (s *Service) LinkTelegramUser(ctx context.Context, userID string, identity *TelegramIdentity) error {
	if identity == nil || identity.BotID == "" || identity.TelegramUserID == "" {
		return errors.New("goauth: invalid Telegram identity")
	}
	return s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var existing TelegramAccount
		err := tx.Where("bot_id = ? AND telegram_user_id = ? AND revoked_at IS NULL", identity.BotID, identity.TelegramUserID).First(&existing).Error
		if err == nil {
			if existing.UserID == userID {
				return nil
			}
			return goerror.Keyed(http.StatusConflict, goerror.DBDuplicateEntry, nil)
		}
		if !errors.Is(err, gorm.ErrRecordNotFound) {
			return err
		}
		account := TelegramAccount{
			UserID:         userID,
			BotID:          identity.BotID,
			TelegramUserID: identity.TelegramUserID,
			Username:       identity.Username,
			FirstName:      identity.FirstName,
			LastName:       identity.LastName,
			AuthDate:       identity.AuthDate,
			LinkedAt:       time.Now().UTC(),
		}
		return tx.Create(&account).Error
	})
}
