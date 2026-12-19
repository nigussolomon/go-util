package goaudit

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
)

const (
	prometheusRequests = "http_server_requests_total"
	prometheusDuration = "http_server_request_duration_seconds"

	maxPrometheusResponseBytes = 4 << 20 // 4 MiB
	maxPrometheusConcurrency   = 6
)

type MetricsSnapshot struct {
	WindowMinutes int             `json:"windowMinutes"`
	GeneratedAt   time.Time       `json:"generatedAt"`
	Total         int64           `json:"total"`
	Status        StatusSnapshot  `json:"status"`
	Latency       LatencySnapshot `json:"latency"`
	Series        []MetricsPoint  `json:"series"`
	Routes        []RouteSnapshot `json:"routes"`
}

type StatusSnapshot struct {
	Informational int64 `json:"informational"`
	Success       int64 `json:"success"`
	Redirect      int64 `json:"redirect"`
	ClientError   int64 `json:"clientError"`
	ServerError   int64 `json:"serverError"`
}

type LatencySnapshot struct {
	P50Ms float64 `json:"p50Ms"`
	P95Ms float64 `json:"p95Ms"`
	P99Ms float64 `json:"p99Ms"`
	MaxMs float64 `json:"maxMs"`
}

type MetricsPoint struct {
	Timestamp time.Time `json:"timestamp"`
	Total     int64     `json:"total"`
	ErrorRate float64   `json:"errorRate"`
	P50Ms     float64   `json:"p50Ms"`
	P95Ms     float64   `json:"p95Ms"`
	P99Ms     float64   `json:"p99Ms"`
}

type RouteSnapshot struct {
	Route     string  `json:"route"`
	Total     int64   `json:"total"`
	ErrorRate float64 `json:"errorRate"`
	P50Ms     float64 `json:"p50Ms"`
	P95Ms     float64 `json:"p95Ms"`
	P99Ms     float64 `json:"p99Ms"`
}

// PrometheusClient reads observability aggregates from a Prometheus HTTP API.
type PrometheusClient struct {
	baseURL string
	client  *http.Client
}

// NewPrometheusClient returns nil when baseURL is empty. This makes missing
// production observability explicit through a 503 response instead of a local
// in-process fallback.
func NewPrometheusClient(baseURL string) *PrometheusClient {
	baseURL = strings.TrimRight(strings.TrimSpace(baseURL), "/")
	if baseURL == "" {
		return nil
	}
	return &PrometheusClient{baseURL: baseURL, client: &http.Client{Timeout: 5 * time.Second}}
}

