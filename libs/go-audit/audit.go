// Package go-audit provides request/response/client capture for Gin APIs. It is
// storage-agnostic: a middleware captures the HTTP context, go-crud (or any
// service) observes a domain mutation, and a Sink persists the combined Record.
package goaudit

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
)

const (
	// ContextKey is where the middleware stores its per-request capture.
	ContextKey = "goaudit.capture"
	// RequestIDHeader is the correlation header (generated when absent).
	RequestIDHeader = "X-Request-Id"
)

// RequestInfo is the captured request. Headers and body are redacted.
type RequestInfo struct {
	Method  string            `json:"method"`
	Path    string            `json:"path"`
	Query   map[string]string `json:"query,omitempty"`
	Headers map[string]string `json:"headers,omitempty"`
	Body    any               `json:"body,omitempty"`
}

// ResponseInfo is the captured response. Body is redacted and capped.
type ResponseInfo struct {
	Status int `json:"status"`
	Body   any `json:"body,omitempty"`
}

// Details carries all captured evidence for one audited mutation.
type Details struct {
	Request  RequestInfo  `json:"request"`
	Response ResponseInfo `json:"response"`
	Before   any          `json:"before,omitempty"`
	After    any          `json:"after,omitempty"`
}

// Mutation is emitted by a service (e.g. go-crud) to mark an audited operation.
// Before/After are domain snapshots taken by the service, never by this package.
type Mutation struct {
	Action   string
	Entity   string
	EntityID string
	UserID   string
	TenantID string
	Before   any
	After    any
}

// Record is the complete audit entry handed to a Sink.
type Record struct {
	ID        string
	RequestID string
	Action    string
	Entity    string
	EntityID  string
	UserID    string
	TenantID  string
	IP        string
	UserAgent string
	Status    int
	Duration  time.Duration
	Timestamp time.Time
	Details   Details
}

// Sink persists an audit Record. Implementations must be safe for concurrent use.
type Sink interface {
	Write(Record) error
}

// Options configures the middleware. Zero values are defaulted.
type Options struct {
	// MaxBodyBytes caps the amount of request/response body stored (default 32 KB).
	MaxBodyBytes int
	// MaxReadBytes skips request-body capture for requests larger than this (default 1 MB).
	MaxReadBytes int64
	// RequestIDHeader overrides the correlation header name.
	RequestIDHeader string
}

// Observe records a domain mutation on the current request. It is a no-op when
// no go-audit middleware is installed, allowing services to use it safely.
func Observe(c *gin.Context, m Mutation) {
	if cap := captureFrom(c); cap != nil {
		cap.mutations = append(cap.mutations, m)
	}
}

// Observed reports whether a go-audit middleware is active on this request.
func Observed(c *gin.Context) bool { return captureFrom(c) != nil }

// Middleware captures request, response, and client information and, after the
// handler chain completes, writes one Record per observed mutation. Register it
// early (before the error handler) so response writes are captured.
func Middleware(sink Sink, opts ...Options) gin.HandlerFunc {
	cfg := Options{MaxBodyBytes: 32 * 1024, MaxReadBytes: 1 << 20, RequestIDHeader: RequestIDHeader}
	if len(opts) > 0 {
		if opts[0].MaxBodyBytes > 0 {
			cfg.MaxBodyBytes = opts[0].MaxBodyBytes
		}
		if opts[0].MaxReadBytes > 0 {
			cfg.MaxReadBytes = opts[0].MaxReadBytes
		}
		if opts[0].RequestIDHeader != "" {
			cfg.RequestIDHeader = opts[0].RequestIDHeader
		}
	}
	return func(c *gin.Context) {
		if sink == nil {
			c.Next()
			return
		}
		requestID := c.GetHeader(cfg.RequestIDHeader)
		if requestID == "" {
			requestID = newID()
		}
		c.Header(cfg.RequestIDHeader, requestID)

		cap := &capture{
			id:        requestID,
			request:   captureRequest(c, cfg),
			writer:    &responseCapture{ResponseWriter: c.Writer, max: cfg.MaxBodyBytes},
			startedAt: time.Now().UTC(),
		}
		c.Set(ContextKey, cap)
		c.Writer = cap.writer

		c.Next()

		if len(cap.mutations) == 0 {
			return // no domain mutation on this request; stay quiet
		}
		response := ResponseInfo{
			Status: cap.writer.status,
			Body:   parseBody(cap.writer.buf.Bytes(), cfg.MaxBodyBytes),
		}
		for _, mutation := range cap.mutations {
			record := Record{
				ID:        newID(),
				RequestID: requestID,
				Action:    mutation.Action,
				Entity:    mutation.Entity,
				EntityID:  mutation.EntityID,
				UserID:    mutation.UserID,
				TenantID:  mutation.TenantID,
				IP:        c.ClientIP(),
				UserAgent: c.GetHeader("User-Agent"),
				Status:    cap.writer.status,
				Duration:  time.Since(cap.startedAt),
				Timestamp: cap.startedAt,
				Details: Details{
					Request:  cap.request,
					Response: response,
					Before:   mutation.Before,
					After:    mutation.After,
				},
			}
			// Audit failures must never break the request.
			_ = sink.Write(record)
		}
	}
}

// --- internal capture state ---------------------------------------------------

type capture struct {
	id        string
	request   RequestInfo
	writer    *responseCapture
	mutations []Mutation
	startedAt time.Time
}

