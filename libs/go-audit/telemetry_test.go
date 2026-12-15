package goaudit

import (
	"context"
	"testing"
)

func TestTelemetryOperationalMetrics(t *testing.T) {
	ctx := context.Background()
	telemetry, err := NewTelemetry(ctx, TelemetryOptions{})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = telemetry.Shutdown(ctx) }()

	telemetry.ObserveRateLimit("login", "denied", "gorm")
	telemetry.ObserveRateLimitCleanup(3)
	telemetry.ObserveRateLimitCleanup(0)

	// Nil telemetry is a no-op so callers do not need a configured backend.
	var absent *Telemetry
	absent.ObserveRateLimit("login", "allowed", "memory")
	absent.ObserveRateLimitCleanup(1)
}