func (p *PrometheusClient) Snapshot(ctx context.Context, window time.Duration) (MetricsSnapshot, error) {
	if p == nil {
		return MetricsSnapshot{}, errTelemetryUnavailable
	}
	windowText, err := prometheusWindow(window)
	if err != nil {
		return MetricsSnapshot{}, err
	}
	var (
		total        float64
		statusValues []prometheusSample
		latency      LatencySnapshot
		routeTotals  []prometheusSample
		routeErrors  []prometheusSample
		routeP50     map[string]float64
		routeP95     map[string]float64
		routeP99     map[string]float64
		series       []MetricsPoint
	)

	err = runParallel(ctx, maxPrometheusConcurrency,
		func(qCtx context.Context) error {
			val, qErr := p.scalar(qCtx, fmt.Sprintf("sum(increase(%s[%s]))", prometheusRequests, windowText))
			if qErr == nil {
				total = val
			}
			return qErr
		},
		func(qCtx context.Context) error {
			val, qErr := p.vector(qCtx, fmt.Sprintf("sum by (http_response_status_class)(increase(%s[%s]))", prometheusRequests, windowText))
			if qErr == nil {
				statusValues = val
			}
			return qErr
		},
		func(qCtx context.Context) error {
			val, qErr := p.scalar(qCtx, fmt.Sprintf(
				"histogram_quantile(0.5, sum by (le)(rate(%s_bucket[%s]))) * 1000",
				prometheusDuration, windowText,
			))
			if qErr == nil {
				latency.P50Ms = val
			}
			return qErr
		},
		func(qCtx context.Context) error {
			val, qErr := p.scalar(qCtx, fmt.Sprintf(
				"histogram_quantile(0.95, sum by (le)(rate(%s_bucket[%s]))) * 1000",
				prometheusDuration, windowText,
			))
			if qErr == nil {
				latency.P95Ms = val
			}
			return qErr
		},
		func(qCtx context.Context) error {
			val, qErr := p.scalar(qCtx, fmt.Sprintf(
				"histogram_quantile(0.99, sum by (le)(rate(%s_bucket[%s]))) * 1000",
				prometheusDuration, windowText,
			))
			if qErr == nil {
				latency.P99Ms = val
			}
			return qErr
		},
		func(qCtx context.Context) error {
			// Best-effort optional gauge; missing _max metric does not fail the snapshot.
			if maxVal, qErr := p.scalar(qCtx, fmt.Sprintf("max(%s_max)", prometheusDuration)); qErr == nil {
				latency.MaxMs = maxVal * 1000
			}
			return nil
		},
		func(qCtx context.Context) error {
			val, qErr := p.vector(qCtx, fmt.Sprintf("topk(20, sum by (http_request_method, http_route)(increase(%s[%s])))", prometheusRequests, windowText))
			if qErr == nil {
				routeTotals = val
			}
			return qErr
		},
		func(qCtx context.Context) error {
			val, qErr := p.vector(qCtx, fmt.Sprintf("sum by (http_request_method, http_route)(increase(%s{http_response_status_class=~\"4xx|5xx\"}[%s]))", prometheusRequests, windowText))
			if qErr == nil {
				routeErrors = val
			}
			return qErr
		},
		func(qCtx context.Context) error {
			val, qErr := p.routeQuantiles(qCtx, "0.5", windowText)
			if qErr == nil {
				routeP50 = val
			}
			return qErr
		},
		func(qCtx context.Context) error {
			val, qErr := p.routeQuantiles(qCtx, "0.95", windowText)
			if qErr == nil {
				routeP95 = val
			}
			return qErr
		},
		func(qCtx context.Context) error {
			val, qErr := p.routeQuantiles(qCtx, "0.99", windowText)
			if qErr == nil {
				routeP99 = val
			}
			return qErr
		},
		func(qCtx context.Context) error {
			val, qErr := p.series(qCtx, window)
			if qErr == nil {
				series = val
			}
			return qErr
		},
	)
	if err != nil {
		return MetricsSnapshot{}, err
	}

	status := StatusSnapshot{}
	for _, sample := range statusValues {
		switch sample.metric["http_response_status_class"] {
		case "2xx":
			status.Success += int64(sample.value)
		case "3xx":
			status.Redirect += int64(sample.value)
		case "4xx":
			status.ClientError += int64(sample.value)
		case "5xx":
			status.ServerError += int64(sample.value)
		default:
			status.Informational += int64(sample.value)
		}
	}

	routes := buildRouteSnapshots(routeTotals, routeErrors, routeP50, routeP95, routeP99)
	return MetricsSnapshot{
		WindowMinutes: int(window / time.Minute),
		GeneratedAt:   time.Now().UTC(),
		Total:         int64(total),
		Status:        status,
		Latency:       latency,
		Series:        series,
		Routes:        routes,
	}, nil
}

func runParallel(ctx context.Context, limit int, tasks ...func(context.Context) error) error {
	if len(tasks) == 0 {
		return nil
	}
	if limit <= 0 || limit > len(tasks) {
		limit = len(tasks)
	}
	runCtx, cancel := context.WithCancel(ctx)
	defer cancel()

	sem := make(chan struct{}, limit)
	var (
		wg       sync.WaitGroup
		errOnce  sync.Once
		firstErr error
	)
	for _, task := range tasks {
		wg.Add(1)
		go func(fn func(context.Context) error) {
			defer wg.Done()
			if runCtx.Err() != nil {
				errOnce.Do(func() {
					firstErr = runCtx.Err()
				})
				return
			}
			select {
			case sem <- struct{}{}:
				defer func() { <-sem }()
			case <-runCtx.Done():
				errOnce.Do(func() {
					firstErr = runCtx.Err()
				})
				return
			}
			if runCtx.Err() != nil {
				errOnce.Do(func() {
					firstErr = runCtx.Err()
				})
				return
			}
			if err := fn(runCtx); err != nil {
				errOnce.Do(func() {
					firstErr = err
					cancel()
				})
			}
		}(task)
	}
	wg.Wait()
	return firstErr
}

