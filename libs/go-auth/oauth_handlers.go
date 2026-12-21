package goauth

import (
	"crypto/subtle"
	"fmt"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
	goerror "github.com/nigussolomon/go-util/libs/go-error"
)

func (s *Service) setOAuthStateCookie(c *gin.Context, state string) {
	cfg, ok := s.cookieConfig()
	path := "/"
	secure := false
	if ok {
		path = cfg.Path
		secure = cfg.Secure
	}
	c.SetSameSite(http.SameSiteLaxMode)
	c.SetCookie(oauthStateCookie, state, oauthStateTTL, path, "", secure, true)
}

func (s *Service) clearOAuthStateCookie(c *gin.Context) {
	cfg, ok := s.cookieConfig()
	path := "/"
	secure := false
	if ok {
		path = cfg.Path
		secure = cfg.Secure
	}
	c.SetCookie(oauthStateCookie, "", -1, path, "", secure, true)
}

func (s *Service) setTelegramLinkCookie(c *gin.Context, token string) {
	cfg, ok := s.cookieConfig()
	path := "/"
	secure := false
	if ok {
		path = cfg.Path
		secure = cfg.Secure
	}
	c.SetSameSite(http.SameSiteLaxMode)
	c.SetCookie(oauthTelegramCookie, token, oauthStateTTL, path, "", secure, true)
}

func (s *Service) clearTelegramLinkCookie(c *gin.Context) {
	cfg, ok := s.cookieConfig()
	path := "/"
	secure := false
	if ok {
		path = cfg.Path
		secure = cfg.Secure
	}
	c.SetCookie(oauthTelegramCookie, "", -1, path, "", secure, true)
}

func (s *Service) oauthClientURL(c *gin.Context, query string) string {
	target := "/"
	if s.googleEnabled() && s.opts.OAuth.Google.ClientURL != "" {
		target = s.opts.OAuth.Google.ClientURL
	}
	if query != "" {
		separator := "?"
		if strings.Contains(target, "?") {
			separator = "&"
		}
		target += separator + query
	}
	return target
}

func (s *Service) handleGoogleStart(c *gin.Context) {
	if !s.googleEnabled() {
		abortError(c, goerror.Keyed(http.StatusBadRequest, goerror.AuthPermissionDenied, nil))
		return
	}
	state, err := randomToken(32)
	if err != nil {
		abortError(c, err)
		return
	}
	s.setOAuthStateCookie(c, state)
	if telegramLinkToken := c.Query("telegramLinkToken"); telegramLinkToken != "" {
		if _, err := s.verifyTelegramLinkToken(telegramLinkToken); err == nil {
			s.setTelegramLinkCookie(c, telegramLinkToken)
		}
	}
	c.Redirect(http.StatusFound, s.googleAuthURL(state))
}

func (s *Service) handleGoogleCallback(c *gin.Context) {
	if !s.googleEnabled() {
		abortError(c, goerror.Keyed(http.StatusBadRequest, goerror.AuthPermissionDenied, nil))
		return
	}
	state, err := c.Cookie(oauthStateCookie)
	if err != nil || state == "" || subtle.ConstantTimeCompare([]byte(c.Query("state")), []byte(state)) != 1 {
		s.clearOAuthStateCookie(c)
		c.Redirect(http.StatusFound, s.oauthClientURL(c, "oauth=invalid_state"))
		return
	}
	s.clearOAuthStateCookie(c)
	if c.Query("error") != "" || c.Query("code") == "" {
		c.Redirect(http.StatusFound, s.oauthClientURL(c, "oauth=denied"))
		return
	}
	accessToken, err := s.exchangeGoogleCode(c.Request.Context(), c.Query("code"))
	if err != nil {
		c.Redirect(http.StatusFound, s.oauthClientURL(c, "oauth=exchange_failed"))
		return
	}
	info, err := s.googleUser(c.Request.Context(), accessToken)
	if err != nil || info.ID == "" || info.Email == "" || !info.VerifiedEmail {
		c.Redirect(http.StatusFound, s.oauthClientURL(c, "oauth=unverified"))
		return
	}
	user, isNew, err := s.prepareOAuthUser(info)
	if err != nil {
		c.Redirect(http.StatusFound, s.oauthClientURL(c, "oauth=link_failed"))
		return
	}
	if !s.isActive(user) {
		s.emitAudit(c, "oauth.connect", false)
		c.Redirect(http.StatusFound, s.oauthClientURL(c, "oauth=inactive"))
		return
	}
	portalOK := s.portalAllowedWithLinks(c, nil)
	if !isNew {
		portalOK = s.portalAllowed(c, user)
	}
	if !portalOK {
		c.Redirect(http.StatusFound, s.oauthClientURL(c, "oauth=portal_denied"))
		return
	}
	if err := s.persistOAuthUser(user, isNew, info); err != nil {
		c.Redirect(http.StatusFound, s.oauthClientURL(c, "oauth=link_failed"))
		return
	}
	if telegramLinkToken, err := c.Cookie(oauthTelegramCookie); err == nil && telegramLinkToken != "" {
		if identity, err := s.verifyTelegramLinkToken(telegramLinkToken); err == nil {
			if err := s.LinkTelegramUser(c.Request.Context(), fmt.Sprint(s.schema.primaryKey(user)), identity); err != nil {
				c.Redirect(http.StatusFound, s.oauthClientURL(c, "oauth=link_failed"))
				return
			}
		}
		s.clearTelegramLinkCookie(c)
	}
	s.setAuditUser(c, user)
	if s.mfaEnabled(user) {
		if s.opts.OTP == nil || !s.opts.OTP.Enabled {
			s.emitAudit(c, "oauth.connect", false)
			c.Redirect(http.StatusFound, s.oauthClientURL(c, "oauth=mfa_unavailable"))
			return
		}
		identifier := s.schema.stringField(user, s.identifierGoName)
		if err := s.sendOTP(user, identifier); err != nil {
			s.emitAudit(c, "oauth.connect", false)
			c.Redirect(http.StatusFound, s.oauthClientURL(c, "oauth=mfa_failed"))
			return
		}
		s.emitAudit(c, "oauth.mfa", true)
		c.Redirect(http.StatusFound, s.oauthClientURL(c, "oauth=mfa_required"))
		return
	}
	tokens, err := s.issueTokens(user)
	if err != nil {
		c.Redirect(http.StatusFound, s.oauthClientURL(c, "oauth=session_failed"))
		return
	}
	s.emitAudit(c, "oauth.connect", true)
	s.setSessionCookies(c, tokens)
	c.Redirect(http.StatusFound, s.oauthClientURL(c, "oauth=success"))
}

func (s *Service) handleOAuthConnections(c *gin.Context) {
	auth := CurrentUser(c)
	if auth == nil {
		abortError(c, goerror.Keyed(http.StatusUnauthorized, goerror.AuthUnauthorized, nil))
		return
	}
	respond(c, http.StatusOK, "Connections fetched", s.OAuthConnections(fmt.Sprint(auth.ID)))
}

func (s *Service) handleUnlinkOAuth(c *gin.Context) {
	auth := CurrentUser(c)
	if auth == nil {
		abortError(c, goerror.Keyed(http.StatusUnauthorized, goerror.AuthUnauthorized, nil))
		return
	}
	if err := s.UnlinkOAuth(fmt.Sprint(auth.ID), c.Param("provider")); err != nil {
		abortError(c, err)
		return
	}
	respond(c, http.StatusOK, "Connection removed", s.OAuthConnections(fmt.Sprint(auth.ID)))
}
