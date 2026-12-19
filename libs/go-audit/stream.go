package goaudit

import (
	"encoding/json"
	"fmt"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
)

const (
	defaultStreamSnapshotInterval  = 5 * time.Second
	defaultStreamHeartbeatInterval = 15 * time.Second
)

// ObservabilityStreamOptions tunes SSE snapshot and heartbeat cadences.
type ObservabilityStreamOptions struct {
	SnapshotInterval  time.Duration
	HeartbeatInterval time.Duration
}

// ObservabilityStreamHandler streams live request events and periodic
// Prometheus snapshots over Server-Sent Events (SSE) for an authenticated admin
// route.
func ObservabilityStreamHandler(client *PrometheusClient, telemetry *Telemetry, opts ...ObservabilityStreamOptions) gin.HandlerFunc {
	cfg := ObservabilityStreamOptions{
		SnapshotInterval:  defaultStreamSnapshotInterval,
		HeartbeatInterval: defaultStreamHeartbeatInterval,
	}
	if len(opts) > 0 {
		if opts[0].SnapshotInterval > 0 {
			cfg.SnapshotInterval = opts[0].SnapshotInterval
		}
		if opts[0].HeartbeatInterval > 0 {
			cfg.HeartbeatInterval = opts[0].HeartbeatInterval
		}
	}

	return func(c *gin.Context) {
		window, err := parseMetricsWindow(c.DefaultQuery("window", "1h"))
		if err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"status": "error", "message": "invalid metrics window"})
			return
		}

		var reqCh <-chan RequestEvent
		unsubscribe := func() {}
		if telemetry != nil {
			var ok bool
			reqCh, unsubscribe, ok = telemetry.Subscribe()
			if !ok {
				c.JSON(http.StatusServiceUnavailable, gin.H{"status": "error", "message": "too many observability stream subscribers"})
				return
			}
		}
		defer unsubscribe()

		// Clear any server-level WriteTimeout on this long-lived SSE connection.
		rc := http.NewResponseController(c.Writer)
		_ = rc.SetWriteDeadline(time.Time{})

		h := c.Writer.Header()
		h.Set("Content-Type", "text/event-stream")
		h.Set("Cache-Control", "no-cache")
		h.Set("Connection", "keep-alive")
		h.Set("X-Accel-Buffering", "no")
		c.Status(http.StatusOK)

		writeEvent := func(event string, payload any) bool {
			data, err := json.Marshal(payload)
			if err != nil {
				return true
			}
			if _, err := fmt.Fprintf(c.Writer, "event: %s\ndata: %s\n\n", event, data); err != nil {
				return false
			}
			c.Writer.Flush()
			return true
		}

		sendSnapshot := func() bool {
			if client == nil {
				return writeEvent("status", gin.H{"backendAvailable": false})
			}
			snap, err := client.Snapshot(c.Request.Context(), window)
			if err != nil {
				return writeEvent("status", gin.H{"backendAvailable": false})
			}
			return writeEvent("snapshot", snap)
		}

		c.Writer.Flush()
		if !sendSnapshot() {
			return
		}

		snapTicker := time.NewTicker(cfg.SnapshotInterval)
		defer snapTicker.Stop()
		hbTicker := time.NewTicker(cfg.HeartbeatInterval)
		defer hbTicker.Stop()

		ctx := c.Request.Context()
		for {
			select {
			case <-ctx.Done():
				return
			case ev, ok := <-reqCh:
				if !ok {
					return
				}
				if !writeEvent("request", ev) {
					return
				}
			case <-snapTicker.C:
				if !sendSnapshot() {
					return
				}
			case <-hbTicker.C:
				if _, err := fmt.Fprint(c.Writer, ": keepalive\n\n"); err != nil {
					return
				}
				c.Writer.Flush()
			}
		}
	}
}
