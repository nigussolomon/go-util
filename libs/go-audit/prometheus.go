package goaudit

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
)

const (
	prometheusRequests = "http_server_requests_total"
	prometheusDuration = "http_server_request_duration_seconds"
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
	total, err := p.scalar(ctx, fmt.Sprintf("sum(increase(%s[%s]))", prometheusRequests, windowText))
	if err != nil {
		return MetricsSnapshot{}, err
	}
	statusValues, err := p.vector(ctx, fmt.Sprintf("sum by (http_response_status_class)(increase(%s[%s]))", prometheusRequests, windowText))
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
	latency := LatencySnapshot{}
	for _, quantile := range []struct {
		name string
		dst  *float64
	}{
		{"0.5", &latency.P50Ms},
		{"0.95", &latency.P95Ms},
		{"0.99", &latency.P99Ms},
	} {
		value, queryErr := p.scalar(ctx, fmt.Sprintf(
			"histogram_quantile(%s, sum by (le)(rate(%s_bucket[%s]))) * 1000",
			quantile.name, prometheusDuration, windowText,
		))
		if queryErr != nil {
			return MetricsSnapshot{}, queryErr
		}
		*quantile.dst = value
	}
	max, err := p.scalar(ctx, fmt.Sprintf("max(%s_max)", prometheusDuration))
	if err == nil {
		latency.MaxMs = max * 1000
	}

	routes, err := p.routes(ctx, windowText)
	if err != nil {
		return MetricsSnapshot{}, err
	}
	series, err := p.series(ctx, window)
	if err != nil {
		return MetricsSnapshot{}, err
	}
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

type prometheusSample struct {
	metric map[string]string
	value  float64
}

func (p *PrometheusClient) routes(ctx context.Context, window string) ([]RouteSnapshot, error) {
	totals, err := p.vector(ctx, fmt.Sprintf("topk(20, sum by (http_request_method, http_route)(increase(%s[%s])))", prometheusRequests, window))
	if err != nil {
		return nil, err
	}
	errors, err := p.vector(ctx, fmt.Sprintf("sum by (http_request_method, http_route)(increase(%s{http_response_status_class=~\"4xx|5xx\"}[%s]))", prometheusRequests, window))
	if err != nil {
		return nil, err
	}
	p50, err := p.routeQuantiles(ctx, "0.5", window)
	if err != nil {
		return nil, err
	}
	p95, err := p.routeQuantiles(ctx, "0.95", window)
	if err != nil {
		return nil, err
	}
	p99, err := p.routeQuantiles(ctx, "0.99", window)
	if err != nil {
		return nil, err
	}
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
	return result, nil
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

func (p *PrometheusClient) do(ctx context.Context, path string, params url.Values, target any) error {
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
	if err := json.NewDecoder(response.Body).Decode(target); err != nil {
		return err
	}
	var parsed prometheusResponse
	data, _ := json.Marshal(target)
	_ = json.Unmarshal(data, &parsed)
	if parsed.Status == "error" {
		return fmt.Errorf("prometheus: %s", parsed.Error)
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
