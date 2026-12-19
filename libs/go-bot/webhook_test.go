package gobot

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	goerror "github.com/nigussolomon/go-util/libs/go-error"
)

const testSecret = "webhook-secret"

func strictAdapter() *stubAdapter {
	a := &stubAdapter{}
	a.verify = func(r *http.Request, bot *Bot, hash []byte) error {
		got := r.Header.Get("X-Telegram-Bot-Api-Secret-Token")
		if got == "" || !SecureEqual(HashSecret(got), hash) {
			return goerror.Keyed(http.StatusUnauthorized, goerror.BotSecretMismatch, nil)
		}
		return nil
	}
	a.parse = func(raw []byte) (string, any, error) {
		var update struct {
			UpdateID int64 `json:"update_id"`
		}
		if err := json.Unmarshal(raw, &update); err != nil {
			return "", nil, goerror.Keyed(http.StatusBadRequest, goerror.ValidationFailed, nil)
		}
		if update.UpdateID <= 0 {
			return "", nil, goerror.Keyed(http.StatusBadRequest, goerror.ValidationFailed, nil)
		}
		return strconv.FormatInt(update.UpdateID, 10), &update, nil
	}
	return a
}

func webhookRouter(s *Service) *gin.Engine {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	s.RegisterWebhookRoutes(router.Group("/api"))
	return router
}

func postWebhook(router *gin.Engine, slug, body, secret string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, "/api/webhook/telegram/"+slug, strings.NewReader(body))
	if secret != "" {
		req.Header.Set("X-Telegram-Bot-Api-Secret-Token", secret)
	}
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	return rec
}

func TestWebhookEnqueuesOncePerUpdate(t *testing.T) {
	ctx := context.Background()
	service, adapter, metrics := newTestService(t)
	service.adapters[ChannelTelegram] = strictAdapter()
	_ = adapter
	p, err := service.RegisterBot(ctx, RegisterBotInput{Name: "Bot", Channel: ChannelTelegram, Token: "token"})
	if err != nil {
		t.Fatal(err)
	}
	// Use a known secret so the strict test adapter can verify requests.
	if err := service.store.SetSecretHash(ctx, p.Bot.ID, HashSecret(testSecret)); err != nil {
		t.Fatal(err)
	}
	router := webhookRouter(service)
	body := `{"update_id":42,"message":{"chat":{"id":1},"text":"hi"}}`

	if rec := postWebhook(router, p.Bot.Slug, body, testSecret); rec.Code != http.StatusOK {
		t.Fatalf("first delivery: %d %s", rec.Code, rec.Body.String())
	}
	status, _ := service.QueueStatus(ctx, p.Bot.ID)
	if status.Pending != 1 {
		t.Fatalf("pending = %d", status.Pending)
	}
	if rec := postWebhook(router, p.Bot.Slug, body, testSecret); rec.Code != http.StatusOK {
		t.Fatalf("duplicate delivery: %d", rec.Code)
	}
	status, _ = service.QueueStatus(ctx, p.Bot.ID)
	if status.Pending != 1 {
		t.Fatalf("duplicate created a second item: %#v", status)
	}
	foundAccepted := false
	foundDuplicate := false
	for _, event := range metrics.events {
		if event.operation == "webhook" && event.outcome == "accepted" {
			foundAccepted = true
		}
		if event.operation == "update" && event.outcome == "duplicate" && event.channel == "telegram" {
			foundDuplicate = true
		}
	}
	if !foundAccepted {
		t.Fatal("no accepted metric recorded")
	}
	if !foundDuplicate {
		t.Fatal("no duplicate metric recorded")
	}
}

func TestWebhookRejections(t *testing.T) {
	ctx := context.Background()
	service, _, _ := newTestService(t)
	service.adapters[ChannelTelegram] = strictAdapter()
	p, err := service.RegisterBot(ctx, RegisterBotInput{Name: "Bot", Channel: ChannelTelegram, Token: "token"})
	if err != nil {
		t.Fatal(err)
	}
	// Use a known secret so the strict test adapter can verify requests.
	if err := service.store.SetSecretHash(ctx, p.Bot.ID, HashSecret(testSecret)); err != nil {
		t.Fatal(err)
	}
	router := webhookRouter(service)
	body := `{"update_id":1}`

	cases := []struct {
		name   string
		url    string
		body   string
		secret string
		want   int
	}{
		{"unknown channel", "/api/webhook/unknown/" + p.Bot.Slug, body, testSecret, http.StatusNotFound},
		{"malformed slug", "/api/webhook/telegram/bad", body, testSecret, http.StatusNotFound},
		{"unknown slug", "/api/webhook/telegram/abcdefghijklmnopqrstuvwx", body, testSecret, http.StatusNotFound},
		{"missing secret", "/api/webhook/telegram/" + p.Bot.Slug, body, "", http.StatusUnauthorized},
		{"wrong secret", "/api/webhook/telegram/" + p.Bot.Slug, body, "wrong", http.StatusUnauthorized},
		{"invalid json", "/api/webhook/telegram/" + p.Bot.Slug, "not-json", testSecret, http.StatusBadRequest},
		{"missing update id", "/api/webhook/telegram/" + p.Bot.Slug, `{}`, testSecret, http.StatusBadRequest},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodPost, tc.url, strings.NewReader(tc.body))
			if tc.secret != "" {
				req.Header.Set("X-Telegram-Bot-Api-Secret-Token", tc.secret)
			}
			rec := httptest.NewRecorder()
			router.ServeHTTP(rec, req)
			if rec.Code != tc.want {
				t.Fatalf("got %d, want %d: %s", rec.Code, tc.want, rec.Body.String())
			}
		})
	}
	status, _ := service.QueueStatus(ctx, p.Bot.ID)
	if status.Depth != 0 {
		t.Fatal("rejected requests were queued")
	}
}

