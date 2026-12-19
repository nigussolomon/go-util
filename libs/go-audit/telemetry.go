package goaudit

import (
	"context"
	"errors"
	"math"
	"net/url"
	"strings"
	"sync"
	"time"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/exporters/otlp/otlpmetric/otlpmetrichttp"
	otelmetric "go.opentelemetry.io/otel/metric"
	metric_sdk "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/resource"
	semconv "go.opentelemetry.io/otel/semconv/v1.34.0"
)

const (
	defaultExportInterval = 5 * time.Second
	maxStreamSubscribers  = 64
	streamSubscriberBuf   = 64
)

// RequestEvent is one completed HTTP request published to live SSE subscribers.
type RequestEvent struct {
	Method      string  `json:"method"`
	Route       string  `json:"route"`
	Status      int     `json:"status"`
	StatusClass string  `json:"statusClass"`
	DurationMs  float64 `json:"durationMs"`
	Timestamp   string  `json:"timestamp"`
}

// Telemetry records request metrics through OpenTelemetry and fans out live
// request events to bounded in-process SSE subscribers.
type Telemetry struct {
	provider           *metric_sdk.MeterProvider
	requests           otelmetric.Int64Counter
	duration           otelmetric.Float64Histogram
	rateLimitDecisions otelmetric.Int64Counter
	cleanupRows        otelmetric.Int64Counter

	mu     sync.RWMutex
	subs   map[chan RequestEvent]struct{}
	closed bool
}

// TelemetryOptions configures OpenTelemetry metrics export.
type TelemetryOptions struct {
	ServiceName    string
	Endpoint       string
	ExportInterval time.Duration
}

// NewTelemetry creates an OTLP/HTTP metric provider. An empty endpoint creates
// instruments without an exporter; this is useful for tests, but production
// deployments should configure an OTLP collector.
func NewTelemetry(ctx context.Context, options TelemetryOptions) (*Telemetry, error) {
	serviceName := strings.TrimSpace(options.ServiceName)
	if serviceName == "" {
		serviceName = "go-util-service"
	}
	res, err := resource.New(ctx,
		resource.WithAttributes(
			semconv.ServiceName(serviceName),
			attribute.String("telemetry.sdk.language", "go"),
		),
	)
	if err != nil {
		return nil, err
	}

	var provider *metric_sdk.MeterProvider
	if strings.TrimSpace(options.Endpoint) == "" {
		provider = metric_sdk.NewMeterProvider(metric_sdk.WithResource(res))
	} else {
		exporterOptions := []otlpmetrichttp.Option{otlpmetrichttp.WithEndpointURL(options.Endpoint)}
		if parsed, parseErr := url.Parse(options.Endpoint); parseErr == nil && parsed.Scheme == "http" {
			exporterOptions = append(exporterOptions, otlpmetrichttp.WithInsecure())
		}
		exporter, exportErr := otlpmetrichttp.New(ctx, exporterOptions...)
		if exportErr != nil {
			return nil, exportErr
		}
		interval := options.ExportInterval
		if interval <= 0 {
			interval = defaultExportInterval
		}
		provider = metric_sdk.NewMeterProvider(
			metric_sdk.WithResource(res),
			metric_sdk.WithReader(metric_sdk.NewPeriodicReader(exporter, metric_sdk.WithInterval(interval))),
		)
	}
	meter := provider.Meter("github.com/nigussolomon/go-util/libs/go-audit")
	requests, err := meter.Int64Counter(
		"http.server.requests",
		otelmetric.WithDescription("Completed HTTP requests"),
		otelmetric.WithUnit("{request}"),
	)
	if err != nil {
		_ = provider.Shutdown(ctx)
		return nil, err
	}
	duration, err := meter.Float64Histogram(
		"http.server.request.duration",
		otelmetric.WithDescription("Completed HTTP request duration"),
		otelmetric.WithUnit("s"),
		otelmetric.WithExplicitBucketBoundaries(
			0.001, 0.005, 0.01, 0.025, 0.05, 0.1, 0.25, 0.5, 1, 2.5, 5, 10,
		),
	)
	if err != nil {
		_ = provider.Shutdown(ctx)
		return nil, err
	}
	rateLimitDecisions, err := meter.Int64Counter(
		"auth.rate_limit.decisions",
		otelmetric.WithDescription("Rate-limit decisions by operation, outcome, and store kind"),
		otelmetric.WithUnit("{decision}"),
	)
	if err != nil {
		_ = provider.Shutdown(ctx)
		return nil, err
	}
	cleanupRows, err := meter.Int64Counter(
		"auth.rate_limit.cleanup.rows",
		otelmetric.WithDescription("Expired rate-limit rows reclaimed"),
		otelmetric.WithUnit("{row}"),
	)
	if err != nil {
		_ = provider.Shutdown(ctx)
		return nil, err
	}
	return &Telemetry{
		provider:           provider,
		requests:           requests,
		duration:           duration,
		rateLimitDecisions: rateLimitDecisions,
		cleanupRows:        cleanupRows,
		subs:               make(map[chan RequestEvent]struct{}),
	}, nil
}

