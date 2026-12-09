package goauth

import (
	"context"
	"fmt"
	"time"

	"github.com/gin-gonic/gin"
	goaudit "github.com/nigussolomon/go-util/libs/go-audit"
)

// auditUserIDKey carries the acting user's id into emitAudit for actions where the
// gin context does not yet hold an authenticated user (register, login, OTP login,
// password reset) but the service has resolved the user id on success.
const auditUserIDKey = "goauth.auditUserID"

// setAuditUser stashes the resolved user id so emitAudit can attach it after the
// service returns. Used by register/login/OTP/reset where CurrentUser is absent.
func (s *Service) setAuditUser(c *gin.Context, user any) {
	if c == nil || user == nil {
		return
	}
	if id := s.schema.primaryKey(user); id != nil {
		c.Set(auditUserIDKey, fmt.Sprint(id))
	}
}

// emitAudit records an auth-side action into the same audit trail that go-crud
// uses. When the go-audit capture middleware is registered on the router (as in the
// demo), emitAudit pairs the mutation with the full request/response/client evidence
// already captured by the middleware. If the middleware is absent but an explicit
// AuditSink was supplied, the record is written directly (without the HTTP
// evidence). Otherwise it is a safe no-op.
func (s *Service) emitAudit(c *gin.Context, action string, ok bool) {
	if s.opts.AuditSink == nil && !goaudit.Observed(c) {
		return
	}
	userID := userIDForAudit(c)
	record := goaudit.Record{
		Action:    action,
		Entity:    "auth",
		EntityID:  userID,
		UserID:    userID,
		Status:    c.Writer.Status(),
		Timestamp: time.Now().UTC(),
		Details:   goaudit.Details{After: map[string]any{"success": ok}},
	}
	if goaudit.Observed(c) {
		goaudit.Observe(c, goaudit.Mutation{
			Action:   action,
			Entity:   "auth",
			EntityID: userID,
			UserID:   userID,
			After:    map[string]any{"success": ok},
		})
		return
	}
	ctx := context.Background()
	if c != nil && c.Request != nil {
		ctx = c.Request.Context()
	}
	if err := s.opts.AuditSink.Write(ctx, record); err != nil {
		s.logger().ErrorContext(ctx, "goauth: audit sink write failed", "action", action, "error", err)
	}
}

func userIDForAudit(c *gin.Context) string {
	if u := CurrentUser(c); u != nil {
		return fmt.Sprint(u.ID)
	}
	if v, ok := c.Get(auditUserIDKey); ok {
		return fmt.Sprint(v)
	}
	return ""
}
