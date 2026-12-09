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

type OTPRequestDTO struct {
	Email string `json:"email" validate:"required" example:"jane@example.com"`
}

type OTPLoginDTO struct {
	Email string `json:"email" validate:"required" example:"jane@example.com"`
	Code  string `json:"otpCode" validate:"required" example:"482913"`
}

type OTPDeliveryDTO struct {
	Email string `json:"email" validate:"required" example:"jane@example.com"`
}

type VerificationVerifyDTO struct {
	Email string `json:"email" example:"jane@example.com"`
	Code  string `json:"code" validate:"required" example:"482913"`
}

func (s *Service) otpFields() (code, expires, attempts, lastSent, lock, input string) {
	opts := s.opts.OTP
	return s.schema.mustResolve(opts.CodeField, "otp_code_hash"),
		s.schema.mustResolve(opts.ExpiresAtField, "otp_code_expires_at"),
		s.schema.mustResolve(opts.AttemptsField, "otp_request_attempts"),
		s.schema.mustResolve(opts.LastSentAtField, "otp_last_sent_at"),
		s.schema.mustResolve(opts.LockUntilField, "otp_locked_until"),
		opts.InputCodeField
}

// RequestOTP generates a code, stores its hash, and invokes the delivery callback.
// It always reports success to avoid account enumeration.
func (s *Service) RequestOTP(c *gin.Context) error {
	body, err := readBody(c)
	if err != nil {
		return err
	}
	var dto OTPRequestDTO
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

	codeField, expiresField, attemptsField, lastSentField, lockField, _ := s.otpFields()
	opts := s.opts.OTP
	now := time.Now().UTC()

	if lock := s.schema.timeField(user, lockField); lock != nil && now.Before(*lock) {
		return nil
	}
	if last := s.schema.timeField(user, lastSentField); last != nil &&
		now.Sub(*last) < time.Duration(opts.CooldownSeconds)*time.Second {
		return nil
	}
	_ = s.schema.setInt(user, attemptsField, 0)

	code, err := generateCode(opts.CodeLength)
	if err != nil {
		return err
	}
	hash, err := hashSecret(code)
	if err != nil {
		return err
	}
	expiresAt := now.Add(time.Duration(opts.TTLSeconds) * time.Second)
	_ = s.schema.setString(user, codeField, hash)
	_ = s.schema.setTime(user, expiresField, &expiresAt)
	_ = s.schema.setTime(user, lastSentField, &now)
	if err := s.db.Save(user).Error; err != nil {
		return err
	}

	context := deliveryContext(map[string]any{}, identifier, user, opts.BuildDeliveryContext)
	return opts.DeliverCode(OTPDelivery{
		Identifier: identifier,
		Code:       code,
		Channel:    opts.Channel,
		ExpiresAt:  expiresAt,
		Metadata:   opts.Metadata,
		Context:    context,
	})
}

// LoginWithOTP validates a code and issues tokens, clearing the OTP state.
func (s *Service) LoginWithOTP(c *gin.Context) (Tokens, error) {
	body, err := readBody(c)
	if err != nil {
		return Tokens{}, err
	}
	var dto OTPLoginDTO
	_ = json.Unmarshal(body, &dto)
	identifier := dto.Email
	if identifier == "" {
		if value, ok := dtoMap(body)["email"].(string); ok {
			identifier = value
		}
	}
	code := dto.Code
	if code == "" {
		if value, ok := dtoMap(body)["otpCode"].(string); ok {
			code = value
		}
	}
	if identifier == "" || code == "" {
		return Tokens{}, goerror.Keyed(http.StatusBadRequest, goerror.ValidationFailed, nil)
	}

	user, err := s.findByIdentifier(identifier)
	if err != nil || !s.isVerified(user) {
		return Tokens{}, invalidCredentials()
	}
	if !s.isActive(user) {
		return Tokens{}, invalidCredentials()
	}

	opts := s.opts.OTP
	codeField, expiresField, attemptsField, _, lockField, _ := s.otpFields()
	now := time.Now().UTC()
	if lock := s.schema.timeField(user, lockField); lock != nil && now.Before(*lock) {
		return Tokens{}, invalidCredentials()
	}
	if expires := s.schema.timeField(user, expiresField); expires == nil || now.After(*expires) {
		return Tokens{}, invalidCredentials()
	}
	if !secretMatches(s.schema.stringField(user, codeField), code) {
		attempts := s.schema.intField(user, attemptsField) + 1
		_ = s.schema.setInt(user, attemptsField, attempts)
		if attempts >= int64(opts.MaxAttempts) {
			locked := now.Add(time.Duration(opts.LockSeconds) * time.Second)
			_ = s.schema.setTime(user, lockField, &locked)
		}
		_ = s.db.Save(user).Error
		return Tokens{}, invalidCredentials()
	}

	_ = s.schema.setString(user, codeField, "")
	_ = s.schema.setTime(user, expiresField, nil)
	_ = s.schema.setInt(user, attemptsField, 0)
	_ = s.schema.setTime(user, lockField, nil)
	if err := s.db.Save(user).Error; err != nil {
		return Tokens{}, err
	}
	s.setAuditUser(c, user)
	return s.issueTokens(user)
}
