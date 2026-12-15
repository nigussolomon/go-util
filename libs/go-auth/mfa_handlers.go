package goauth

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/nigussolomon/go-util/libs/go-error"
)

func (s *Service) currentUserRow(c *gin.Context) (any, error) {
	auth := CurrentUser(c)
	if auth == nil {
		return nil, goerror.Keyed(http.StatusUnauthorized, goerror.AuthUnauthorized, nil)
	}
	return s.findByIdentifier(auth.Identifier)
}

// handleMFAStatus godoc
// @Summary      Get MFA status
// @Tags         mfa
// @Security     Bearer
// @Success      200 {object} MFAStatusView "MFA enrollment and recovery questions"
// @Router       /auth/mfa [get]
func (s *Service) handleMFAStatus(c *gin.Context) {
	auth := CurrentUser(c)
	if auth == nil {
		abortError(c, goerror.Keyed(http.StatusUnauthorized, goerror.AuthUnauthorized, nil))
		return
	}
	respond(c, http.StatusOK, "MFA status fetched", s.MFAStatus(fmt.Sprint(auth.ID)))
}

// handleEnableMFA godoc
// @Summary      Enable MFA after confirming an email OTP code
// @Tags         mfa
// @Security     Bearer
// @Router       /auth/mfa/enable [post]
func (s *Service) handleEnableMFA(c *gin.Context) {
	user, err := s.currentUserRow(c)
	if err != nil {
		abortError(c, err)
		return
	}
	body, err := readBody(c)
	if err != nil {
		abortError(c, err)
		return
	}
	var dto struct {
		OTPCode string `json:"otpCode"`
	}
	_ = json.Unmarshal(body, &dto)
	if err := s.EnableMFA(user, dto.OTPCode); err != nil {
		s.emitAudit(c, "mfa.enable", false)
		abortError(c, err)
		return
	}
	s.emitAudit(c, "mfa.enable", true)
	respond(c, http.StatusOK, "MFA enabled", s.MFAStatus(fmt.Sprint(CurrentUser(c).ID)))
}

// handleDisableMFA godoc
// @Summary      Disable MFA after confirming an email OTP code
// @Tags         mfa
// @Security     Bearer
// @Router       /auth/mfa/disable [post]
func (s *Service) handleDisableMFA(c *gin.Context) {
	user, err := s.currentUserRow(c)
	if err != nil {
		abortError(c, err)
		return
	}
	body, err := readBody(c)
	if err != nil {
		abortError(c, err)
		return
	}
	var dto struct {
		OTPCode string `json:"otpCode"`
	}
	_ = json.Unmarshal(body, &dto)
	if err := s.DisableMFA(user, dto.OTPCode); err != nil {
		s.emitAudit(c, "mfa.disable", false)
		abortError(c, err)
		return
	}
	s.emitAudit(c, "mfa.disable", true)
	respond(c, http.StatusOK, "MFA disabled", s.MFAStatus(fmt.Sprint(CurrentUser(c).ID)))
}

// handleSecurityQuestions godoc
// @Summary      List preset security questions
// @Tags         mfa
// @Success      200 {array} SecurityQuestionOption "Question catalog"
// @Router       /auth/security-questions [get]
func (s *Service) handleSecurityQuestions(c *gin.Context) {
	respond(c, http.StatusOK, "Security questions fetched", DefaultSecurityQuestions())
}

// handleSaveSecurityAnswers godoc
// @Summary      Save hashed answers to recovery questions
// @Tags         mfa
// @Security     Bearer
// @Router       /auth/security-questions [post]
func (s *Service) handleSaveSecurityAnswers(c *gin.Context) {
	auth := CurrentUser(c)
	if auth == nil {
		abortError(c, goerror.Keyed(http.StatusUnauthorized, goerror.AuthUnauthorized, nil))
		return
	}
	body, err := readBody(c)
	if err != nil {
		abortError(c, err)
		return
	}
	var dto struct {
		Answers []SecurityAnswerInput `json:"answers"`
	}
	_ = json.Unmarshal(body, &dto)
	if err := s.SaveSecurityAnswers(fmt.Sprint(auth.ID), dto.Answers); err != nil {
		s.emitAudit(c, "security-questions.save", false)
		abortError(c, err)
		return
	}
	s.emitAudit(c, "security-questions.save", true)
	respond(c, http.StatusOK, "Security questions saved", s.MFAStatus(fmt.Sprint(auth.ID)))
}

