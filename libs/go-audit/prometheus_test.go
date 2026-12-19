package goaudit

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestPrometheusSnapshotParallelQueries(t *testing.T) {
	var inFlight atomic.Int32
	var maxInFlight atomic.Int32

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		cur := inFlight.Add(1)
		for {
			prev := maxInFlight.Load()
			if cur <= prev || maxInFlight.CompareAndSwap(prev, cur) {
				break
			}
		}
		defer inFlight.Add(-1)
		time.Sleep(15 * time.Millisecond)

		w.Header().Set("Content-Type", "application/json")
		query := r.URL.Query().Get("query")
		if r.URL.Path == "/api/v1/query_range" {
			_ = json.NewEncoder(w).Encode(map[string]any{
				"status": "success",
				"data": map[string]any{
					"resultType": "matrix",
					"result": []map[string]any{
						{"values": [][]any{{float64(1700000000), "12.5"}}},
					},
				},
			})
			return
		}
		switch {
		case strings.Contains(query, "_max)"):
			_ = json.NewEncoder(w).Encode(map[string]any{
				"status": "error",
				"error":  "not present",
			})
		case strings.Contains(query, "http_response_status_class"):
			_ = json.NewEncoder(w).Encode(map[string]any{
				"status": "success",
				"data": map[string]any{
					"resultType": "vector",
					"result": []map[string]any{
						{"metric": map[string]string{"http_response_status_class": "2xx"}, "value": []any{float64(1), "10"}},
						{"metric": map[string]string{"http_response_status_class": "5xx"}, "value": []any{float64(1), "2"}},
					},
				},
			})
		case strings.Contains(query, "topk(20"):
			_ = json.NewEncoder(w).Encode(map[string]any{
				"status": "success",
				"data": map[string]any{
					"resultType": "vector",
					"result": []map[string]any{
						{"metric": map[string]string{"http_request_method": "get", "http_route": "/items"}, "value": []any{float64(1), "10"}},
					},
				},
			})
		default:
			_ = json.NewEncoder(w).Encode(map[string]any{
				"status": "success",
				"data": map[string]any{
					"resultType": "vector",
					"result": []map[string]any{
						{"metric": map[string]string{"http_request_method": "get", "http_route": "/items"}, "value": []any{float64(1), "12"}},
					},
				},
			})
		}
	}))
	defer server.Close()

	client := NewPrometheusClient(server.URL)
	snap, err := client.Snapshot(context.Background(), time.Hour)
	if err != nil {
		t.Fatalf("Snapshot() error: %v", err)
	}
	if snap.Total != 12 || snap.Status.Success != 10 || snap.Status.ServerError != 2 {
		t.Fatalf("unexpected snapshot totals: %#v", snap)
	}
	if len(snap.Routes) != 1 || snap.Routes[0].Route != "GET /items" {
		t.Fatalf("unexpected routes: %#v", snap.Routes)
	}
	if len(snap.Series) != 1 || snap.Series[0].P99Ms != 12.5 {
		t.Fatalf("unexpected series: %#v", snap.Series)
	}
	if got := maxInFlight.Load(); got < 2 {
		t.Fatalf("expected parallel queries (maxInFlight >= 2), got %d", got)
	}
}

func TestPrometheusDoHandlesErrorStatusAndBodyLimit(t *testing.T) {
	t.Run("prometheus error status", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"status":"error","error":"bad_data: invalid expression"}`))
		}))
		defer server.Close()

		client := NewPrometheusClient(server.URL)
		var resp prometheusResponse
		err := client.do(context.Background(), "/api/v1/query", nil, &resp)
		if err == nil || !strings.Contains(err.Error(), "bad_data") {
			t.Fatalf("expected prometheus error message, got %v", err)
		}
	})

	t.Run("oversized response rejected", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(strings.Repeat("a", maxPrometheusResponseBytes+16)))
		}))
		defer server.Close()

		client := NewPrometheusClient(server.URL)
		var resp prometheusResponse
		err := client.do(context.Background(), "/api/v1/query", nil, &resp)
		if err == nil || !strings.Contains(err.Error(), "exceeds") {
			t.Fatalf("expected size limit error, got %v", err)
		}
	})

	t.Run("cancelled context returns error", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		client := NewPrometheusClient("http://127.0.0.1:1")
		_, err := client.Snapshot(ctx, time.Hour)
		if err == nil {
			t.Fatal("expected error for cancelled context")
		}
	})
}

func TestRunParallelSkipsTasksWhenContextCancelled(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	var executed atomic.Int32
	tasks := make([]func(context.Context) error, 16)
	for i := range tasks {
		tasks[i] = func(context.Context) error {
			executed.Add(1)
			return nil
		}
	}
	if err := runParallel(ctx, 4, tasks...); err != context.Canceled {
		t.Fatalf("runParallel() err = %v, want context.Canceled", err)
	}
	if got := executed.Load(); got != 0 {
		t.Fatalf("executed %d tasks on cancelled context, want 0", got)
	}
}
