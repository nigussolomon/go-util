package gobot

import (
	"net/http"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
	goerror "github.com/nigussolomon/go-util/libs/go-error"
)

// Permission strings used by the management API. go-auth's Service implements
// Authorizer directly through its Require method.
const (
	PermRead   = "bots:read"
	PermWrite  = "bots:write"
	PermDelete = "bots:delete"
	PermOps    = "bots:ops"
	PermAudit  = "bots:audit"
	PermSend   = "bots:send"
)

func effectivePermissions(p BotPermissions) BotPermissions {
	if p.Read == "" {
		p.Read = PermRead
	}
	if p.Write == "" {
		p.Write = PermWrite
	}
	if p.Delete == "" {
		p.Delete = PermDelete
	}
	if p.Ops == "" {
		p.Ops = PermOps
	}
	if p.Audit == "" {
		p.Audit = PermAudit
	}
	if p.Send == "" {
		p.Send = PermSend
	}
	return p
}

// guard fails closed when no authorizer or no permission is configured. It
// renders keyed errors itself so the library does not depend on host middleware.
func (s *Service) guard(permission string) gin.HandlerFunc {
	return func(c *gin.Context) {
		if permission == "" || s.opts.Controller == nil || s.opts.Controller.Authorizer == nil {
			writeSecureError(c, goerror.Keyed(http.StatusForbidden, goerror.AuthPermissionDenied, nil))
			c.Abort()
			return
		}
		s.opts.Controller.Authorizer.Require(permission)(c)
		if c.IsAborted() {
			if !c.Writer.Written() {
				if len(c.Errors) > 0 && c.Errors.Last().Err != nil {
					writeSecureError(c, c.Errors.Last().Err)
				} else {
					writeSecureError(c, goerror.Keyed(http.StatusForbidden, goerror.AuthPermissionDenied, nil))
				}
			}
			return
		}
		c.Next()
	}
}

// sendLimiter is a bounded, best-effort per-instance guard for the interactive
// test-send endpoint. Host deployments should also apply an edge rate limit.
type sendLimiter struct {
	mu      sync.Mutex
	buckets map[string]*sendBucket
	rate    float64
	max     int
}

type sendBucket struct {
	tokens float64
	last   time.Time
}

func newSendLimiter(perMin int) *sendLimiter {
	if perMin <= 0 {
		perMin = 20
	}
	return &sendLimiter{
		buckets: make(map[string]*sendBucket),
		rate:    float64(perMin) / 60,
		max:     perMin,
	}
}

func (l *sendLimiter) allow(key string) bool {
	now := time.Now()
	l.mu.Lock()
	defer l.mu.Unlock()
	bucket, ok := l.buckets[key]
	if !ok {
		bucket = &sendBucket{tokens: float64(l.max), last: now}
		l.buckets[key] = bucket
	}
	bucket.tokens += now.Sub(bucket.last).Seconds() * l.rate
	if bucket.tokens > float64(l.max) {
		bucket.tokens = float64(l.max)
	}
	bucket.last = now
	if bucket.tokens < 1 {
		return false
	}
	bucket.tokens--
	if len(l.buckets) > 1024 {
		for id, candidate := range l.buckets {
			if now.Sub(candidate.last) > 5*time.Minute {
				delete(l.buckets, id)
			}
		}
	}
	return true
}
