package gobot

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/glebarez/sqlite"
	goerror "github.com/nigussolomon/go-util/libs/go-error"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

type stubAdapter struct {
	tokens   []string
	messages []OutboundMessage
	verify   func(*http.Request, *Bot, []byte) error
	parse    func([]byte) (string, any, error)
	sendErr  error
}

type metricEvent struct {
	operation string
	outcome   string
	channel   string
}

type captureMetrics struct {
	events []metricEvent
}

func (m *captureMetrics) Observe(operation, outcome, channel string) {
	m.events = append(m.events, metricEvent{operation, outcome, channel})
}

func (s *stubAdapter) Name() Channel { return ChannelTelegram }
func (s *stubAdapter) ParseUpdate(raw []byte) (string, any, error) {
	if s.parse != nil {
		return s.parse(raw)
	}
	return "", nil, nil
}
func (s *stubAdapter) Verify(r *http.Request, bot *Bot, secretHash []byte) error {
	if s.verify != nil {
		return s.verify(r, bot, secretHash)
	}
	return nil
}
func (s *stubAdapter) Send(ctx context.Context, token string, bot *Bot, msg OutboundMessage) error {
	if s.sendErr != nil {
		return s.sendErr
	}
	s.tokens = append(s.tokens, token)
	s.messages = append(s.messages, msg)
	return nil
}