type prometheusSample struct {
	metric map[string]string
	value  float64
}

func buildRouteSnapshots(totals, errors []prometheusSample, p50, p95, p99 map[string]float64) []RouteSnapshot {
	errorMap := sampleMap(errors)
	result := make([]RouteSnapshot, 0, len(totals))
	for _, sample := range totals {
		key := routeKey(sample.metric)
		result = append(result, RouteSnapshot{
			Route:     key,
			Total:     int64(sample.value),
			ErrorRate: floatRate(int64(errorMap[key]), int64(sample.value)),
			P50Ms:     p50[key] * 1000,
			P95Ms:     p95[key] * 1000,
			P99Ms:     p99[key] * 1000,
		})
	}
	return result
}

func (p *PrometheusClient) routeQuantiles(ctx context.Context, quantile, window string) (map[string]float64, error) {
	values, err := p.vector(ctx, fmt.Sprintf(
		"histogram_quantile(%s, sum by (http_request_method, http_route, le)(rate(%s_bucket[%s])))",
		quantile, prometheusDuration, window,
	))
	if err != nil {
		return nil, err
	}
	result := make(map[string]float64, len(values))
	for _, sample := range values {
		result[routeKey(sample.metric)] = sample.value
	}
	return result, nil
}

func (p *PrometheusClient) series(ctx context.Context, window time.Duration) ([]MetricsPoint, error) {
	now := time.Now()
	start := now.Add(-window)
	step := int64(window.Seconds() / 120)
	if step < 60 {
		step = 60
	}
	query := fmt.Sprintf("histogram_quantile(0.99, sum by (le)(rate(%s_bucket[1m]))) * 1000", prometheusDuration)
	values, err := p.rangeQuery(ctx, query, start, now, step)
	if err != nil {
		return nil, err
	}
	result := make([]MetricsPoint, 0, len(values))
	for _, value := range values {
		result = append(result, MetricsPoint{
			Timestamp: value.timestamp,
			P99Ms:     value.value,
		})
	}
	return result, nil
}

type timeValue struct {
	timestamp time.Time
	value     float64
}

func (p *PrometheusClient) scalar(ctx context.Context, query string) (float64, error) {
	values, err := p.vector(ctx, query)
	if err != nil {
		return 0, err
	}
	if len(values) == 0 {
		return 0, nil
	}
	return values[0].value, nil
}

func (p *PrometheusClient) vector(ctx context.Context, query string) ([]prometheusSample, error) {
	var response prometheusResponse
	if err := p.do(ctx, "/api/v1/query", url.Values{"query": {query}}, &response); err != nil {
		return nil, err
	}
	if response.Data.ResultType != "vector" && response.Data.ResultType != "scalar" {
		return nil, fmt.Errorf("prometheus: unexpected result type %q", response.Data.ResultType)
	}
	result := make([]prometheusSample, 0, len(response.Data.Result))
	for _, item := range response.Data.Result {
		result = append(result, prometheusSample{metric: item.Metric, value: parsePromValue(item.Value)})
	}
	return result, nil
}

