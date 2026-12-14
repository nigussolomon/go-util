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

func (s *Service) isVerified(user any) bool {
	if s.opts.Verification == nil || !s.opts.Verification.Enabled {
		return true
	}
	verifiedField, _, _, _, _, _, _ := s.verificationFields()
	return s.schema.boolField(user, verifiedField)
}

func (s *Service) verificationFields() (verified, verifiedAt, codeHash, expires, attempts, lastSent, lock string) {
	opts := s.opts.Verification
	return s.schema.mustResolve(opts.VerifiedField, "is_verified"),
		s.schema.mustResolve(opts.VerifiedAtField, "verified_at"),
		s.schema.mustResolve(opts.CodeHashField, "verification_code_hash"),
		s.schema.mustResolve(opts.ExpiresAtField, "verification_code_expires_at"),
		s.schema.mustResolve(opts.AttemptsField, "verification_attempts"),
		s.schema.mustResolve(opts.LastSentAtField, "verification_last_sent_at"),
		s.schema.mustResolve(opts.LockUntilField, "verification_locked_until")
}

func (s *Service) sendVerificationCode(user any, identifier string) error {
	opts := s.opts.Verification
	_, _, codeField, expiresField, _, lastSentField, _ := s.verificationFields()
	claimed, err := s.claimDeliverySlot(user, lastSentField, time.Duration(opts.CooldownSeconds)*time.Second)
	if err != nil {
		return err
	}
	if !claimed {
		return nil
	}
	code, err := generateCode(opts.CodeLength)
	if err != nil {
		return err
	}
	hash, err := hashSecret(code)
	if err != nil {
		return err
	}
	expiresAt := time.Now().UTC().Add(time.Duration(opts.TTLSeconds) * time.Second)
	now := time.Now().UTC()
	_ = s.schema.setString(user, codeField, hash)
	_ = s.schema.setTime(user, expiresField, &expiresAt)
	_ = s.schema.setTime(user, lastSentField, &now)
	if err := s.db.Save(user).Error; err != nil {
		return err
	}
	context := deliveryContext(map[string]any{}, identifier, user, nil)
	return opts.DeliverCode(OTPDelivery{
		Identifier: identifier,
		Code:       code,
		Channel:    opts.Channel,
		ExpiresAt:  expiresAt,
		Context:    context,
	})
}

// VerifyAccount validates a code, marks the account verified, and issues tokens.
func (s *Service) VerifyAccount(c *gin.Context) (Tokens, error) {
	body, err := readBody(c)
	if err != nil {
		return Tokens{}, err
	}
	var dto VerificationVerifyDTO
	_ = json.Unmarshal(body, &dto)
	code := dto.Code
	if code == "" {
		if value, ok := dtoMap(body)["code"].(string); ok {
			code = value
		}
	}
	if code == "" {
		return Tokens{}, goerror.Keyed(http.StatusBadRequest, goerror.ValidationFailed, nil)
	}

	var user any
	if dto.Email != "" {
		user, err = s.findByIdentifier(dto.Email)
	} else if authUser := CurrentUser(c); authUser != nil {
		user, err = s.userByID(convertID(s.schema, fmt.Sprint(authUser.ID)))
	} else {
		err = gorm.ErrRecordNotFound
	}
	if err != nil {
		return Tokens{}, invalidCredentials()
	}

	opts := s.opts.Verification
	verifiedField, verifiedAtField, codeField, expiresField, attemptsField, _, lockField := s.verificationFields()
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
			// Invalidate the pending code on max attempts so it cannot be brute-forced
			// once the lockout window expires, and lock further attempts.
			_ = s.schema.setString(user, codeField, "")
			_ = s.schema.setTime(user, expiresField, nil)
			locked := now.Add(time.Duration(opts.LockSeconds) * time.Second)
			_ = s.schema.setTime(user, lockField, &locked)
		}
		_ = s.db.Save(user).Error
		return Tokens{}, invalidCredentials()
	}

	consumed, err := s.consumeOneTimeCode(user, codeField, expiresField, attemptsField, lockField, map[string]any{
		s.schema.column(verifiedField):   true,
		s.schema.column(verifiedAtField): now,
	})
	if err != nil {
		return Tokens{}, err
	}
	if !consumed {
		return Tokens{}, invalidCredentials()
	}
	return s.issueTokens(user)
}

// ResendVerification always reports success (anti-enumeration).
func (s *Service) ResendVerification(c *gin.Context) error {
	body, _ := readBody(c)
	var dto PasswordResetRequestDTO
	_ = json.Unmarshal(body, &dto)
	identifier := dto.Email
	if identifier == "" {
		if value, ok := dtoMap(body)["email"].(string); ok {
			identifier = value
		}
	}
	if identifier == "" {
		if authUser := CurrentUser(c); authUser != nil {
			identifier = authUser.Identifier
		}
	}
	if identifier == "" {
		return nil
	}

	user, err := s.findByIdentifierWithDB(s.dbWithContext(c), identifier)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	if s.isVerified(user) {
		return nil
	}
	_, _, _, _, _, lastSentField, lockField := s.verificationFields()
	if lock := s.schema.timeField(user, lockField); lock != nil && time.Now().UTC().Before(*lock) {
		return nil
	}
	if last := s.schema.timeField(user, lastSentField); last != nil &&
		time.Since(*last) < time.Duration(s.opts.Verification.CooldownSeconds)*time.Second {
		return nil
	}
	return s.sendVerificationCode(user, identifier)
}
