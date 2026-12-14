package goaudit

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/gin-gonic/gin"
)

func TestLoggingMiddlewareEmitsStructuredCompletion(t *testing.T) {
	gin.SetMode(gin.TestMode)
	var output bytes.Buffer
	logger := NewLogger(LoggerOptions{Format: "json", Output: &output})
	router := gin.New()
	router.Use(LoggingMiddleware(logger, LoggingOptions{
		UserID: func(c *gin.Context) string { return "user-42" },
	}))
	router.GET("/things/:id", func(c *gin.Context) {
		if RequestID(c) == "" || Logger(c) == nil {
			t.Fatal("request context was not enriched")
		}
		c.String(http.StatusCreated, "ok")
	})

	req := httptest.NewRequest(http.MethodGet, "/things/7", nil)
	req.Header.Set(RequestIDHeader, "request-123")
	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, req)

	if recorder.Header().Get(RequestIDHeader) != "request-123" {
		t.Fatalf("request id = %q", recorder.Header().Get(RequestIDHeader))
	}
	var event map[string]any
	if err := json.Unmarshal(output.Bytes(), &event); err != nil {
		t.Fatalf("invalid structured log: %v (%s)", err, output.String())
	}
	if event["msg"] != eventHTTPCompleted || event["request_id"] != "request-123" ||
		event["route"] != "/things/:id" || event["status"] != float64(http.StatusCreated) ||
		event["user_id"] != "user-42" {
		t.Fatalf("completion event = %#v", event)
	}
}

type memorySink struct {
	mu      sync.Mutex
	records []Record
	batches int
}

func (s *memorySink) Write(_ context.Context, r Record) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.records = append(s.records, r)
	return nil
}

func (s *memorySink) WriteBatch(_ context.Context, records []Record) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.batches++
	s.records = append(s.records, records...)
	return nil
}

func (s *memorySink) all() []Record {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]Record{}, s.records...)
}

func TestMiddlewareCapturesRequestResponseAndClient(t *testing.T) {
	gin.SetMode(gin.TestMode)
	sink := &memorySink{}
	router := gin.New()
	router.Use(Middleware(sink))
	router.POST("/things/:id", func(c *gin.Context) {
		type snap struct {
			Title        string `json:"title"`
			PasswordHash string `json:"password_hash"`
		}
		Observe(c, Mutation{
			Action: "update", Entity: "Thing", EntityID: c.Param("id"),
			UserID: "42",
			Before: snap{Title: "old", PasswordHash: "$2a$10$secret"},
			After:  map[string]any{"title": "new", "access_token": "tok-123", "set-cookie": "sid=xyz"},
		})
		c.JSON(http.StatusOK, gin.H{"status": "success", "accessToken": "secret-jwt"})
	})

	req := httptest.NewRequest(http.MethodPost, "/things/7?token=abc&page=2",
		strings.NewReader(`{"title":"new","password":"hunter2","api_key":"k-secret"}`))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "audit-test")
	req.Header.Set("Authorization", "Bearer secret-jwt")
	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, req)

	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d", recorder.Code)
	}
	if recorder.Header().Get(RequestIDHeader) == "" {
		t.Fatal("request id header missing")
	}
	records := sink.all()
	if len(records) != 1 {
		t.Fatalf("records = %d, want 1", len(records))
	}
	record := records[0]

	if record.Details.Request.Method != http.MethodPost || record.Details.Request.Path != "/things/7" {
		t.Fatalf("request = %#v", record.Details.Request)
	}
	if record.Details.Request.Query["token"] != "***" || record.Details.Request.Query["page"] != "2" {
		t.Fatalf("query redaction = %#v", record.Details.Request.Query)
	}
	if record.Details.Request.Headers["authorization"] != "" {
		t.Fatal("Authorization header was captured")
	}
	if body, ok := record.Details.Request.Body.(map[string]any); !ok || body["password"] != "***" || body["api_key"] != "***" {
		t.Fatalf("request body redaction = %#v", record.Details.Request.Body)
	}
	if response, ok := record.Details.Response.Body.(map[string]any); !ok ||
		response["accessToken"] != "***" || record.Details.Response.Status != http.StatusOK {
		t.Fatalf("response capture = %#v", record.Details.Response)
	}
	before, _ := record.Details.Before.(map[string]any)
	after, _ := record.Details.After.(map[string]any)
	if before["title"] != "old" || before["password_hash"] != "***" {
		t.Fatalf("before redaction failed: %#v", before)
	}
	if after["title"] != "new" || after["access_token"] != "***" || after["set-cookie"] != "***" {
		t.Fatalf("after redaction failed: %#v", after)
	}
	if record.UserID != "42" || record.IP == "" || record.UserAgent != "audit-test" || record.RequestID == "" {
		t.Fatalf("client info = %#v", record)
	}
}

