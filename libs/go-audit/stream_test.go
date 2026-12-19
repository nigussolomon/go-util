package goaudit

import (
	"bufio"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
)

func TestObservabilityStreamLiveRequestsAndSnapshots(t *testing.T) {
	gin.SetMode(gin.TestMode)

	prom := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"status":"success","data":{"resultType":"vector","result":[]}}`))
	}))
	defer prom.Close()

	telemetry, err := NewTelemetry(context.Background(), TelemetryOptions{ServiceName: "stream-test"})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = telemetry.Shutdown(context.Background()) }()

	router := gin.New()
	router.GET("/api/observability/stream", ObservabilityStreamHandler(
		NewPrometheusClient(prom.URL),
		telemetry,
		ObservabilityStreamOptions{
			SnapshotInterval:  40 * time.Millisecond,
			HeartbeatInterval: time.Hour,
		},
	))

	srv := httptest.NewServer(router)
	defer srv.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, srv.URL+"/api/observability/stream?window=15m", nil)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200", resp.StatusCode)
	}
	if ct := resp.Header.Get("Content-Type"); !strings.Contains(ct, "text/event-stream") {
		t.Fatalf("content-type = %q, want text/event-stream", ct)
	}

	scanner := bufio.NewScanner(resp.Body)
	readEvent := func() (string, string) {
		t.Helper()
		var ev, data string
		for scanner.Scan() {
			line := scanner.Text()
			if line == "" {
				if ev != "" || data != "" {
					return ev, data
				}
				continue
			}
			if strings.HasPrefix(line, "event: ") {
				ev = strings.TrimPrefix(line, "event: ")
			} else if strings.HasPrefix(line, "data: ") {
				data = strings.TrimPrefix(line, "data: ")
			}
		}
		t.Fatalf("stream closed before event arrived (err=%v)", scanner.Err())
		return "", ""
	}

	// First event is the initial snapshot.
	ev, data := readEvent()
	if ev != "snapshot" {
		t.Fatalf("first event = %q, want snapshot", ev)
	}
	var snap MetricsSnapshot
	if err := json.Unmarshal([]byte(data), &snap); err != nil {
		t.Fatalf("invalid snapshot JSON: %v", err)
	}
	if snap.WindowMinutes != 15 {
		t.Fatalf("windowMinutes = %d, want 15", snap.WindowMinutes)
	}

	// Observe a live request and verify it arrives immediately as event: request.
	telemetry.Observe("GET", "/api/posts", 200, 12*time.Millisecond)
	var gotReq RequestEvent
	for i := 0; i < 5; i++ {
		ev, data = readEvent()
		if ev == "request" {
			if err := json.Unmarshal([]byte(data), &gotReq); err != nil {
				t.Fatalf("invalid request JSON: %v", err)
			}
			break
		}
	}
	if gotReq.Route != "/api/posts" || gotReq.Status != 200 || gotReq.Method != "GET" {
		t.Fatalf("unexpected live request event: %+v", gotReq)
	}
}

func TestObservabilityStreamSubscriberCapAndShutdown(t *testing.T) {
	gin.SetMode(gin.TestMode)
	telemetry, err := NewTelemetry(context.Background(), TelemetryOptions{ServiceName: "cap-test"})
	if err != nil {
		t.Fatal(err)
	}

	unsubs := make([]func(), 0, maxStreamSubscribers)
	for i := 0; i < maxStreamSubscribers; i++ {
		_, unsub, ok := telemetry.Subscribe()
		if !ok {
			t.Fatalf("subscriber %d unexpectedly rejected", i)
		}
		unsubs = append(unsubs, unsub)
	}

	// Next subscriber over cap must return 503.
	router := gin.New()
	router.GET("/stream", ObservabilityStreamHandler(nil, telemetry))
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/stream?window=1h", nil)
	router.ServeHTTP(w, req)
	if w.Code != http.StatusServiceUnavailable {
		t.Fatalf("over-cap status = %d, want 503", w.Code)
	}

	// Shutdown closes all active subscriber channels cleanly.
	if err := telemetry.Shutdown(context.Background()); err != nil {
		t.Fatal(err)
	}
	for _, unsub := range unsubs {
		unsub() // idempotent
	}
	if _, _, ok := telemetry.Subscribe(); ok {
		t.Fatal("Subscribe should fail after Shutdown")
	}
}

func TestTelemetryObserveSkipsStreamingRoutes(t *testing.T) {
	telemetry, err := NewTelemetry(context.Background(), TelemetryOptions{ServiceName: "skip-stream-test"})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = telemetry.Shutdown(context.Background()) }()

	ch, unsub, ok := telemetry.Subscribe()
	if !ok {
		t.Fatal("Subscribe failed")
	}
	defer unsub()

	telemetry.Observe("GET", "/api/observability/stream", 200, 30*time.Second)
	telemetry.Observe("GET", "/api/notify/ws", 101, 60*time.Second)
	telemetry.Observe("GET", "/api/health", 200, 2*time.Millisecond)

	select {
	case ev := <-ch:
		if ev.Route != "/api/health" {
			t.Fatalf("expected /api/health, got %+v", ev)
		}
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for /api/health event")
	}
}