// handleRecoverMFA godoc
// @Summary      Recover an account by answering a configured question
// @Description  Disables MFA when the answer matches. Does not issue tokens.
// @Tags         mfa
// @Router       /auth/mfa/recover [post]
func (s *Service) handleRecoverMFA(c *gin.Context) {
	body, err := readBody(c)
	if err != nil {
		abortError(c, err)
		return
	}
	var dto struct {
		Email       string `json:"email"`
		QuestionKey string `json:"questionKey"`
		Answer      string `json:"answer"`
	}
	_ = json.Unmarshal(body, &dto)
	if !s.allowMFARecover(c, dto.Email) {
		abortError(c, invalidCredentials())
		return
	}
	if !s.RecoverMFA(dto.Email, dto.QuestionKey, dto.Answer) {
		abortError(c, invalidCredentials())
		return
	}
	respond(c, http.StatusOK, "MFA disabled, sign in to continue", nil)
}

// Per-account recovery limits. Security answers are lower entropy than
// passwords, so this cap stays on even when general rate limiting is disabled;
// the per-IP limiter alone can be bypassed by rotating source addresses.
//
// The per-account key has a larger budget than a single (account, IP) pair. A
// caller on one address can therefore only burn that pair's budget; the victim
// can still recover from another address, while IP rotation is capped by the
// global account budget. None of this is tied to RateLimit.Enabled, so it
// cannot be switched off by disabling request limits.
const (
	defaultMFARecoverLimit = 5
	defaultMFARecoverTTL   = 15 * time.Minute
	// Global account budget is this many times a single (account, IP) budget.
	defaultMFARecoverAccountMultiplier = 5
)

// allowMFARecover caps recovery attempts per (account, peer IP) pair and per
// account, independent of the per-IP route limiter. It reuses the configured
// rate-limit store so multi-replica deployments share the counters. The pair
// key uses the connection peer (or an explicitly configured trusted proxy
// header), not arbitrary client headers, so a caller cannot rotate it. On a
// store error it degrades to this process's in-memory limiter with the same
// keys and a budget capped at the default per-client limit; a transient
// shared-store outage therefore tightens the cap to one process rather than
// removing it.
func (s *Service) allowMFARecover(c *gin.Context, identifier string) bool {
	limit, ttl := defaultMFARecoverLimit, defaultMFARecoverTTL
	var store RateLimitStore = s.limiter
	if opts := s.opts.RateLimit; opts != nil {
		if opts.MFARecover.Limit > 0 && opts.MFARecover.TTLSeconds > 0 {
			limit = opts.MFARecover.Limit
			ttl = time.Duration(opts.MFARecover.TTLSeconds) * time.Second
		}
		if opts.Store != nil {
			store = opts.Store
		}
	}
	account := strings.ToLower(strings.TrimSpace(identifier))
	keys := []struct {
		name  string
		limit int
	}{
		{"mfa/recover:account:" + account, limit * defaultMFARecoverAccountMultiplier},
		{"mfa/recover:account-ip:" + account + ":" + s.securityClientIP(c), limit},
	}
	for _, entry := range keys {
		allowed, err := store.Allow(c.Request.Context(), entry.name, entry.limit, ttl)
		if err == nil {
			if !allowed {
				return false
			}
			continue
		}
		// Log route and error category only: these keys contain identifiers.
		s.logger().ErrorContext(c.Request.Context(), "goauth: rate limit store error", "route", "mfa/recover", "error", err)
		if s.storeErrorPolicy() == StoreErrorClosed {
			return false
		}
		// Default fail-open: fall back to the strict local limiter so a store
		// outage cannot remove the brute-force cap on security answers.
		// Cap the local budget at the default per-client limit: during an outage
		// the effective cap is per process, so a larger account multiplier would
		// multiply the budget across replicas.
		localLimit := entry.limit
		if localLimit > defaultMFARecoverLimit {
			localLimit = defaultMFARecoverLimit
		}
		local, localErr := s.limiter.Allow(c.Request.Context(), entry.name, localLimit, ttl)
		if localErr != nil || !local {
			return false
		}
	}
	return true
}

// handleAuthConfig exposes non-sensitive client-facing auth settings.
func (s *Service) handleAuthConfig(c *gin.Context) {
	channel := "email"
	otpEnabled := false
	if s.opts.OTP != nil {
		otpEnabled = s.opts.OTP.Enabled
		if s.opts.OTP.Channel != "" {
			channel = s.opts.OTP.Channel
		}
	}
	respond(c, http.StatusOK, "Auth config fetched", map[string]any{
		"otpChannel":    channel,
		"otpEnabled":    otpEnabled,
		"googleEnabled": s.googleEnabled(),
	})
}
