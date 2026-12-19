package goauth

import (
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
	goerror "github.com/nigussolomon/go-util/libs/go-error"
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

func (s *Service) resetTokenSecret() string {
	if s.opts.ResetTokenSecret != "" {
		return s.opts.ResetTokenSecret
	}
	return "goauth:reset:" + s.opts.JWTSecret
}

func (s *Service) userByResetToken(token string) (any, error) {
	tokenField, _, _, _, _ := s.resetFields()
	column := s.schema.column(tokenField)
	// High-entropy reset tokens are stored as a keyed HMAC-SHA256 digest, so we can
	// look the user up in O(1) by the indexed token column instead of scanning every
	// pending-reset user and running a bcrypt compare per row.
	hash := hashHighEntropyToken(s.resetTokenSecret(), token)
	user := s.schema.newUser()
	if err := s.db.Where(column+" = ?", hash).First(user).Error; err != nil {
		return nil, err
	}
	return user, nil
}

// incrementResetAttempts records a failed reset attempt for the identified user and
// locks further resets once MaxAttempts is reached. It is invoked only when a token
// is matched but expired/locked, since a non-matching token cannot be attributed to
// a specific user without the identifier in the payload.
func (s *Service) incrementResetAttempts(user any, attemptsField, lockField string) {
	attempts := s.schema.intField(user, attemptsField) + 1
	_ = s.schema.setInt(user, attemptsField, attempts)
	if attempts >= int64(s.opts.PasswordReset.MaxAttempts) {
		locked := time.Now().UTC().Add(time.Duration(s.opts.PasswordReset.LockSeconds) * time.Second)
		_ = s.schema.setTime(user, lockField, &locked)
	}
	_ = s.db.Save(user).Error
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
	claimed, err := s.claimDeliverySlot(user, lastRequestField, time.Duration(opts.CooldownSeconds)*time.Second)
	if err != nil {
		return err
	}
	if !claimed {
		return nil
	}
	_ = s.schema.setInt(user, attemptsField, 0)

	token, err := randomToken(opts.TokenLength)
	if err != nil {
		return err
	}
	expiresAt := now.Add(time.Duration(opts.TokenTTLSeconds) * time.Second)
	// Store the high-entropy token as a keyed HMAC-SHA256 digest (see userByResetToken).
	_ = s.schema.setString(user, tokenField, hashHighEntropyToken(s.resetTokenSecret(), token))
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
	if len(newPassword) < 8 {
		return goerror.Keyed(http.StatusBadRequest, goerror.ValidationFailed, nil)
	}

	user, err := s.userByResetToken(token)
	if err != nil {
		return invalidCredentials()
	}
	if !s.allowPrincipal(c, PrincipalPasswordReset, s.schema.stringField(user, s.identifierGoName)) {
		return invalidCredentials()
	}

	tokenField, expiresField, attemptsField, lockField, lastRequestField := s.resetFields()
	now := time.Now().UTC()
	if lock := s.schema.timeField(user, lockField); lock != nil && now.Before(*lock) {
		return invalidCredentials()
	}
	if expires := s.schema.timeField(user, expiresField); expires == nil || now.After(*expires) {
		// Wrong/expired token for an identified user: count it toward the lockout
		// counter so MaxAttempts + LockSeconds become effective (previously dead).
		s.incrementResetAttempts(user, attemptsField, lockField)
		return invalidCredentials()
	}

	hash, err := hashPassword(newPassword)
	if err != nil {
		return err
	}
	updates := map[string]any{
		s.schema.column(s.passkeyGoName):  hash,
		s.schema.column(tokenField):       "",
		s.schema.column(expiresField):     nil,
		s.schema.column(attemptsField):    0,
		s.schema.column(lockField):        nil,
		s.schema.column(lastRequestField): nil,
	}
	if s.opts.LoginAttempts != nil {
		updates[s.schema.column(s.schema.mustResolve(s.opts.LoginAttempts.AttemptsField, "login_attempts"))] = 0
		updates[s.schema.column(s.schema.mustResolve(s.opts.LoginAttempts.LockUntilField, "login_locked_until"))] = nil
	}
	tokenHash := hashHighEntropyToken(s.resetTokenSecret(), token)
	result := s.db.Model(user).
		Where(s.schema.pkDBName+" = ?", s.schema.primaryKey(user)).
		Where(s.schema.column(tokenField)+" = ?", tokenHash).
		Where(s.schema.column(expiresField)+" > ?", now).
		Updates(updates)
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected != 1 {
		return invalidCredentials()
	}
	s.setAuditUser(c, user)
	return s.invalidateAllSessions(user)
}
