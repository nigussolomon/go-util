package goauth

import (
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
)

// CookieOptions configures httpOnly session cookies. When set, successful
// token issuance writes access/refresh cookies and logout clears them. The JWT
// middleware and Refresh accept the cookies as a fallback to headers/bodies.
type CookieOptions struct {
	AccessName  string        // default: gopipe_access
	RefreshName string        // default: gopipe_refresh
	Path        string        // default: /
	Domain      string        // optional
	Secure      bool          // set true behind HTTPS
	SameSite    http.SameSite // default: Lax
	MaxAge      int           // refresh cookie lifetime in seconds (default 7 days)
}

func (s *Service) cookieConfig() (CookieOptions, bool) {
	if s.opts.Cookies == nil {
		return CookieOptions{}, false
	}
	cfg := *s.opts.Cookies
	if cfg.AccessName == "" {
		cfg.AccessName = "gopipe_access"
	}
	if cfg.RefreshName == "" {
		cfg.RefreshName = "gopipe_refresh"
	}
	if cfg.Path == "" {
		cfg.Path = "/"
	}
	if cfg.SameSite == 0 {
		cfg.SameSite = http.SameSiteLaxMode
	}
	if cfg.MaxAge <= 0 {
		cfg.MaxAge = int((7 * 24 * time.Hour) / time.Second)
	}
	return cfg, true
}

// setSessionCookies writes the token pair as httpOnly cookies when configured.
func (s *Service) setSessionCookies(c *gin.Context, tokens Tokens) {
	cfg, ok := s.cookieConfig()
	if !ok || c == nil {
		return
	}
	accessAge := int(tokens.ExpiresIn)
	if accessAge <= 0 {
		accessAge = 3600
	}
	c.SetSameSite(cfg.SameSite)
	c.SetCookie(cfg.AccessName, tokens.AccessToken, accessAge, cfg.Path, cfg.Domain, cfg.Secure, true)
	c.SetCookie(cfg.RefreshName, tokens.RefreshToken, cfg.MaxAge, cfg.Path, cfg.Domain, cfg.Secure, true)
}

// clearSessionCookies removes session cookies on logout.
func (s *Service) clearSessionCookies(c *gin.Context) {
	cfg, ok := s.cookieConfig()
	if !ok || c == nil {
		return
	}
	c.SetSameSite(cfg.SameSite)
	c.SetCookie(cfg.AccessName, "", -1, cfg.Path, cfg.Domain, cfg.Secure, true)
	c.SetCookie(cfg.RefreshName, "", -1, cfg.Path, cfg.Domain, cfg.Secure, true)
}

func (s *Service) cookieToken(c *gin.Context, refresh bool) string {
	cfg, ok := s.cookieConfig()
	if !ok || c == nil || c.Request == nil {
		return ""
	}
	name := cfg.AccessName
	if refresh {
		name = cfg.RefreshName
	}
	value, err := c.Cookie(name)
	if err != nil {
		return ""
	}
	return value
}
