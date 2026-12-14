package goaudit

import (
	"context"
	"errors"
	"net/url"
	"strings"
	"time"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/exporters/otlp/otlpmetric/otlpmetrichttp"
	otelmetric "go.opentelemetry.io/otel/metric"
	metric_sdk "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/resource"
	semconv "go.opentelemetry.io/otel/semconv/v1.34.0"
)

// Telemetry records request metrics through OpenTelemetry. Export and storage
// are delegated to the configured OTLP collector.
type Telemetry struct {
	provider *metric_sdk.MeterProvider
	requests otelmetric.Int64Counter
	duration otelmetric.Float64Histogram
}

// TelemetryOptions configures OpenTelemetry metrics export.
type TelemetryOptions struct {
	ServiceName string
	Endpoint    string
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
		provider = metric_sdk.NewMeterProvider(
			metric_sdk.WithResource(res),
			metric_sdk.WithReader(metric_sdk.NewPeriodicReader(exporter)),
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
	)
	if err != nil {
		_ = provider.Shutdown(ctx)
		return nil, err
	}
	return &Telemetry{provider: provider, requests: requests, duration: duration}, nil
}

// Observe records one request with bounded-cardinality attributes.
func (t *Telemetry) Observe(method, route string, status int, duration time.Duration) {
	if t == nil {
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
}

// Shutdown flushes pending OTLP metrics.
func (t *Telemetry) Shutdown(ctx context.Context) error {
	if t == nil || t.provider == nil {
		return nil
	}
	return t.provider.Shutdown(ctx)
}

var errTelemetryUnavailable = errors.New("go-audit: prometheus backend is not configured")
