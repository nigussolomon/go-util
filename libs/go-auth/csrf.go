package goauth

import (
	"net/http"
	"net/url"
	"strings"

	"github.com/gin-gonic/gin"
	goerror "github.com/nigussolomon/go-util/libs/go-error"
)

// CSRFMiddleware protects cookie-authenticated state-changing requests
// (POST, PUT, PATCH, DELETE) from cross-site request forgery.
//
// Requests authenticated via Authorization: Bearer or API key header are exempt.
// For cookie-authenticated mutations:
//   - If a request body is present, text/plain and application/x-www-form-urlencoded
//     content types are rejected.
//   - If Origin (or Referer fallback) is present, its origin must match the
//     request Host or an entry in allowedOrigins.
func (s *Service) CSRFMiddleware(allowedOrigins []string) gin.HandlerFunc {
	allowed := make(map[string]bool, len(allowedOrigins))
	for _, o := range allowedOrigins {
		if trimmed := strings.TrimRight(strings.ToLower(strings.TrimSpace(o)), "/"); trimmed != "" {
			allowed[trimmed] = true
		}
	}
	return func(c *gin.Context) {
		switch c.Request.Method {
		case http.MethodGet, http.MethodHead, http.MethodOptions:
			c.Next()
			return
		}
		// Non-cookie clients (Bearer token or API key) are not vulnerable to browser CSRF.
		if extractBearer(c) != "" {
			c.Next()
			return
		}
		if s.opts.APIKey != nil && s.opts.APIKey.Enabled && c.GetHeader(s.opts.APIKey.HeaderName) != "" {
			c.Next()
			return
		}
		if s.cookieToken(c, false) == "" && s.cookieToken(c, true) == "" {
			c.Next()
			return
		}

		// Reject simple form/text content types on cookie-authenticated mutations.
		if c.Request.ContentLength > 0 {
			ct := strings.ToLower(strings.TrimSpace(strings.Split(c.GetHeader("Content-Type"), ";")[0]))
			if ct == "text/plain" || ct == "application/x-www-form-urlencoded" {
				c.Error(goerror.Keyed(http.StatusForbidden, goerror.AuthPermissionDenied, nil))
				c.Abort()
				return
			}
		}

		// Validate Origin (or Referer fallback) when supplied by the browser.
		rawOrigin := strings.TrimSpace(c.GetHeader("Origin"))
		if rawOrigin == "" {
			rawOrigin = strings.TrimSpace(c.GetHeader("Referer"))
		}
		if rawOrigin != "" {
			parsed, err := url.Parse(rawOrigin)
			if err != nil || parsed.Host == "" {
				c.Error(goerror.Keyed(http.StatusForbidden, goerror.AuthPermissionDenied, nil))
				c.Abort()
				return
			}
			originKey := strings.ToLower(parsed.Scheme + "://" + parsed.Host)
			sameHost := strings.EqualFold(parsed.Host, c.Request.Host)
			if !sameHost && !allowed[originKey] {
				c.Error(goerror.Keyed(http.StatusForbidden, goerror.AuthPermissionDenied, nil))
				c.Abort()
				return
			}
		}
		c.Next()
	}
}