func newTestService(t *testing.T) (*Service, *stubAdapter, *captureMetrics) {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(t.TempDir()+"/bot.db"), &gorm.Config{
		Logger: logger.Default.LogMode(logger.Silent),
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := Migrate(db); err != nil {
		t.Fatal(err)
	}
	cipher, err := NewAESGCMCipher([]byte("0123456789abcdef0123456789abcdef"))
	if err != nil {
		t.Fatal(err)
	}
	adapter := &stubAdapter{}
	metrics := &captureMetrics{}
	service, err := New(Options{
		DB:             db,
		Cipher:         cipher,
		Handler:        func(ctx context.Context, bot *Bot, update *UpdateEnvelope) error { return nil },
		Adapters:       map[Channel]ChannelAdapter{ChannelTelegram: adapter},
		WebhookBaseURL: "https://example.com/api/",
		Metrics:        metrics,
		Logger:         slog.New(slog.NewTextHandler(io.Discard, nil)),
	})
	if err != nil {
		t.Fatal(err)
	}
	return service, adapter, metrics
}

func TestRegisterBotAndProvisioning(t *testing.T) {
	ctx := context.Background()
	service, _, _ := newTestService(t)

	p, err := service.RegisterBot(ctx, RegisterBotInput{
		Name:     "Support",
		Channel:  ChannelTelegram,
		Token:    "123456:telegram-token",
		Metadata: json.RawMessage(`{"team":"support"}`),
	})
	if err != nil {
		t.Fatal(err)
	}
	if !ValidSlug(p.Bot.Slug) {
		t.Fatalf("invalid slug %q", p.Bot.Slug)
	}
	if p.SecretToken == "" {
		t.Fatal("secret not returned")
	}
	wantPath := "/webhook/telegram/" + p.Bot.Slug
	if p.WebhookPath != wantPath || p.WebhookURL != "https://example.com/api"+wantPath {
		t.Fatalf("unexpected webhook details: %#v", p)
	}
	stored, err := service.GetBot(ctx, p.Bot.ID)
	if err != nil {
		t.Fatal(err)
	}
	if string(stored.Metadata) != `{"team":"support"}` || stored.Name != "Support" || !stored.Enabled {
		t.Fatalf("unexpected stored bot %#v", stored)
	}
	ct, err := service.store.TokenCipherText(ctx, p.Bot.ID)
	if err != nil || strings.Contains(string(ct), "telegram-token") {
		t.Fatal("token was not encrypted at rest")
	}
	hash, err := service.store.SecretHash(ctx, p.Bot.ID)
	if err != nil || string(hash) == p.SecretToken {
		t.Fatal("secret was not hashed at rest")
	}

	listed, err := service.ListBots(ctx, BotQuery{Limit: 10})
	if err != nil || listed.Total != 1 || len(listed.Items) != 1 {
		t.Fatalf("ListBots failed: %#v %v", listed, err)
	}
	updated, err := service.UpdateBot(ctx, p.Bot.ID, UpdateBotInput{
		Name:    ptr("Renamed"),
		Enabled: ptr(false),
	})
	if err != nil || updated.Name != "Renamed" || updated.Enabled {
		t.Fatalf("UpdateBot failed: %#v %v", updated, err)
	}
	rotated, err := service.RotateSecret(ctx, p.Bot.ID)
	if err != nil || rotated.SecretToken == p.SecretToken || rotated.SecretToken == "" {
		t.Fatalf("RotateSecret failed: %#v %v", rotated, err)
	}
	newHash, _ := service.store.SecretHash(ctx, p.Bot.ID)
	if string(newHash) == string(hash) {
		t.Fatal("RotateSecret did not change the stored hash")
	}
	if err := service.DeleteBot(ctx, p.Bot.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := service.GetBot(ctx, p.Bot.ID); err == nil {
		t.Fatal("deleted bot still resolves")
	}
}

func TestServiceValidation(t *testing.T) {
	ctx := context.Background()
	service, _, _ := newTestService(t)
	valid := RegisterBotInput{Name: "Bot", Channel: ChannelTelegram, Token: "token"}
	cases := []RegisterBotInput{
		{},
		{Name: " ", Channel: ChannelTelegram, Token: "token"},
		{Name: "Bot", Channel: "unknown", Token: "token"},
		{Name: "Bot", Channel: ChannelTelegram, Token: ""},
		{Name: "Bot", Channel: ChannelTelegram, Token: "token", Metadata: json.RawMessage(`{bad`)},
	}
	for _, in := range cases {
		if _, err := service.RegisterBot(ctx, in); err == nil {
			t.Fatalf("accepted invalid input %#v", in)
		}
	}
	big := valid
	big.Metadata = json.RawMessage(strings.Repeat("x", int(service.opts.MaxMetadataBytes)+1))
	if _, err := service.RegisterBot(ctx, big); err == nil {
		t.Fatal("oversized metadata accepted")
	}
	if _, err := service.GetBot(ctx, " "); err == nil {
		t.Fatal("empty id accepted")
	}
}

func TestSendDecryptsTokenAndHonorsDisabled(t *testing.T) {
	ctx := context.Background()
	service, adapter, metrics := newTestService(t)
	p, err := service.RegisterBot(ctx, RegisterBotInput{Name: "Bot", Channel: ChannelTelegram, Token: "secret-token"})
	if err != nil {
		t.Fatal(err)
	}
	msg := OutboundMessage{ChatID: "42", Text: "hello"}
	if err := service.Send(ctx, p.Bot.Slug, msg); err != nil {
		t.Fatal(err)
	}
	if len(adapter.tokens) != 1 || adapter.tokens[0] != "secret-token" {
		t.Fatalf("adapter received wrong token: %#v", adapter.tokens)
	}
	if adapter.messages[0] != msg {
		t.Fatalf("adapter received wrong message: %#v", adapter.messages)
	}
	if len(metrics.events) == 0 || metrics.events[len(metrics.events)-1] != (metricEvent{"send", "sent", "telegram"}) {
		t.Fatalf("expected send/sent metric, got %#v", metrics.events)
	}
	adapter.sendErr = errors.New("boom")
	if err := service.Send(ctx, p.Bot.Slug, msg); err == nil {
		t.Fatal("adapter error ignored")
	}
	if metrics.events[len(metrics.events)-1] != (metricEvent{"send", "failed", "telegram"}) {
		t.Fatalf("expected send/failed metric, got %#v", metrics.events)
	}
	adapter.sendErr = nil
	if err := service.Send(ctx, "bad-slug", msg); err == nil {
		t.Fatal("invalid slug accepted")
	}
	if _, err := service.UpdateBot(ctx, p.Bot.ID, UpdateBotInput{Enabled: ptr(false)}); err != nil {
		t.Fatal(err)
	}
	err = service.Send(ctx, p.Bot.Slug, msg)
	appErr, ok := goerror.As(err)
	if !ok || appErr.StatusCode != http.StatusConflict || appErr.Key != goerror.BotDisabled {
		t.Fatalf("disabled bot got %v, want 409 BotDisabled", err)
	}
}

func TestNewFailsFast(t *testing.T) {
	cipher, _ := NewAESGCMCipher(make([]byte, 32))
	handler := func(context.Context, *Bot, *UpdateEnvelope) error { return nil }
	adapters := map[Channel]ChannelAdapter{ChannelTelegram: &stubAdapter{}}
	db, err := gorm.Open(sqlite.Open(t.TempDir()+"/bot.db"), &gorm.Config{
		Logger: logger.Default.LogMode(logger.Silent),
	})
	if err != nil {
		t.Fatal(err)
	}
	cases := []Options{
		{Cipher: cipher, Handler: handler, Adapters: adapters},
		{DB: db, Handler: handler, Adapters: adapters},
		{DB: db, Cipher: cipher, Adapters: adapters},
		{DB: db, Cipher: cipher, Handler: handler},
		{DB: db, Cipher: cipher, Handler: handler, Adapters: map[Channel]ChannelAdapter{"unknown": &stubAdapter{}}},
		{DB: db, Cipher: cipher, Handler: handler, Adapters: adapters, Worker: &WorkerOptions{PoolSize: 0}},
		{DB: db, Cipher: cipher, Handler: handler, Adapters: adapters, MaxMetadataBytes: -1},
	}
	for i, opts := range cases {
		if _, err := New(opts); err == nil {
			t.Fatalf("case %d: invalid options accepted", i)
		}
	}
	if _, err := New(Options{
		DB: db, Cipher: cipher, Handler: handler, Adapters: adapters,
		Worker: &WorkerOptions{PoolSize: 1, BatchSize: 1, LeaseTTL: 1},
	}); err == nil {
		t.Fatal("invalid worker bounds accepted")
	}

	callerCtrl := &ControllerOptions{}
	if _, err := New(Options{
		DB: db, Cipher: cipher, Handler: handler, Adapters: adapters,
		Controller: callerCtrl,
	}); err != nil {
		t.Fatal(err)
	}
	if callerCtrl.Path != "" || callerCtrl.WebUIPath != "" || callerCtrl.RateLimitPerMin != 0 {
		t.Fatalf("New mutated caller ControllerOptions: %#v", callerCtrl)
	}
}

func TestServicePurge(t *testing.T) {
	ctx := context.Background()
	service, _, _ := newTestService(t)
	purged, err := service.Purge(ctx, time.Hour)
	if err != nil || purged != 0 {
		t.Fatalf("unexpected purge result: %d %v", purged, err)
	}
}

func ptr[T any](v T) *T { return &v }
