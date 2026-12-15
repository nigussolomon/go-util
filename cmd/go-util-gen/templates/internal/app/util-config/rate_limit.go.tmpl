package utilconfig

import (
	"context"
	"log/slog"
	"time"

	goaudit "github.com/nigussolomon/go-util/libs/go-audit"
	goauth "github.com/nigussolomon/go-util/libs/go-auth"
	"gorm.io/gorm"
)

// rateLimitObserver forwards bounded auth decisions to the shared telemetry.
// go-auth never passes keys, IPs, or identifiers through this interface.
type rateLimitObserver struct {
	telemetry *goaudit.Telemetry
	storeKind string
}

// NewRateLimitObserver returns an observer labelled only by operation, outcome,
// and the configured store kind.
func NewRateLimitObserver(telemetry *goaudit.Telemetry, storeKind string) goauth.RateLimitObserver {
	return &rateLimitObserver{telemetry: telemetry, storeKind: storeKind}
}

func (o *rateLimitObserver) ObserveRateLimit(operation string, outcome goauth.RateLimitOutcome) {
	o.telemetry.ObserveRateLimit(operation, string(outcome), o.storeKind)
}

// RateLimitCleanup owns a bounded reclamation loop for expired counters. The
// application starts it only when the gorm store is selected and stops it on
// graceful shutdown.
type RateLimitCleanup struct {
	cancel context.CancelFunc
	done   chan struct{}
}

// StartRateLimitCleanup starts the reclamation loop. It returns immediately;
// Close cancels the loop and waits for it to finish.
func StartRateLimitCleanup(db *gorm.DB, interval time.Duration, batch int, telemetry *goaudit.Telemetry) *RateLimitCleanup {
	ctx, cancel := context.WithCancel(context.Background())
	job := &RateLimitCleanup{cancel: cancel, done: make(chan struct{})}
	go func() {
		defer close(job.done)
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				rows, err := goauth.CleanupExpiredRateLimits(ctx, db, batch)
				if err != nil {
					// Log the error category only; no keys are involved here.
					slog.ErrorContext(ctx, "go-util: rate limit cleanup failed", "error", err)
					continue
				}
				telemetry.ObserveRateLimitCleanup(rows)
			}
		}
	}()
	return job
}

// Close stops the loop and waits for the in-flight pass to finish.
func (c *RateLimitCleanup) Close() error {
	c.cancel()
	<-c.done
	return nil
}
