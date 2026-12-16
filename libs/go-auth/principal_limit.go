package goauth

import (
	"context"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
)

// Operation names for per-principal limits. They double as the bounded label
// passed to RateLimitObserver with a ":principal" suffix.
const (
	PrincipalLogin         = "login"
	PrincipalOTPLogin      = "otp/login"
	PrincipalPasswordReset = "password-reset/reset"
	PrincipalMFARecover    = "mfa/recover"
)

const (
	defaultMFARecoverLimit = 5
	defaultMFARecoverTTL   = 15 * time.Minute
	// Global account budget is this many times a single (account, IP) budget.
	defaultMFARecoverAccountMultiplier = 5
)

// principalLimit resolves the configured limit for an operation. Recovery is
// always capped, even when RateLimitOptions is absent; other operations are
// opt-in through RateLimitOptions.PrincipalLimits.
func (s *Service) principalLimit(operation string) (RateLimit, bool) {
	if operation == PrincipalMFARecover {
		limit, ttl := defaultMFARecoverLimit, defaultMFARecoverTTL
		if opts := s.opts.RateLimit; opts != nil {
			if opts.MFARecover.Limit > 0 && opts.MFARecover.TTLSeconds > 0 {
				limit = opts.MFARecover.Limit
				ttl = time.Duration(opts.MFARecover.TTLSeconds) * time.Second
			}
			if configured, ok := opts.PrincipalLimits[operation]; ok && configured.Limit > 0 && configured.TTLSeconds > 0 {
				limit = configured.Limit
				ttl = time.Duration(configured.TTLSeconds) * time.Second
			}
		}
		return RateLimit{Limit: limit, TTLSeconds: int(ttl / time.Second)}, true
	}
	opts := s.opts.RateLimit
	if opts == nil {
		return RateLimit{}, false
	}
	configured, ok := opts.PrincipalLimits[operation]
	if !ok || configured.Limit <= 0 || configured.TTLSeconds <= 0 {
		return RateLimit{}, false
	}
	return configured, true
}

// allowPrincipal caps attempts per (account, peer IP) pair and per account,
// independent of the per-IP route limiter. Keys are hashed by the store, so
// identifiers never reach durable storage or logs. The pair key uses the
// connection peer (or an explicitly configured trusted proxy header), not
// arbitrary client headers, so a caller cannot rotate it.
//
// On a shared-store error it degrades to this process's in-memory limiter with
// the same keys and a budget capped at the default per-client limit; a
// transient outage tightens the cap to one process rather than removing it.
// StoreErrorClosed denies instead of falling back.
func (s *Service) allowPrincipal(c *gin.Context, operation, identifier string) bool {
	ctx := context.Background()
	if c != nil && c.Request != nil {
		ctx = c.Request.Context()
	}
	configured, enabled := s.principalLimit(operation)
	if !enabled {
		return true
	}
	account := strings.ToLower(strings.TrimSpace(identifier))
	if account == "" {
		return true
	}
	limit, ttl := configured.Limit, time.Duration(configured.TTLSeconds)*time.Second
	var store RateLimitStore = s.limiter
	if opts := s.opts.RateLimit; opts != nil && opts.Store != nil {
		store = opts.Store
	}
	keys := []struct {
		name  string
		limit int
	}{
		{operation + ":account:" + account, limit * defaultMFARecoverAccountMultiplier},
		{operation + ":account-ip:" + account + ":" + s.securityClientIP(c), limit},
	}
	label := operation + ":principal"
	for _, entry := range keys {
		allowed, err := store.Allow(ctx, entry.name, entry.limit, ttl)
		if err == nil {
			if !allowed {
				s.observeRateLimit(label, RateLimitDenied)
				return false
			}
			continue
		}
		s.logger().ErrorContext(ctx, "goauth: rate limit store error", "route", label, "error", err)
		s.observeRateLimit(label, RateLimitError)
		if s.storeErrorPolicy() == StoreErrorClosed {
			return false
		}
		localLimit := entry.limit
		if localLimit > defaultMFARecoverLimit {
			localLimit = defaultMFARecoverLimit
		}
		local, localErr := s.limiter.Allow(ctx, entry.name, localLimit, ttl)
		if localErr != nil || !local {
			s.observeRateLimit(label, RateLimitDenied)
			return false
		}
	}
	s.observeRateLimit(label, RateLimitAllowed)
	return true
}
