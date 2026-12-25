// Package go-audit provides request/response/client capture for Gin APIs. It is
// storage-agnostic: a middleware captures the HTTP context, go-crud (or any
// service) observes a domain mutation, and a Sink persists the combined Record.
package goaudit

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"regexp"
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

var requestIDRE = regexp.MustCompile(`^[A-Za-z0-9._-]{1,128}$`)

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
// Before/After are domain snapshots taken by the service and redacted by this
// package before persistence.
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
	Write(ctx context.Context, r Record) error
}

// BatchSink is an optional interface that a Sink can implement to persist
// multiple Records in a single round-trip when wrapped by AsyncSink.
type BatchSink interface {
	WriteBatch(ctx context.Context, records []Record) error
}

// Options configures the middleware. Zero values are defaulted.
type Options struct {
	// MaxBodyBytes caps the amount of request/response body stored (default 32 KB).
	MaxBodyBytes int
	// MaxReadBytes skips request-body capture for requests larger than this (default 1 MB).
	MaxReadBytes int64
	// RequestIDHeader overrides the correlation header name.
	RequestIDHeader string
	// ExtraRedactedKeys registers additional field names (normalized by
	// lowercasing and stripping '-' and '_') to redact.
	ExtraRedactedKeys []string
	// Logger logs sink write failures. When nil, slog.Default() is used.
	Logger *slog.Logger
	// OnWriteError is an optional hook called when Sink.Write fails.
	OnWriteError func(error)
	// WriteTimeout bounds each Sink.Write call (default 5s).
	WriteTimeout time.Duration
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
	cfg := Options{
		MaxBodyBytes:    32 * 1024,
		MaxReadBytes:    1 << 20,
		RequestIDHeader: RequestIDHeader,
		WriteTimeout:    5 * time.Second,
	}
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
		if opts[0].WriteTimeout > 0 {
			cfg.WriteTimeout = opts[0].WriteTimeout
		}
		cfg.ExtraRedactedKeys = opts[0].ExtraRedactedKeys
		cfg.Logger = opts[0].Logger
		cfg.OnWriteError = opts[0].OnWriteError
	}
	logger := cfg.Logger
	if logger == nil {
		logger = slog.Default()
	}
	redactor := newRedactor(cfg.ExtraRedactedKeys)

	return func(c *gin.Context) {
		if sink == nil {
			c.Next()
			return
		}
		requestID := strings.TrimSpace(c.GetHeader(cfg.RequestIDHeader))
		if !requestIDRE.MatchString(requestID) {
			requestID = newID()
		}
		c.Header(cfg.RequestIDHeader, requestID)

		var rawReq []byte
		var reqExceeded bool
		var writer *responseCapture
		if c.Request != nil {
			switch c.Request.Method {
			case http.MethodGet, http.MethodHead, http.MethodOptions:
				// Safe methods skip request/response body buffering.
			default:
				rawReq, reqExceeded = bufferRequestBody(c, cfg.MaxReadBytes)
				writer = &responseCapture{ResponseWriter: c.Writer, max: cfg.MaxBodyBytes}
				c.Writer = writer
			}
		}
		cap := &capture{
			id:          requestID,
			rawReq:      rawReq,
			reqExceeded: reqExceeded,
			writer:      writer,
			startedAt:   time.Now().UTC(),
		}
		c.Set(ContextKey, cap)

		c.Next()

		if len(cap.mutations) == 0 {
			return // no domain mutation on this request; stay quiet and skip JSON parsing
		}

		reqInfo := buildRequestInfo(c, cap.rawReq, cap.reqExceeded, cfg.MaxBodyBytes, redactor)
		status := c.Writer.Status()
		var respBody any
		if cap.writer != nil {
			if status == 0 {
				status = cap.writer.status
			}
			respBody = parseBody(cap.writer.buf.Bytes(), cap.writer.totalBytes, cfg.MaxBodyBytes, redactor)
		}
		response := ResponseInfo{
			Status: status,
			Body:   respBody,
		}

		writeCtx, cancel := context.WithTimeout(context.WithoutCancel(c.Request.Context()), cfg.WriteTimeout)
		defer cancel()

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
				Status:    status,
				Duration:  time.Since(cap.startedAt),
				Timestamp: cap.startedAt,
				Details: Details{
					Request:  reqInfo,
					Response: response,
					Before:   redactSnapshot(mutation.Before, redactor),
					After:    redactSnapshot(mutation.After, redactor),
				},
			}
			// Audit failures must never break the request, but must be observable.
			if err := sink.Write(writeCtx, record); err != nil {
				logger.ErrorContext(writeCtx, "goaudit: sink write failed", "error", err, "action", record.Action, "entity", record.Entity)
				if cfg.OnWriteError != nil {
					cfg.OnWriteError(err)
				}
			}
		}
	}
}

// --- internal capture state ---------------------------------------------------

type capture struct {
	id          string
	rawReq      []byte
	reqExceeded bool
	writer      *responseCapture
	mutations   []Mutation
	startedAt   time.Time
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
	status     int
	buf        bytes.Buffer
	totalBytes int
	max        int
}

func (w *responseCapture) WriteHeader(code int) {
	w.status = code
	w.ResponseWriter.WriteHeader(code)
}

