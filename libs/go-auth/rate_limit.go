package goauth

import (
	"context"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
	goerror "github.com/nigussolomon/go-util/libs/go-error"
)

// RateLimitStore abstracts rate-limit state so multi-replica deployments can
// supply a shared backend (e.g. Redis).
type RateLimitStore interface {
	Allow(ctx context.Context, key string, limit int, ttl time.Duration) (bool, error)
}

// StoreErrorPolicy controls what happens when a configured rate-limit store is
// unavailable. The zero value is StoreErrorOpen, preserving the historical
// fail-open behavior. StoreErrorClosed denies the request with the generic auth
// error and never silently falls back to process-local state.
type StoreErrorPolicy string

const (
	StoreErrorOpen   StoreErrorPolicy = "open"
	StoreErrorClosed StoreErrorPolicy = "closed"
)

// storeErrorPolicy returns the configured policy, defaulting to fail-open when
// rate limiting or the option is not configured.
func (s *Service) storeErrorPolicy() StoreErrorPolicy {
	if s.opts.RateLimit == nil || s.opts.RateLimit.OnStoreError == "" {
		return StoreErrorOpen
	}
	return s.opts.RateLimit.OnStoreError
}

// RateLimitOutcome is the bounded result of one rate-limit decision.
type RateLimitOutcome string

const (
	RateLimitAllowed RateLimitOutcome = "allowed"
	RateLimitDenied  RateLimitOutcome = "denied"
	RateLimitError   RateLimitOutcome = "error"
)

// RateLimitObserver records decisions without receiving keys or identifiers.
// Implementations must keep label values from a bounded set.
type RateLimitObserver interface {
	ObserveRateLimit(operation string, outcome RateLimitOutcome)
}

func (s *Service) observeRateLimit(operation string, outcome RateLimitOutcome) {
	if s.opts.RateLimit != nil && s.opts.RateLimit.Observer != nil {
		s.opts.RateLimit.Observer.ObserveRateLimit(operation, outcome)
	}
}

type rateWindow struct {
	count int
	reset time.Time
}

const maxInMemoryRateWindows = 100_000

type rateLimiter struct {
	mu         sync.Mutex
	windows    map[string]rateWindow
	lastSweep  time.Time
	sweepEvery time.Duration
	maxEntries int
}

func newRateLimiter() *rateLimiter {
	return &rateLimiter{
		windows:    map[string]rateWindow{},
		lastSweep:  time.Now(),
		sweepEvery: time.Minute,
		maxEntries: maxInMemoryRateWindows,
	}
}

func (l *rateLimiter) Allow(_ context.Context, key string, limit int, ttl time.Duration) (bool, error) {
	return l.allow(key, limit, ttl), nil
}

func (l *rateLimiter) allow(key string, limit int, ttl time.Duration) bool {
	if limit <= 0 || ttl <= 0 {
		return true
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	now := time.Now()
	if now.Sub(l.lastSweep) >= l.sweepEvery || len(l.windows) >= l.maxEntries {
		for k, w := range l.windows {
			if now.After(w.reset) {
				delete(l.windows, k)
			}
		}
		l.lastSweep = now
		// Hard cap: if still at capacity under an IP-flood attack, evict oldest/arbitrary
		// entries so the map cannot grow without bound and OOM the process.
		if len(l.windows) >= l.maxEntries {
			for k := range l.windows {
				delete(l.windows, k)
				if len(l.windows) < l.maxEntries/2 {
					break
				}
			}
		}
	}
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
		if opts == nil || !opts.Enabled || rate.Limit <= 0 || rate.TTLSeconds <= 0 {
			c.Next()
			return
		}
		key := s.securityClientIP(c)
		if opts.KeyGenerator != nil {
			key = opts.KeyGenerator(c)
		}
		limiterKey := route + ":" + key
		ttl := time.Duration(rate.TTLSeconds) * time.Second
		var store RateLimitStore = s.limiter
		if opts.Store != nil {
			store = opts.Store
		}
		allowed, err := store.Allow(c.Request.Context(), limiterKey, rate.Limit, ttl)
		if err != nil {
			s.observeRateLimit(route, RateLimitError)
			// Log route and error category only: limiter keys contain client IPs.
			s.logger().ErrorContext(c.Request.Context(), "goauth: rate limit store error", "route", route, "error", err)
			if s.storeErrorPolicy() == StoreErrorClosed {
				c.Error(goerror.Keyed(http.StatusUnauthorized, goerror.AuthInvalidCredentials, nil))
				c.Abort()
				return
			}
			// Default: fail open on transient store outages rather than locking
			// out all users. Opt into StoreErrorClosed for fail-closed deployments.
			c.Next()
			return
		}
		if !allowed {
			s.observeRateLimit(route, RateLimitDenied)
			c.Error(goerror.Keyed(http.StatusUnauthorized, goerror.AuthInvalidCredentials, nil))
			c.Abort()
			return
		}
		s.observeRateLimit(route, RateLimitAllowed)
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

// remoteIP returns the peer address from the connection, ignoring X-Forwarded-For
// and X-Real-IP. It is used for keys that must not be selectable by the caller:
// Gin trusts forwarded headers by default, so c.ClientIP() is not safe for them.
func remoteIP(c *gin.Context) string {
	if c == nil || c.Request == nil {
		return ""
	}
	host, _, err := net.SplitHostPort(strings.TrimSpace(c.Request.RemoteAddr))
	if err != nil {
		return ""
	}
	return host
}

// securityClientIP returns the IP used for per-client security limits. It uses
// the connection peer unless a trusted proxy header is explicitly configured.
func (s *Service) securityClientIP(c *gin.Context) string {
	if s.opts.TrustedClientIPHeader == "" || c == nil || c.Request == nil {
		return remoteIP(c)
	}
	raw := c.Request.Header.Get(s.opts.TrustedClientIPHeader)
	parts := strings.Split(raw, ",")
	for index := range parts {
		parts[index] = strings.TrimSpace(parts[index])
	}
	// With hops=0 this is the rightmost entry, the address the nearest trusted
	// proxy observed. Each additional trusted proxy that appends shifts the
	// client entry one position further left.
	index := len(parts) - 1 - s.opts.TrustedClientIPHops
	if index < 0 || index >= len(parts) {
		return remoteIP(c)
	}
	value := parts[index]
	if net.ParseIP(value) == nil {
		return remoteIP(c)
	}
	return value
}