// Observe records one request with bounded-cardinality attributes.
// Long-lived streaming routes (SSE/WebSocket) are skipped so connection
// lifetimes do not skew HTTP latency percentiles.
func (t *Telemetry) Observe(method, route string, status int, duration time.Duration) {
	if t == nil {
		return
	}
	if strings.HasSuffix(route, "/observability/stream") || strings.HasSuffix(route, "/notify/ws") {
		return
	}
	attrs := otelmetric.WithAttributes(
		attribute.String("http.request.method", strings.ToUpper(method)),
		attribute.String("http.route", route),
		attribute.String("http.response.status_class", StatusClass(status)),
	)
	ctx := context.Background()
	t.requests.Add(ctx, 1, attrs)
	t.duration.Record(ctx, duration.Seconds(), attrs)

	ev := RequestEvent{
		Method:      strings.ToUpper(method),
		Route:       route,
		Status:      status,
		StatusClass: StatusClass(status),
		DurationMs:  math.Round(duration.Seconds()*100000) / 100,
		Timestamp:   time.Now().UTC().Format(time.RFC3339Nano),
	}
	t.mu.RLock()
	if !t.closed {
		for ch := range t.subs {
			select {
			case ch <- ev:
			default:
			}
		}
	}
	t.mu.RUnlock()
}

// Subscribe registers a bounded non-blocking subscriber for live request events.
// Returns (nil, noop, false) if telemetry is nil, shut down, or at capacity.
func (t *Telemetry) Subscribe() (<-chan RequestEvent, func(), bool) {
	if t == nil {
		return nil, func() {}, false
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.closed || len(t.subs) >= maxStreamSubscribers {
		return nil, func() {}, false
	}
	if t.subs == nil {
		t.subs = make(map[chan RequestEvent]struct{})
	}
	ch := make(chan RequestEvent, streamSubscriberBuf)
	t.subs[ch] = struct{}{}
	var once sync.Once
	unsubscribe := func() {
		once.Do(func() {
			t.mu.Lock()
			if _, ok := t.subs[ch]; ok {
				delete(t.subs, ch)
				close(ch)
			}
			t.mu.Unlock()
		})
	}
	return ch, unsubscribe, true
}

// ObserveRateLimit records one bounded decision. Callers supply operation,
// outcome, and store kind from fixed sets; keys and identifiers are never
// accepted as labels.
func (t *Telemetry) ObserveRateLimit(operation, outcome, storeKind string) {
	if t == nil || t.rateLimitDecisions == nil {
		return
	}
	attrs := otelmetric.WithAttributes(
		attribute.String("operation", operation),
		attribute.String("outcome", outcome),
		attribute.String("store", storeKind),
	)
	t.rateLimitDecisions.Add(context.Background(), 1, attrs)
}

// ObserveRateLimitCleanup records the number of expired counters reclaimed.
func (t *Telemetry) ObserveRateLimitCleanup(rows int64) {
	if t == nil || t.cleanupRows == nil || rows <= 0 {
		return
	}
	t.cleanupRows.Add(context.Background(), rows)
}

// Shutdown closes live SSE subscribers and flushes pending OTLP metrics.
func (t *Telemetry) Shutdown(ctx context.Context) error {
	if t == nil {
		return nil
	}
	t.mu.Lock()
	if !t.closed {
		t.closed = true
		for ch := range t.subs {
			delete(t.subs, ch)
			close(ch)
		}
	}
	t.mu.Unlock()
	if t.provider == nil {
		return nil
	}
	return t.provider.Shutdown(ctx)
}

var errTelemetryUnavailable = errors.New("go-audit: prometheus backend is not configured")