func (w *responseCapture) Write(b []byte) (int, error) {
	if w.status == 0 {
		w.status = http.StatusOK
	}
	w.totalBytes += len(b)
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

// --- capture & redaction helpers ----------------------------------------------

var safeHeaders = []string{
	"content-type", "accept", "accept-language", "user-agent",
	"x-request-id", "x-forwarded-for", "x-forwarded-proto",
}

var keyNormalizer = strings.NewReplacer("-", "", "_", "")

func normalizeKey(key string) string {
	return keyNormalizer.Replace(strings.ToLower(strings.TrimSpace(key)))
}

// defaultRedactedKeys lists normalized body/query/header/snapshot keys whose
// values must never be stored in an audit record.
var defaultRedactedKeys = map[string]bool{
	"password": true, "passkey": true, "currentpassword": true, "newpassword": true,
	"passwordhash": true, "token": true, "refreshtoken": true, "accesstoken": true,
	"apikey": true, "xapikey": true, "secret": true, "clientsecret": true,
	"privatekey": true, "jwt": true, "sessionid": true, "csrftoken": true,
	"key": true, "rawkey": true, "apikeyraw": true,
	"code": true, "otpcode": true, "otpcodehash": true,
	"totpsecret": true, "backupcode": true, "backupcodes": true,
	"recoverycode": true, "recoverycodes": true, "verificationcode": true,
	"resettoken": true, "idtoken": true, "passcode": true,
	"webhooksecret": true, "initdata": true, "otp": true, "passphrase": true,
	"bottoken": true, "signingkey": true, "encryptionkey": true,
	"authorization": true, "cookie": true, "setcookie": true,
}

type redactor struct {
	keys map[string]bool
}

func newRedactor(extra []string) redactor {
	keys := make(map[string]bool, len(defaultRedactedKeys)+len(extra))
	for k := range defaultRedactedKeys {
		keys[normalizeKey(k)] = true
	}
	for _, k := range extra {
		if norm := normalizeKey(k); norm != "" {
			keys[norm] = true
		}
	}
	return redactor{keys: keys}
}

func (r redactor) isRedacted(key string) bool {
	return r.keys[normalizeKey(key)]
}

func (r redactor) redactValue(key, value string) string {
	if r.isRedacted(key) {
		return "***"
	}
	return value
}

func (r redactor) redact(value any) any {
	switch typed := value.(type) {
	case map[string]any:
		out := make(map[string]any, len(typed))
		for key, item := range typed {
			if r.isRedacted(key) {
				out[key] = "***"
			} else {
				out[key] = r.redact(item)
			}
		}
		return out
	case []any:
		out := make([]any, len(typed))
		for index, item := range typed {
			out[index] = r.redact(item)
		}
		return out
	default:
		return value
	}
}

// redactSnapshot normalizes arbitrary domain values (including structs) into
// generic JSON structures and redacts any secret keys before storage.
func redactSnapshot(snapshot any, r redactor) any {
	if snapshot == nil {
		return nil
	}
	switch snapshot.(type) {
	case map[string]any, []any:
		return r.redact(snapshot)
	default:
		raw, err := json.Marshal(snapshot)
		if err != nil {
			return map[string]any{"_unserializable": true}
		}
		var generic any
		if err := json.Unmarshal(raw, &generic); err != nil {
			return map[string]any{"_unserializable": true}
		}
		return r.redact(generic)
	}
}

type readCloser struct {
	io.Reader
	io.Closer
}

func bufferRequestBody(c *gin.Context, maxReadBytes int64) ([]byte, bool) {
	if c.Request == nil || c.Request.Body == nil {
		return nil, false
	}
	if strings.Contains(strings.ToLower(c.GetHeader("Content-Type")), "multipart/") {
		return nil, false
	}
	orig := c.Request.Body
	raw, err := io.ReadAll(io.LimitReader(orig, maxReadBytes+1))
	if err != nil {
		// Restore whatever was read before the error so downstream sees consistent bytes.
		c.Request.Body = readCloser{Reader: io.MultiReader(bytes.NewReader(raw), orig), Closer: orig}
		return nil, false
	}
	if int64(len(raw)) <= maxReadBytes {
		c.Request.Body = readCloser{Reader: bytes.NewReader(raw), Closer: orig}
		return raw, false
	}
	c.Request.Body = readCloser{Reader: io.MultiReader(bytes.NewReader(raw), orig), Closer: orig}
	return raw, true
}

func buildRequestInfo(c *gin.Context, raw []byte, exceeded bool, maxBodyBytes int, r redactor) RequestInfo {
	info := RequestInfo{
		Method:  c.Request.Method,
		Path:    c.Request.URL.Path,
		Query:   map[string]string{},
		Headers: map[string]string{},
	}
	for key, values := range c.Request.URL.Query() {
		if len(values) > 0 {
			redacted := make([]string, len(values))
			for i, v := range values {
				redacted[i] = r.redactValue(key, v)
			}
			info.Query[key] = strings.Join(redacted, ",")
		}
	}
	for _, name := range safeHeaders {
		if value := c.GetHeader(name); value != "" {
			info.Headers[name] = value
		}
	}
	if exceeded {
		info.Body = map[string]any{"_skipped": true, "bytes": len(raw)}
	} else {
		info.Body = parseBody(raw, len(raw), maxBodyBytes, r)
	}
	return info
}

// parseBody redacts JSON bodies and refuses to store non-JSON content verbatim.
func parseBody(raw []byte, originalLen int, max int, r redactor) any {
	if len(raw) == 0 && originalLen == 0 {
		return nil
	}
	if originalLen > max || len(raw) > max {
		return map[string]any{"_truncated": true, "bytes": originalLen}
	}
	var value any
	if err := json.Unmarshal(raw, &value); err != nil {
		return map[string]any{"_nonJSON": true, "bytes": originalLen}
	}
	return r.redact(value)
}

func newID() string {
	buf := make([]byte, 16)
	if _, err := rand.Read(buf); err != nil {
		return time.Now().UTC().Format("20060102150405.000000000")
	}
	return hex.EncodeToString(buf)
}
