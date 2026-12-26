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
	Email      string `json:"email" example:"jane@example.com"`
	Phone      string `json:"phone" example:"+251912345678"`
	Identifier string `json:"identifier" example:"jane@example.com"`
}

type OTPLoginDTO struct {
	Email      string `json:"email" example:"jane@example.com"`
	Phone      string `json:"phone" example:"+251912345678"`
	Identifier string `json:"identifier" example:"jane@example.com"`
	Code       string `json:"otpCode" validate:"required" example:"482913"`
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
	identifier := otpIdentifier(dto.Email, dto.Phone, dto.Identifier, body)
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

	return s.sendOTP(user, identifier)
}

// LoginWithOTP validates a code and issues tokens, clearing the OTP state.
func (s *Service) LoginWithOTP(c *gin.Context) (Tokens, error) {
	body, err := readBody(c)
	if err != nil {
		return Tokens{}, err
	}
	var dto OTPLoginDTO
	_ = json.Unmarshal(body, &dto)
	identifier := otpIdentifier(dto.Email, dto.Phone, dto.Identifier, body)
	code := dto.Code
	if code == "" {
		if value, ok := dtoMap(body)["otpCode"].(string); ok {
			code = value
		}
	}
	if identifier == "" || code == "" {
		return Tokens{}, goerror.Keyed(http.StatusBadRequest, goerror.ValidationFailed, nil)
	}
	if !s.allowPrincipal(c, PrincipalOTPLogin, identifier) {
		return Tokens{}, invalidCredentials()
	}

	user, err := s.findByIdentifier(identifier)
	if err != nil || !s.isVerified(user) {
		return Tokens{}, invalidCredentials()
	}
	if !s.isActive(user) {
		return Tokens{}, invalidCredentials()
	}
	// Never allow passwordless OTP login to downgrade an MFA-enabled account.
	if s.mfaEnabled(user) {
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

	consumed, err := s.consumeOneTimeCode(user, codeField, expiresField, attemptsField, lockField, nil)
	if err != nil {
		return Tokens{}, err
	}
	if !consumed {
		return Tokens{}, invalidCredentials()
	}
	s.setAuditUser(c, user)
	return s.issueTokens(user)
}

// sendOTP generates and delivers an email code, storing only its hash on the
// consumer user. Shared by the public OTP endpoint and the MFA login challenge.
func (s *Service) sendOTP(user any, identifier string) error {
	opts := s.opts.OTP
	codeField, expiresField, attemptsField, lastSentField, lockField, _ := s.otpFields()
	now := time.Now().UTC()
	if lock := s.schema.timeField(user, lockField); lock != nil && now.Before(*lock) {
		return nil
	}
	claimed, err := s.claimDeliverySlot(user, lastSentField, time.Duration(opts.CooldownSeconds)*time.Second)
	if err != nil {
		return err
	}
	if !claimed {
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

// verifyAndConsumeOTP validates a code and clears the OTP state on success.
func (s *Service) verifyAndConsumeOTP(user any, code string) bool {
	opts := s.opts.OTP
	codeField, expiresField, attemptsField, _, lockField, _ := s.otpFields()
	now := time.Now().UTC()
	if lock := s.schema.timeField(user, lockField); lock != nil && now.Before(*lock) {
		return false
	}
	if expires := s.schema.timeField(user, expiresField); expires == nil || now.After(*expires) {
		return false
	}
	if !secretMatches(s.schema.stringField(user, codeField), code) {
		attempts := s.schema.intField(user, attemptsField) + 1
		_ = s.schema.setInt(user, attemptsField, attempts)
		if attempts >= int64(opts.MaxAttempts) {
			locked := now.Add(time.Duration(opts.LockSeconds) * time.Second)
			_ = s.schema.setTime(user, lockField, &locked)
		}
		_ = s.db.Save(user).Error
		return false
	}
	consumed, err := s.consumeOneTimeCode(user, codeField, expiresField, attemptsField, lockField, nil)
	return err == nil && consumed
}

// otpIdentifier accepts any supported identifier field so the same OTP routes
// work for email, phone/SMS or a generic identifier configured by the host app.
func otpIdentifier(email, phone, identifier string, body []byte) string {
	values := dtoMap(body)
	for _, candidate := range []string{identifier, email, phone} {
		if candidate != "" {
			return candidate
		}
	}
	for _, key := range []string{"identifier", "email", "phone"} {
		if value, ok := values[key].(string); ok && value != "" {
			return value
		}
	}
	return ""
}
