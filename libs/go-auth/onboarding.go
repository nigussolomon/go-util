package goauth

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/golang-jwt/jwt/v5"
	goerror "github.com/nigussolomon/go-error"
	"gorm.io/gorm"
)

type OnboardingStartDTO struct {
	Email string `json:"email" validate:"required" example:"invitee@example.com"`
}

type OnboardingCompleteDTO struct {
	Email string `json:"email" validate:"required" example:"invitee@example.com"`
	Code  string `json:"code" validate:"required" example:"482913"`
}

type OnboardingCreateUserDTO struct {
	Email string `json:"email" validate:"required" example:"invitee@example.com"`
}

func (s *Service) pendingAttempt(identifier string) (*OnboardingAttempt, error) {
	var attempt OnboardingAttempt
	err := s.db.Where("identifier = ? AND consumed_at IS NULL", identifier).First(&attempt).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return &OnboardingAttempt{Identifier: identifier}, nil
	}
	return &attempt, err
}

// StartOnboarding sends an OTP to an invitee on behalf of an agent.
func (s *Service) StartOnboarding(c *gin.Context) error {
	body, err := readBody(c)
	if err != nil {
		return err
	}
	var dto OnboardingStartDTO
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
	if _, err := s.findByIdentifier(identifier); err == nil {
		return goerror.Keyed(http.StatusConflict, goerror.AuthUserAlreadyExists, nil)
	}

	opts := s.opts.Onboarding
	attempt, err := s.pendingAttempt(identifier)
	if err != nil {
		return err
	}
	now := time.Now().UTC()
	if lock := attempt.LockedUntil; lock != nil && now.Before(*lock) {
		return nil
	}
	if !attempt.CreatedAt.IsZero() && now.Sub(attempt.CreatedAt) < time.Duration(opts.CooldownSeconds)*time.Second {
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
	attempt.CodeHash = hash
	attempt.ExpiresAt = now.Add(time.Duration(opts.TTLSeconds) * time.Second)
	attempt.Attempts = 0
	attempt.LockedUntil = nil
	attempt.Metadata = opts.Metadata
	attempt.CreatedAt = now
	if attempt.ID == 0 {
		if err := s.db.Create(attempt).Error; err != nil {
			return err
		}
	} else if err := s.db.Save(attempt).Error; err != nil {
		return err
	}

	context := deliveryContext(map[string]any{}, identifier, nil, opts.BuildDeliveryContext)
	return opts.DeliverCode(OTPDelivery{
		Identifier: identifier, Code: code, Channel: opts.Channel,
		ExpiresAt: attempt.ExpiresAt, Metadata: opts.Metadata, Context: context,
	})
}

// CompleteOnboarding validates the invitee's code and returns a single-use token.
func (s *Service) CompleteOnboarding(c *gin.Context) (string, error) {
	body, err := readBody(c)
	if err != nil {
		return "", err
	}
	var dto OnboardingCompleteDTO
	_ = json.Unmarshal(body, &dto)
	identifier, code := dto.Email, dto.Code
	if identifier == "" {
		if value, ok := dtoMap(body)["email"].(string); ok {
			identifier = value
		}
	}
	if code == "" {
		if value, ok := dtoMap(body)["code"].(string); ok {
			code = value
		}
	}
	if identifier == "" || code == "" {
		return "", goerror.Keyed(http.StatusBadRequest, goerror.ValidationFailed, nil)
	}

	opts := s.opts.Onboarding
	attempt, err := s.pendingAttempt(identifier)
	if err != nil || attempt.ID == 0 {
		return "", invalidCredentials()
	}
	now := time.Now().UTC()
	if lock := attempt.LockedUntil; lock != nil && now.Before(*lock) {
		return "", invalidCredentials()
	}
	if now.After(attempt.ExpiresAt) || !secretMatches(attempt.CodeHash, code) {
		attempt.Attempts++
		if attempt.Attempts >= opts.MaxAttempts {
			locked := now.Add(time.Duration(opts.LockSeconds) * time.Second)
			attempt.LockedUntil = &locked
		}
		_ = s.db.Save(attempt).Error
		return "", invalidCredentials()
	}

	secret := opts.OnboardingTokenSecret
	if secret == "" {
		secret = s.opts.JWTSecret
	}
	claims := TokenClaims{
		UserID: identifier, Type: "onboarding", Purpose: "onboarding",
		Nonce: fmt.Sprint(attempt.ID),
		RegisteredClaims: jwt.RegisteredClaims{
			IssuedAt:  jwt.NewNumericDate(now),
			ExpiresAt: jwt.NewNumericDate(now.Add(opts.OnboardingTokenExpiresIn)),
		},
	}
	return jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString([]byte(secret))
}

// CreateUserFromOnboarding consumes the single-purpose token and creates the user.
func (s *Service) CreateUserFromOnboarding(c *gin.Context) (Tokens, error) {
	body, err := readBody(c)
	if err != nil {
		return Tokens{}, err
	}
	var dto OnboardingCreateUserDTO
	_ = json.Unmarshal(body, &dto)
	identifier := dto.Email
	if identifier == "" {
		if value, ok := dtoMap(body)["email"].(string); ok {
			identifier = value
		}
	}
	if identifier == "" {
		return Tokens{}, goerror.Keyed(http.StatusBadRequest, goerror.ValidationFailed, nil)
	}
	if _, err := s.findByIdentifier(identifier); err == nil {
		return Tokens{}, goerror.Keyed(http.StatusConflict, goerror.AuthUserAlreadyExists, nil)
	}

	attempt, err := s.pendingAttempt(identifier)
	if err != nil || attempt.ID == 0 {
		return Tokens{}, invalidCredentials()
	}

	user := s.schema.newUser()
	hookContext := &RegisterHookContext{Payload: map[string]any{"email": identifier}, DB: s.db}
	if s.opts.RegisterHooks.BeforeRegister != nil {
		if err := s.opts.RegisterHooks.BeforeRegister(hookContext); err != nil {
			return Tokens{}, err
		}
		s.applyPayload(user, hookContext.Payload)
	}
	_ = s.schema.setString(user, s.identifierGoName, identifier)
	if s.opts.Verification != nil {
		verifiedField, verifiedAtField, _, _, _, _, _ := s.verificationFields()
		now := time.Now().UTC()
		_ = s.schema.setBool(user, verifiedField, true)
		_ = s.schema.setTime(user, verifiedAtField, &now)
	}
	if err := s.db.Create(user).Error; err != nil {
		return Tokens{}, err
	}
	if s.opts.RegisterHooks.AfterRegister != nil {
		hookContext.Entity = user
		hookContext.UserID = s.schema.primaryKey(user)
		if err := s.opts.RegisterHooks.AfterRegister(hookContext); err != nil {
			return Tokens{}, err
		}
	}

	now := time.Now().UTC()
	attempt.ConsumedAt = &now
	if err := s.db.Save(attempt).Error; err != nil {
		return Tokens{}, err
	}
	return s.issueTokens(user)
}

func (s *Service) OnboardingJWTMiddleware() gin.HandlerFunc {
	return func(c *gin.Context) {
		raw := extractBearer(c)
		if raw == "" {
			c.Error(goerror.Keyed(http.StatusUnauthorized, goerror.AuthUnauthorized, nil))
			c.Abort()
			return
		}
		secret := s.opts.Onboarding.OnboardingTokenSecret
		if secret == "" {
			secret = s.opts.JWTSecret
		}
		claims := &TokenClaims{}
		token, err := jwt.ParseWithClaims(raw, claims, func(*jwt.Token) (any, error) {
			return []byte(secret), nil
		}, jwt.WithValidMethods([]string{"HS256"}), jwt.WithExpirationRequired())
		if err != nil || !token.Valid || claims.Type != "onboarding" || claims.Purpose != "onboarding" {
			c.Error(goerror.Keyed(http.StatusUnauthorized, goerror.AuthUnauthorized, nil))
			c.Abort()
			return
		}
		SetCurrentUser(c, &AuthUser{ID: claims.UserID, Identifier: claims.UserID})
		c.Next()
	}
}
