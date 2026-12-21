package goauth

import (
	"encoding/json"
	"fmt"
	"net/http"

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

// allowMFARecover is the recovery-specific entry point to the shared
// per-principal limiter. Recovery stays capped even when general rate limiting
// is disabled, because security answers are lower entropy than passwords.
func (s *Service) allowMFARecover(c *gin.Context, identifier string) bool {
	return s.allowPrincipal(c, PrincipalMFARecover, identifier)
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
		"otpChannel":      channel,
		"otpEnabled":      otpEnabled,
		"googleEnabled":   s.googleEnabled(),
		"telegramEnabled": s.telegramEnabled(),
	})
}