func TestWebhookDisabledBotAcknowledgesWithoutQueue(t *testing.T) {
	ctx := context.Background()
	service, _, _ := newTestService(t)
	service.adapters[ChannelTelegram] = strictAdapter()
	p, err := service.RegisterBot(ctx, RegisterBotInput{Name: "Bot", Channel: ChannelTelegram, Token: "token"})
	if err != nil {
		t.Fatal(err)
	}
	// Use a known secret so the strict test adapter can verify requests.
	if err := service.store.SetSecretHash(ctx, p.Bot.ID, HashSecret(testSecret)); err != nil {
		t.Fatal(err)
	}
	if _, err := service.UpdateBot(ctx, p.Bot.ID, UpdateBotInput{Enabled: boolPtr(false)}); err != nil {
		t.Fatal(err)
	}
	router := webhookRouter(service)
	if rec := postWebhook(router, p.Bot.Slug, `{"update_id":1}`, testSecret); rec.Code != http.StatusOK {
		t.Fatalf("disabled bot got %d", rec.Code)
	}
	status, _ := service.QueueStatus(ctx, p.Bot.ID)
	if status.Depth != 0 {
		t.Fatal("disabled bot queued an update")
	}
}

func TestWebhookQueueFailureReturns503(t *testing.T) {
	ctx := context.Background()
	service, _, _ := newTestService(t)
	service.adapters[ChannelTelegram] = strictAdapter()
	service.queue = failingQueue{Queue: service.queue}
	p, err := service.RegisterBot(ctx, RegisterBotInput{Name: "Bot", Channel: ChannelTelegram, Token: "token"})
	if err != nil {
		t.Fatal(err)
	}
	// Use a known secret so the strict test adapter can verify requests.
	if err := service.store.SetSecretHash(ctx, p.Bot.ID, HashSecret(testSecret)); err != nil {
		t.Fatal(err)
	}
	router := webhookRouter(service)
	if rec := postWebhook(router, p.Bot.Slug, `{"update_id":1}`, testSecret); rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("got %d, want 503", rec.Code)
	}
}

type failingQueue struct{ Queue }

func (f failingQueue) Enqueue(ctx context.Context, item WorkItem) (bool, error) {
	return false, goerror.Keyed(http.StatusServiceUnavailable, goerror.BotQueueUnavailable, nil)
}

func boolPtr(v bool) *bool { return &v }

func TestWebhookUnknownChannelUsesBoundedMetricLabel(t *testing.T) {
	service, _, metrics := newTestService(t)
	router := webhookRouter(service)

	req := httptest.NewRequest(http.MethodPost, "/api/webhook/arbitrary-attacker-label/abcdefghijklmnopqrstuvwx", strings.NewReader(`{}`))
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("got %d, want 404", rec.Code)
	}
	if len(metrics.events) != 1 || metrics.events[0].channel != "unknown" {
		t.Fatalf("expected bounded channel label 'unknown', got %#v", metrics.events)
	}
}

func TestWriteSecureErrorNeverLeaksWrappedCause(t *testing.T) {
	gin.SetMode(gin.TestMode)
	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	c.Request = httptest.NewRequest(http.MethodGet, "/", nil)

	wrapped := goerror.New(errors.New("postgres://admin:supersecret@db:5432"))
	writeSecureError(c, wrapped)
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("got %d, want 500", rec.Code)
	}
	if strings.Contains(rec.Body.String(), "supersecret") {
		t.Fatalf("wrapped internal error leaked: %s", rec.Body.String())
	}
}

type errReader struct{ err error }

func (e errReader) Read([]byte) (int, error) { return 0, e.err }

func TestWebhookDistinguishesPayloadTooLargeFromReadError(t *testing.T) {
	ctx := context.Background()
	service, _, _ := newTestService(t)
	service.adapters[ChannelTelegram] = strictAdapter()
	service.opts.Worker.MaxPayloadBytes = 32
	p, err := service.RegisterBot(ctx, RegisterBotInput{Name: "Bot", Channel: ChannelTelegram, Token: "token"})
	if err != nil {
		t.Fatal(err)
	}
	if err := service.store.SetSecretHash(ctx, p.Bot.ID, HashSecret(testSecret)); err != nil {
		t.Fatal(err)
	}
	router := webhookRouter(service)

	// Oversized payload -> 413
	big := postWebhook(router, p.Bot.Slug, `{"update_id":1,"pad":"`+strings.Repeat("a", 64)+`"}`, testSecret)
	if big.Code != http.StatusRequestEntityTooLarge || !strings.Contains(big.Body.String(), string(goerror.BotPayloadTooLarge)) {
		t.Fatalf("oversized got %d: %s", big.Code, big.Body.String())
	}

	// Read error -> 400
	req := httptest.NewRequest(http.MethodPost, "/api/webhook/telegram/"+p.Bot.Slug, errReader{err: errors.New("broken pipe")})
	req.Header.Set("X-Telegram-Bot-Api-Secret-Token", testSecret)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("read error got %d, want 400: %s", rec.Code, rec.Body.String())
	}

	// Deadline exceeded -> 408
	req2 := httptest.NewRequest(http.MethodPost, "/api/webhook/telegram/"+p.Bot.Slug, errReader{err: context.DeadlineExceeded})
	req2.Header.Set("X-Telegram-Bot-Api-Secret-Token", testSecret)
	rec2 := httptest.NewRecorder()
	router.ServeHTTP(rec2, req2)
	if rec2.Code != http.StatusRequestTimeout {
		t.Fatalf("timeout got %d, want 408: %s", rec2.Code, rec2.Body.String())
	}
}