func captureFrom(c *gin.Context) *capture {
	if c == nil {
		return nil
	}
	value, ok := c.Get(ContextKey)
	if !ok {
		return nil
	}
	cap, _ := value.(*capture)
	return cap
}

// responseCapture tees writes into a capped buffer while forwarding them to the
// real writer. Overriding Write is sufficient: gin's renderers serialize through it.
type responseCapture struct {
	gin.ResponseWriter
	status int
	buf    bytes.Buffer
	max    int
}

func (w *responseCapture) WriteHeader(code int) {
	if w.status == 0 {
		w.status = code
	}
	w.ResponseWriter.WriteHeader(code)
}

func (w *responseCapture) Write(b []byte) (int, error) {
	if w.status == 0 {
		w.status = http.StatusOK
	}
	if w.buf.Len() < w.max {
		remaining := w.max - w.buf.Len()
		if len(b) > remaining {
			_, _ = w.buf.Write(b[:remaining])
		} else {
			_, _ = w.buf.Write(b)
		}
	}
	return w.ResponseWriter.Write(b)
}

func (w *responseCapture) WriteString(s string) (int, error) {
	return w.Write([]byte(s))
}

// --- capture helpers ----------------------------------------------------------

var safeHeaders = []string{
	"content-type", "accept", "accept-language", "user-agent",
	"x-request-id", "x-forwarded-for", "x-forwarded-proto",
}

// redactedKeys lists body/query/header keys whose values must never be stored in
// an audit record. Keys are kept in normalized (lower-case) form; isRedactedKey
// lower-cases its input before lookup so casing variations (e.g. "Password",
// "PASSWORD") all match.
var redactedKeys = map[string]bool{
	"password": true, "passkey": true, "currentpassword": true, "newpassword": true,
	"token": true, "refreshtoken": true, "accesstoken": true, "apikey": true,
	"secret": true, "clientsecret": true, "code": true, "otpcode": true,
	"authorization": true, "cookie": true, "setcookie": true,
}

func init() {
	// Normalize every key to lower case once, so a maintainer who adds a mixed-case
	// key cannot accidentally open a redaction hole.
	normalized := make(map[string]bool, len(redactedKeys))
	for key := range redactedKeys {
		normalized[strings.ToLower(key)] = true
	}
	redactedKeys = normalized
}

// isRedactedKey reports whether a body/query/header key is a secret that must be
// redacted. It is the single normalization point for all redaction decisions.
func isRedactedKey(key string) bool {
	return redactedKeys[strings.ToLower(key)]
}

func captureRequest(c *gin.Context, cfg Options) RequestInfo {
	info := RequestInfo{
		Method:  c.Request.Method,
		Path:    c.Request.URL.Path,
		Query:   map[string]string{},
		Headers: map[string]string{},
	}
	for key, values := range c.Request.URL.Query() {
		if len(values) > 0 {
			info.Query[key] = redactValue(key, values[0])
		}
	}
	for _, name := range safeHeaders {
		if value := c.GetHeader(name); value != "" {
			info.Headers[name] = value
		}
	}
	if c.Request.Body != nil &&
		!strings.Contains(strings.ToLower(c.GetHeader("Content-Type")), "multipart/") {
		// For chunked requests ContentLength is -1, which would otherwise satisfy a
		// `ContentLength <= MaxReadBytes` guard and let io.ReadAll buffer an unbounded
		// body into memory (a request-size DoS). Cap the read with io.LimitReader so a
		// single request cannot exhaust memory; the unconsumed remainder is restored
		// onto the request so handlers still see the full body.
		raw, err := io.ReadAll(io.LimitReader(c.Request.Body, int64(cfg.MaxReadBytes)+1))
		if err == nil {
			if int64(len(raw)) <= int64(cfg.MaxReadBytes) {
				c.Request.Body = io.NopCloser(bytes.NewReader(raw))
			} else {
				c.Request.Body = io.NopCloser(io.MultiReader(bytes.NewReader(raw), c.Request.Body))
			}
			info.Body = parseBody(raw, cfg.MaxBodyBytes)
		}
	}
	return info
}

// parseBody redacts JSON bodies and refuses to store non-JSON content verbatim.
func parseBody(raw []byte, max int) any {
	if len(raw) == 0 {
		return nil
	}
	truncated := len(raw) > max
	if truncated {
		raw = raw[:max]
	}
	var value any
	if err := json.Unmarshal(raw, &value); err != nil {
		return map[string]any{"_nonJSON": true, "bytes": len(raw)}
	}
	result := redact(value)
	if truncated {
		if object, ok := result.(map[string]any); ok {
			object["_truncated"] = true
		}
	}
	return result
}

func redact(value any) any {
	switch typed := value.(type) {
	case map[string]any:
		out := make(map[string]any, len(typed))
		for key, item := range typed {
			if isRedactedKey(key) {
				out[key] = "***"
			} else {
				out[key] = redact(item)
			}
		}
		return out
	case []any:
		out := make([]any, len(typed))
		for index, item := range typed {
			out[index] = redact(item)
		}
		return out
	default:
		return value
	}
}

func redactValue(key, value string) string {
	if isRedactedKey(key) {
		return "***"
	}
	return value
}

func newID() string {
	buf := make([]byte, 16)
	if _, err := rand.Read(buf); err != nil {
		return time.Now().UTC().Format("20060102150405.000000000")
	}
	return hex.EncodeToString(buf)
}
