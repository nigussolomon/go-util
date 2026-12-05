package goauth

import (
	"encoding/json"
	"errors"
	"net/http"
	"reflect"
	"time"

	"github.com/gin-gonic/gin"
	goerror "github.com/nigussolomon/go-error"
	"gorm.io/gorm"
)

type PasswordResetRequestDTO struct {
	Email string `json:"email" validate:"required" example:"jane@example.com"`
}

type PasswordResetDTO struct {
	Token       string `json:"token" validate:"required" example:"e3b0c44298fc1c149afbf4c8996fb924"`
	NewPassword string `json:"newPassword" validate:"required,min=8" example:"BrandNew789!"`
}

func (s *Service) resetFields() (token, expires, attempts, lock, lastRequest string) {
	opts := s.opts.PasswordReset
	return s.schema.mustResolve(opts.TokenField, "password_reset_token_hash"),
		s.schema.mustResolve(opts.ExpiresAtField, "password_reset_token_expires_at"),
		s.schema.mustResolve(opts.AttemptsField, "password_reset_attempts"),
		s.schema.mustResolve(opts.LockUntilField, "password_reset_locked_until"),
		s.schema.mustResolve(opts.LastRequestAtField, "password_reset_last_requested_at")
}

func (s *Service) userByResetToken(token string) (any, error) {
	tokenField, _, _, _, _ := s.resetFields()
	column := s.schema.column(tokenField)
	users := s.schema.newUsers()
	if err := s.db.Where(column + " <> '' AND " + column + " IS NOT NULL").Find(users).Error; err != nil {
		return nil, err
	}
	list := reflect.ValueOf(users).Elem()
	for index := 0; index < list.Len(); index++ {
		user := list.Index(index).Addr().Interface()
		if secretMatches(s.schema.stringField(user, tokenField), token) {
			return user, nil
		}
	}
	return nil, gorm.ErrRecordNotFound
}

// RequestPasswordReset always returns success (anti-enumeration).
func (s *Service) RequestPasswordReset(c *gin.Context) error {
	body, err := readBody(c)
	if err != nil {
		return err
	}
	var dto PasswordResetRequestDTO
	_ = json.Unmarshal(body, &dto)
	identifier := dto.Email
	if identifier == "" {
		if value, ok := dtoMap(body)["email"].(string); ok {
			identifier = value
		}
	}
	if identifier == "" {
		return goerror.Keyed(http.StatusBadRequest, goerror.ValidationFailed, nil)
	}

	user, err := s.findByIdentifier(identifier)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil
	}
	if err != nil {
		return err
	}

	opts := s.opts.PasswordReset
	tokenField, expiresField, attemptsField, lockField, lastRequestField := s.resetFields()
	now := time.Now().UTC()
	if lock := s.schema.timeField(user, lockField); lock != nil && now.Before(*lock) {
		return nil
	}
	if last := s.schema.timeField(user, lastRequestField); last != nil &&
		now.Sub(*last) < time.Duration(opts.CooldownSeconds)*time.Second {
		return nil
	}
	_ = s.schema.setInt(user, attemptsField, 0)

	token, err := randomToken(opts.TokenLength)
	if err != nil {
		return err
	}
	hash, err := hashSecret(token)
	if err != nil {
		return err
	}
	expiresAt := now.Add(time.Duration(opts.TokenTTLSeconds) * time.Second)
	_ = s.schema.setString(user, tokenField, hash)
	_ = s.schema.setTime(user, expiresField, &expiresAt)
	_ = s.schema.setTime(user, lastRequestField, &now)
	if err := s.db.Save(user).Error; err != nil {
		return err
	}

	context := deliveryContext(map[string]any{}, identifier, user, opts.BuildResetContext)
	return opts.DeliverToken(OTPDelivery{
		Identifier: identifier,
		Code:       token,
		Channel:    "email",
		ExpiresAt:  expiresAt,
		Context:    context,
	})
}

// ResetPassword updates the password and invalidates every existing session.
func (s *Service) ResetPassword(c *gin.Context) error {
	body, err := readBody(c)
	if err != nil {
		return err
	}
	var dto PasswordResetDTO
	_ = json.Unmarshal(body, &dto)
	token, newPassword := dto.Token, dto.NewPassword
	if token == "" {
		if value, ok := dtoMap(body)["token"].(string); ok {
			token = value
		}
	}
	if newPassword == "" {
		if value, ok := dtoMap(body)["newPassword"].(string); ok {
			newPassword = value
		}
	}
	if token == "" || newPassword == "" {
		return invalidCredentials()
	}

	user, err := s.userByResetToken(token)
	if err != nil {
		return invalidCredentials()
	}

	tokenField, expiresField, attemptsField, lockField, lastRequestField := s.resetFields()
	now := time.Now().UTC()
	if lock := s.schema.timeField(user, lockField); lock != nil && now.Before(*lock) {
		return invalidCredentials()
	}
	if expires := s.schema.timeField(user, expiresField); expires == nil || now.After(*expires) {
		return invalidCredentials()
	}

	hash, err := hashPassword(newPassword)
	if err != nil {
		return err
	}
	_ = s.schema.setString(user, s.passkeyGoName, hash)
	_ = s.schema.setString(user, tokenField, "")
	_ = s.schema.setTime(user, expiresField, nil)
	_ = s.schema.setInt(user, attemptsField, 0)
	_ = s.schema.setTime(user, lockField, nil)
	_ = s.schema.setTime(user, lastRequestField, nil)
	if s.opts.LoginAttempts != nil {
		_ = s.schema.setInt(user, s.schema.mustResolve(s.opts.LoginAttempts.AttemptsField, "login_attempts"), 0)
		_ = s.schema.setTime(user, s.schema.mustResolve(s.opts.LoginAttempts.LockUntilField, "login_locked_until"), nil)
	}
	s.setAuditUser(c, user)
	return s.invalidateAllSessions(user)
}
