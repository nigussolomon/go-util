package goauth

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	goaudit "github.com/nigussolomon/go-util/libs/go-audit"
)

type recordSink struct{ records []goaudit.Record }

func (s *recordSink) Write(_ context.Context, r goaudit.Record) error {
	s.records = append(s.records, r)
	return nil
}

// No sink and no middleware: emitAudit must be a safe no-op (never panic, never write).
func TestEmitAuditNoOpWhenDisabled(t *testing.T) {
	gin.SetMode(gin.TestMode)
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	(&Service{}).emitAudit(c, "login", true)
}

// No middleware present but a Sink configured: emitAudit writes directly.
func TestEmitAuditUsesSinkWhenNoMiddleware(t *testing.T) {
	gin.SetMode(gin.TestMode)
	sink := &recordSink{}
	svc := &Service{opts: Options{AuditSink: sink}}
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	svc.emitAudit(c, "login", true)

	if len(sink.records) != 1 {
		t.Fatalf("records = %d, want 1", len(sink.records))
	}
	rec := sink.records[0]
	if rec.Action != "login" || rec.Entity != "auth" {
		t.Fatalf("record = %#v", rec)
	}
	if after, ok := rec.Details.After.(map[string]any); !ok || after["success"] != true {
		t.Fatalf("after = %#v", rec.Details.After)
	}
}

// Middleware present: emitAudit pairs with the captured evidence via Observe and
// does NOT double-write to the sink (the middleware owns persistence).
func TestEmitAuditUsesMiddlewareWhenPresent(t *testing.T) {
	gin.SetMode(gin.TestMode)
	sink := &recordSink{}
	router := gin.New()
	router.Use(goaudit.Middleware(sink))
	router.POST("/login", func(c *gin.Context) {
		(&Service{}).emitAudit(c, "login", true)
		c.JSON(http.StatusOK, gin.H{"accessToken": "eyJ.REDACTED", "refreshToken": "eyJ.REDACTED"})
	})

	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, httptest.NewRequest(http.MethodPost, "/login", nil))

	if len(sink.records) != 1 {
		t.Fatalf("records = %d, want 1", len(sink.records))
	}
	rec := sink.records[0]
	if rec.Action != "login" || rec.Details.Request.Method != http.MethodPost {
		t.Fatalf("record = %#v", rec)
	}
	// The response tokens must be redacted before storage.
	resp, ok := rec.Details.Response.Body.(map[string]any)
	if !ok || resp["accessToken"] != "***" {
		t.Fatalf("response body not redacted: %#v", rec.Details.Response.Body)
	}
}

// When the gin context already carries the authenticated user, emitAudit attaches it.
func TestEmitAuditReadsCurrentUser(t *testing.T) {
	gin.SetMode(gin.TestMode)
	sink := &recordSink{}
	svc := &Service{opts: Options{AuditSink: sink}}
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	SetCurrentUser(c, &AuthUser{ID: 42})
	svc.emitAudit(c, "logout", true)

	if len(sink.records) != 1 || sink.records[0].UserID != "42" {
		t.Fatalf("records = %#v", sink.records)
	}
}
