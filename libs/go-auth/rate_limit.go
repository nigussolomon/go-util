package goauth

import (
	"net/http"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
	goerror "github.com/nigussolomon/go-error"
)

type rateWindow struct {
	count int
	reset time.Time
}

type rateLimiter struct {
	mu      sync.Mutex
	windows map[string]rateWindow
}

func newRateLimiter() *rateLimiter {
	return &rateLimiter{windows: map[string]rateWindow{}}
}

func (l *rateLimiter) allow(key string, limit int, ttl time.Duration) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := time.Now()
	window, ok := l.windows[key]
	if !ok || now.After(window.reset) {
		window = rateWindow{count: 0, reset: now.Add(ttl)}
	}
	window.count++
	l.windows[key] = window
	return window.count <= limit
}

// rateLimitMiddleware returns a per-route IP limiter. Exceeding a limit uses
// the same generic 401 as failed logins (anti-enumeration).
func (s *Service) rateLimitMiddleware(route string, rate RateLimit) gin.HandlerFunc {
	return func(c *gin.Context) {
		opts := s.opts.RateLimit
		if opts == nil || !opts.Enabled {
			c.Next()
			return
		}
		key := clientIP(c)
		if opts.KeyGenerator != nil {
			key = opts.KeyGenerator(c)
		}
		limiterKey := route + ":" + key
		if !s.limiter.allow(limiterKey, rate.Limit, time.Duration(rate.TTLSeconds)*time.Second) {
			c.Error(goerror.Keyed(http.StatusUnauthorized, goerror.AuthInvalidCredentials, nil))
			c.Abort()
			return
		}
		c.Next()
	}
}

// clientIP returns the request's real client address. It deliberately does NOT
// trust X-Forwarded-For: honoring that header (even the first hop) lets a client
// spoof its IP to evade rate limits or to lock out a victim. c.ClientIP() already
// respects gin's trusted-proxy configuration (see SetTrustedProxies); behind a
// known proxy, configure the proxy as trusted rather than trusting arbitrary
// client-supplied headers here.
func clientIP(c *gin.Context) string {
	return c.ClientIP()
}
