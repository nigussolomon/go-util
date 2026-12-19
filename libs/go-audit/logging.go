package goaudit

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
)

const (
	// LoggerContextKey is the gin context key used by LoggingMiddleware.
	LoggerContextKey = "goaudit.logger"
	// RequestIDContextKey is the gin context key used for request correlation.
	RequestIDContextKey = "goaudit.request_id"

	eventHTTPCompleted = "http.request.completed"
	unmatchedRoute     = "unmatched"
)

// LoggerOptions configures the platform logger. Applications should normally
// construct one logger at startup and pass it to all services.
type LoggerOptions struct {
	Level  slog.Level
	Format string
	Source bool
	Output io.Writer
}

// NewLogger creates a JSON or text slog logger. Unknown formats default to JSON.
func NewLogger(opts LoggerOptions) *slog.Logger {
	output := opts.Output
	if output == nil {
		output = os.Stdout
	}
	handlerOpts := &slog.HandlerOptions{Level: opts.Level, AddSource: opts.Source}
	if strings.EqualFold(opts.Format, "text") {
		return slog.New(slog.NewTextHandler(output, handlerOpts))
	}
	return slog.New(slog.NewJSONHandler(output, handlerOpts))
}

// LoggingOptions configures request logging. UserID is evaluated after the
// handler chain, so authentication middleware can populate the current user.
type LoggingOptions struct {
	Logger          *slog.Logger
	RequestIDHeader string
	UserID          func(*gin.Context) string
	TenantID        func(*gin.Context) string
	Telemetry       *Telemetry
}

// LoggingMiddleware establishes request correlation and emits one structured
// completion event for every request. It never captures request or response
// bodies.
func LoggingMiddleware(logger *slog.Logger, options ...LoggingOptions) gin.HandlerFunc {
	cfg := LoggingOptions{
		Logger:          logger,
		RequestIDHeader: RequestIDHeader,
	}
	if len(options) > 0 {
		if options[0].Logger != nil {
			cfg.Logger = options[0].Logger
		}
		if options[0].RequestIDHeader != "" {
			cfg.RequestIDHeader = options[0].RequestIDHeader
		}
		cfg.UserID = options[0].UserID
		cfg.TenantID = options[0].TenantID
		cfg.Telemetry = options[0].Telemetry
	}
	if cfg.Logger == nil {
		cfg.Logger = slog.Default()
	}

	return func(c *gin.Context) {
		start := time.Now()
		requestID := requestIDFromHeader(c.GetHeader(cfg.RequestIDHeader))
		c.Header(cfg.RequestIDHeader, requestID)
		c.Set(RequestIDContextKey, requestID)
		requestLogger := cfg.Logger.With("request_id", requestID)
		c.Set(LoggerContextKey, requestLogger)

		c.Next()
		route := routeName(c)
		if cfg.Telemetry != nil {
			cfg.Telemetry.Observe(c.Request.Method, route, c.Writer.Status(), time.Since(start))
		}

		attrs := []any{
			"method", c.Request.Method,
			"route", route,
			"status", c.Writer.Status(),
			"status_class", StatusClass(c.Writer.Status()),
			"duration_ms", time.Since(start).Milliseconds(),
			"response_bytes", c.Writer.Size(),
			"client_ip", c.ClientIP(),
			"user_agent", c.GetHeader("User-Agent"),
		}
		if route == unmatchedRoute && c.Request != nil && c.Request.URL != nil {
			attrs = append(attrs, "path", c.Request.URL.Path)
		}
		if cfg.UserID != nil {
			if userID := cfg.UserID(c); userID != "" {
				attrs = append(attrs, "user_id", userID)
			}
		}
		if cfg.TenantID != nil {
			if tenantID := cfg.TenantID(c); tenantID != "" {
				attrs = append(attrs, "tenant_id", tenantID)
			}
		}
		if last := c.Errors.Last(); last != nil {
			attrs = append(attrs, "error", last.Err)
		}
		requestLogger.InfoContext(c.Request.Context(), eventHTTPCompleted, attrs...)
	}
}

// Logger returns the request-scoped logger, or slog.Default outside a request.
func Logger(c *gin.Context) *slog.Logger {
	if c != nil {
		if value, ok := c.Get(LoggerContextKey); ok {
			if logger, ok := value.(*slog.Logger); ok && logger != nil {
				return logger
			}
		}
	}
	return slog.Default()
}

// RequestID returns the request correlation ID, if middleware established one.
func RequestID(c *gin.Context) string {
	if c == nil {
		return ""
	}
	if value, ok := c.Get(RequestIDContextKey); ok {
		if requestID, ok := value.(string); ok {
			return requestID
		}
	}
	return strings.TrimSpace(c.GetHeader(RequestIDHeader))
}

// ParseLogLevel parses the values accepted by generated applications.
func ParseLogLevel(value string) slog.Level {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "debug":
		return slog.LevelDebug
	case "warn", "warning":
		return slog.LevelWarn
	case "error":
		return slog.LevelError
	default:
		return slog.LevelInfo
	}
}

func requestIDFromHeader(value string) string {
	value = strings.TrimSpace(value)
	if requestIDRE.MatchString(value) {
		return value
	}
	return newID()
}

func routeName(c *gin.Context) string {
	if route := c.FullPath(); route != "" {
		return route
	}
	return unmatchedRoute
}

// LogError records an operational error with a stable event and optional
// structured attributes. It deliberately does not expose the error to clients.
func LogError(ctx context.Context, logger *slog.Logger, event string, err error, attrs ...any) {
	if logger == nil {
		logger = slog.Default()
	}
	if event == "" {
		event = "application.error"
	}
	attrs = append(attrs, "error", err)
	logger.ErrorContext(ctx, event, attrs...)
}

// StatusClass returns a compact status label useful for metrics and log
// aggregation without requiring callers to duplicate HTTP status logic.
func StatusClass(status int) string {
	switch {
	case status >= http.StatusInternalServerError:
		return "5xx"
	case status >= http.StatusBadRequest:
		return "4xx"
	case status >= http.StatusContinue:
		return strconv.Itoa(status/100) + "xx"
	default:
		return "2xx"
	}
}