func TestMiddlewareQuietWithoutObservation(t *testing.T) {
	gin.SetMode(gin.TestMode)
	sink := &memorySink{}
	router := gin.New()
	router.Use(Middleware(sink))
	router.GET("/read", func(c *gin.Context) { c.String(http.StatusOK, "ok") })

	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/read", nil))
	if len(sink.all()) != 0 {
		t.Fatalf("non-mutating request produced %d audit records", len(sink.all()))
	}
}

func TestNonJSONAndOversizedBodies(t *testing.T) {
	gin.SetMode(gin.TestMode)
	sink := &memorySink{}
	router := gin.New()
	router.Use(Middleware(sink, Options{MaxBodyBytes: 16, MaxReadBytes: 32}))
	router.POST("/raw", func(c *gin.Context) {
		Observe(c, Mutation{Action: "create", Entity: "Raw", EntityID: "1"})
		c.Status(http.StatusNoContent)
	})

	// Non-JSON body
	req := httptest.NewRequest(http.MethodPost, "/raw", strings.NewReader("password=hi"))
	req.Header.Set("Content-Type", "text/plain")
	router.ServeHTTP(httptest.NewRecorder(), req)

	// Truncated JSON (> MaxBodyBytes, <= MaxReadBytes)
	req2 := httptest.NewRequest(http.MethodPost, "/raw", strings.NewReader(`{"title":"0123456789"}`))
	req2.Header.Set("Content-Type", "application/json")
	router.ServeHTTP(httptest.NewRecorder(), req2)

	// Skipped body (> MaxReadBytes)
	req3 := httptest.NewRequest(http.MethodPost, "/raw", strings.NewReader(`{"title":"`+strings.Repeat("a", 40)+`"}`))
	req3.Header.Set("Content-Type", "application/json")
	router.ServeHTTP(httptest.NewRecorder(), req3)

	records := sink.all()
	if len(records) != 3 {
		t.Fatalf("records = %d, want 3", len(records))
	}
	if marker, ok := records[0].Details.Request.Body.(map[string]any); !ok || marker["_nonJSON"] != true {
		t.Fatalf("raw body not marked _nonJSON: %#v", records[0].Details.Request.Body)
	}
	if marker, ok := records[1].Details.Request.Body.(map[string]any); !ok || marker["_truncated"] != true {
		t.Fatalf("oversized JSON not marked _truncated: %#v", records[1].Details.Request.Body)
	}
	if marker, ok := records[2].Details.Request.Body.(map[string]any); !ok || marker["_skipped"] != true {
		t.Fatalf("body > MaxReadBytes not marked _skipped: %#v", records[2].Details.Request.Body)
	}
}

func TestRequestIDSanitized(t *testing.T) {
	gin.SetMode(gin.TestMode)
	sink := &memorySink{}
	router := gin.New()
	router.Use(Middleware(sink))
	router.POST("/x", func(c *gin.Context) {
		Observe(c, Mutation{Action: "create", Entity: "X", EntityID: "1"})
		c.Status(http.StatusOK)
	})

	req := httptest.NewRequest(http.MethodPost, "/x", nil)
	req.Header.Set(RequestIDHeader, "bad\nid with spaces")
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)

	got := rec.Header().Get(RequestIDHeader)
	if !requestIDRE.MatchString(got) || got == "bad\nid with spaces" {
		t.Fatalf("malicious request id not replaced: %q", got)
	}
}
