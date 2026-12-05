package goaudit

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/gin-gonic/gin"
)

type memorySink struct {
	mu      sync.Mutex
	records []Record
}

func (s *memorySink) Write(r Record) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.records = append(s.records, r)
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
		Observe(c, Mutation{
			Action: "update", Entity: "Thing", EntityID: c.Param("id"),
			UserID: "42", Before: map[string]any{"title": "old"}, After: map[string]any{"title": "new"},
		})
		c.JSON(http.StatusOK, gin.H{"status": "success", "accessToken": "secret-jwt"})
	})

	req := httptest.NewRequest(http.MethodPost, "/things/7?token=abc&page=2",
		strings.NewReader(`{"title":"new","password":"hunter2"}`))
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
	if body, ok := record.Details.Request.Body.(map[string]any); !ok || body["password"] != "***" {
		t.Fatalf("request body redaction = %#v", record.Details.Request.Body)
	}
	if response, ok := record.Details.Response.Body.(map[string]any); !ok ||
		response["accessToken"] != "***" || record.Details.Response.Status != http.StatusOK {
		t.Fatalf("response capture = %#v", record.Details.Response)
	}
	before, _ := record.Details.Before.(map[string]any)
	after, _ := record.Details.After.(map[string]any)
	if before["title"] != "old" || after["title"] != "new" {
		t.Fatalf("before/after = %#v / %#v", before, after)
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

func TestNonJSONBodyIsNotStoredVerbatim(t *testing.T) {
	gin.SetMode(gin.TestMode)
	sink := &memorySink{}
	router := gin.New()
	router.Use(Middleware(sink))
	router.POST("/raw", func(c *gin.Context) {
		Observe(c, Mutation{Action: "create", Entity: "Raw", EntityID: "1"})
		c.Status(http.StatusNoContent)
	})

	req := httptest.NewRequest(http.MethodPost, "/raw", strings.NewReader("password=hunter2"))
	req.Header.Set("Content-Type", "text/plain")
	router.ServeHTTP(httptest.NewRecorder(), req)

	records := sink.all()
	if len(records) != 1 {
		t.Fatalf("records = %d, want 1", len(records))
	}
	if marker, ok := records[0].Details.Request.Body.(map[string]any); !ok || marker["_nonJSON"] != true {
		t.Fatalf("raw body stored verbatim: %#v", records[0].Details.Request.Body)
	}
}