func (p *PrometheusClient) rangeQuery(ctx context.Context, query string, start, end time.Time, step int64) ([]timeValue, error) {
	var response prometheusResponse
	params := url.Values{
		"query": {query},
		"start": {strconv.FormatInt(start.Unix(), 10)},
		"end":   {strconv.FormatInt(end.Unix(), 10)},
		"step":  {strconv.FormatInt(step, 10)},
	}
	if err := p.do(ctx, "/api/v1/query_range", params, &response); err != nil {
		return nil, err
	}
	var result [][]any
	for _, item := range response.Data.Result {
		result = append(result, item.Values...)
	}
	values := make([]timeValue, 0)
	for _, item := range result {
		if len(item) != 2 {
			continue
		}
		timestamp, _ := item[0].(float64)
		value, _ := strconv.ParseFloat(fmt.Sprint(item[1]), 64)
		value = finiteMetricValue(value)
		values = append(values, timeValue{timestamp: time.Unix(int64(timestamp), 0).UTC(), value: value})
	}
	sort.Slice(values, func(i, j int) bool { return values[i].timestamp.Before(values[j].timestamp) })
	return values, nil
}

type prometheusResponse struct {
	Status string `json:"status"`
	Error  string `json:"error"`
	Data   struct {
		ResultType string             `json:"resultType"`
		Result     []prometheusResult `json:"result"`
	} `json:"data"`
}

type prometheusResult struct {
	Metric map[string]string `json:"metric"`
	Value  []any             `json:"value"`
	Values [][]any           `json:"values"`
}

func (p *PrometheusClient) do(ctx context.Context, path string, params url.Values, target *prometheusResponse) error {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, p.baseURL+path+"?"+params.Encode(), nil)
	if err != nil {
		return err
	}
	response, err := p.client.Do(request)
	if err != nil {
		return err
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return fmt.Errorf("prometheus: HTTP %s", response.Status)
	}
	body, err := io.ReadAll(io.LimitReader(response.Body, maxPrometheusResponseBytes+1))
	if err != nil {
		return err
	}
	if len(body) > maxPrometheusResponseBytes {
		return fmt.Errorf("prometheus: response exceeds %d bytes", maxPrometheusResponseBytes)
	}
	if err := json.Unmarshal(body, target); err != nil {
		return err
	}
	if target.Status == "error" {
		return fmt.Errorf("prometheus: %s", target.Error)
	}
	return nil
}

func routeKey(labels map[string]string) string {
	return strings.ToUpper(labels["http_request_method"]) + " " + labels["http_route"]
}

func sampleMap(samples []prometheusSample) map[string]float64 {
	result := make(map[string]float64, len(samples))
	for _, sample := range samples {
		result[routeKey(sample.metric)] = sample.value
	}
	return result
}

func parseMetricsWindow(value string) (time.Duration, error) {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "15m":
		return 15 * time.Minute, nil
	case "1h":
		return time.Hour, nil
	case "6h":
		return 6 * time.Hour, nil
	case "24h":
		return 24 * time.Hour, nil
	default:
		return 0, fmt.Errorf("prometheus: unsupported window")
	}
}

func floatRate(value, total int64) float64 {
	if total == 0 {
		return 0
	}
	return float64(value) / float64(total) * 100
}

func parsePromValue(value []any) float64 {
	if len(value) < 2 {
		return 0
	}
	parsed, _ := strconv.ParseFloat(fmt.Sprint(value[1]), 64)
	return finiteMetricValue(parsed)
}

func finiteMetricValue(value float64) float64 {
	if math.IsNaN(value) || math.IsInf(value, 0) {
		return 0
	}
	return value
}

func prometheusWindow(window time.Duration) (string, error) {
	switch window {
	case 15 * time.Minute:
		return "15m", nil
	case time.Hour:
		return "1h", nil
	case 6 * time.Hour:
		return "6h", nil
	case 24 * time.Hour:
		return "24h", nil
	default:
		return "", fmt.Errorf("prometheus: unsupported window")
	}
}

// PrometheusMetricsHandler serves metrics for an authenticated admin route.
func PrometheusMetricsHandler(client *PrometheusClient) gin.HandlerFunc {
	return func(c *gin.Context) {
		window, err := parseMetricsWindow(c.DefaultQuery("window", "1h"))
		if err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"status": "error", "message": "invalid metrics window"})
			return
		}
		snapshot, err := client.Snapshot(c.Request.Context(), window)
		if err != nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"status": "error", "message": "observability backend unavailable"})
			return
		}
		c.JSON(http.StatusOK, gin.H{"status": "success", "data": snapshot})
	}
}
