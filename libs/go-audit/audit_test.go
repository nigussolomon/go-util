package goaudit

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/gin-gonic/gin"
	"go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/metric/metricdata"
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

func TestLoggingMiddlewareUsesBoundedRouteForUnmatchedTelemetry(t *testing.T) {
	gin.SetMode(gin.TestMode)
	reader := metric.NewManualReader()
	provider := metric.NewMeterProvider(metric.WithReader(reader))
	meter := provider.Meter("test")
	requests, err := meter.Int64Counter("http.server.requests")
	if err != nil {
		t.Fatal(err)
	}
	duration, err := meter.Float64Histogram("http.server.request.duration")
	if err != nil {
		t.Fatal(err)
	}
	tel := &Telemetry{provider: provider, requests: requests, duration: duration}
	defer func() { _ = tel.Shutdown(context.Background()) }()

	var output bytes.Buffer
	logger := NewLogger(LoggerOptions{Format: "json", Output: &output})
	router := gin.New()
	router.Use(LoggingMiddleware(logger, LoggingOptions{Telemetry: tel}))

	req := httptest.NewRequest(http.MethodGet, "/missing/random-id-12345", nil)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)

	if rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want 404", rec.Code)
	}

	var event map[string]any
	if err := json.Unmarshal(output.Bytes(), &event); err != nil {
		t.Fatalf("invalid structured log: %v", err)
	}
	if event["route"] != unmatchedRoute {
		t.Fatalf("log route = %v, want %q", event["route"], unmatchedRoute)
	}
	if event["path"] != "/missing/random-id-12345" {
		t.Fatalf("log path = %v, want raw path for debugging", event["path"])
	}

	var rm metricdata.ResourceMetrics
	if err := reader.Collect(context.Background(), &rm); err != nil {
		t.Fatalf("collect metrics: %v", err)
	}
	foundRoute := ""
	for _, sm := range rm.ScopeMetrics {
		for _, m := range sm.Metrics {
			if m.Name != "http.server.requests" {
				continue
			}
			sum, ok := m.Data.(metricdata.Sum[int64])
			if !ok || len(sum.DataPoints) == 0 {
				continue
			}
			if val, exists := sum.DataPoints[0].Attributes.Value("http.route"); exists {
				foundRoute = val.AsString()
			}
		}
	}
	if foundRoute != unmatchedRoute {
		t.Fatalf("http.route metric label = %q, want %q", foundRoute, unmatchedRoute)
	}
}

func TestDefaultRedactionIncludesAuthRecoveryKeys(t *testing.T) {
	r := newRedactor(nil)
	samples := []string{
		"totpSecret", "totp_secret",
		"backupCode", "backup_codes", "backup-code",
		"recoveryCode", "recovery_codes",
		"verificationCode", "verification_code",
		"resetToken", "reset_token",
		"idToken", "id_token",
		"passcode",
	}
	for _, key := range samples {
		if !r.isRedacted(key) {
			t.Errorf("expected key %q to be redacted", key)
		}
	}
}

func TestMiddlewareSkipsBodyBufferingForSafeMethods(t *testing.T) {
	gin.SetMode(gin.TestMode)
	for _, method := range []string{http.MethodGet, http.MethodHead, http.MethodOptions} {
		t.Run(method, func(t *testing.T) {
			sink := &memorySink{}
			router := gin.New()
			router.Use(Middleware(sink))
			var wrapped bool
			router.Handle(method, "/safe", func(c *gin.Context) {
				_, wrapped = c.Writer.(*responseCapture)
				Observe(c, Mutation{Action: "read", Entity: "Safe", EntityID: "1"})
				c.JSON(http.StatusOK, gin.H{"secret": "should-not-be-buffered"})
			})

			bodyText := `{"ignored":true}`
			req := httptest.NewRequest(method, "/safe", strings.NewReader(bodyText))
			req.Header.Set("Content-Type", "application/json")
			rec := httptest.NewRecorder()
			router.ServeHTTP(rec, req)

			if wrapped {
				t.Fatalf("%s wrapped ResponseWriter with responseCapture", method)
			}
			// Request body must remain unread by middleware.
			remaining, _ := io.ReadAll(req.Body)
			if string(remaining) != bodyText {
				t.Fatalf("%s request body was consumed by middleware: remaining=%q", method, string(remaining))
			}
			records := sink.all()
			if len(records) != 1 {
				t.Fatalf("%s records = %d, want 1", method, len(records))
			}
			if records[0].Details.Request.Body != nil {
				t.Fatalf("%s request body captured: %#v", method, records[0].Details.Request.Body)
			}
			if records[0].Details.Response.Body != nil {
				t.Fatalf("%s response body captured: %#v", method, records[0].Details.Response.Body)
			}
		})
	}
}
