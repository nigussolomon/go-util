package telegram

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/nigussolomon/go-util/libs/go-bot"
	goerror "github.com/nigussolomon/go-util/libs/go-error"
)

func TestParseUpdate(t *testing.T) {
	adapter := New()
	raw := []byte(`{"update_id":42,"message":{"message_id":7,"chat":{"id":99},"text":"hi"}}`)
	id, parsed, err := adapter.ParseUpdate(raw)
	if err != nil {
		t.Fatal(err)
	}
	if id != "42" {
		t.Fatalf("got update id %q", id)
	}
	update, ok := parsed.(*Update)
	if !ok || update.Message == nil || update.Message.Text != "hi" {
		t.Fatalf("unexpected parsed value %#v", parsed)
	}
	envelope := &gobot.UpdateEnvelope{Channel: gobot.ChannelTelegram, ID: id, Parsed: parsed}
	got, ok := UpdateOf(envelope)
	if !ok || got.UpdateID != 42 {
		t.Fatal("UpdateOf failed")
	}
	if _, ok := UpdateOf(&gobot.UpdateEnvelope{Channel: "other", Parsed: parsed}); ok {
		t.Fatal("UpdateOf accepted another channel")
	}
}

func TestParseUpdateRejectsMalformedInput(t *testing.T) {
	adapter := New()
	for _, raw := range []string{"", "not-json", `{}`, `{"update_id":0}`} {
		if _, _, err := adapter.ParseUpdate([]byte(raw)); err == nil {
			t.Fatalf("accepted malformed update %q", raw)
		}
	}
}

func TestVerifySecretToken(t *testing.T) {
	adapter := New()
	hash := gobot.HashSecret("correct-secret")
	bot := &gobot.Bot{ID: "b", Channel: gobot.ChannelTelegram, Enabled: true}

	req := httptest.NewRequest(http.MethodPost, "/webhook/telegram/slug", nil)
	if err := adapter.Verify(req, bot, hash); err == nil {
		t.Fatal("missing secret accepted")
	}
	req.Header.Set(secretHeader, "wrong")
	if err := adapter.Verify(req, bot, hash); err == nil {
		t.Fatal("wrong secret accepted")
	}
	req.Header.Set(secretHeader, "correct-secret")
	if err := adapter.Verify(req, bot, hash); err != nil {
		t.Fatalf("correct secret rejected: %v", err)
	}
}

func TestSend(t *testing.T) {
	var gotPath string
	var gotBody map[string]any
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		body, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(body, &gotBody)
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	adapter := New(WithAPIBase(server.URL), WithHTTPClient(&http.Client{Timeout: time.Second}))
	err := adapter.Send(context.Background(), "token:abc", &gobot.Bot{ID: "b"},
		gobot.OutboundMessage{ChatID: "123", Text: "hello"})
	if err != nil {
		t.Fatal(err)
	}
	if gotPath != "/bottoken:abc/sendMessage" {
		t.Fatalf("unexpected path %q", gotPath)
	}
	if gotBody["chat_id"] != "123" || gotBody["text"] != "hello" {
		t.Fatalf("unexpected body %#v", gotBody)
	}
}

func TestSendRejectsProviderError(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write([]byte("secret provider details"))
	}))
	defer server.Close()

	adapter := New(WithAPIBase(server.URL))
	err := adapter.Send(context.Background(), "token", &gobot.Bot{ID: "b"},
		gobot.OutboundMessage{ChatID: "1", Text: "x"})
	if err == nil {
		t.Fatal("provider error ignored")
	}
	if strings.Contains(err.Error(), "secret provider details") {
		t.Fatal("provider body leaked into error")
	}
}

type failingRoundTripper struct{}

func (failingRoundTripper) RoundTrip(*http.Request) (*http.Response, error) {
	return nil, errors.New("dial tcp: connection refused")
}

func TestSendDoesNotLeakTokenOnTransportError(t *testing.T) {
	const secretToken = "999999:SUPER_SECRET_BOT_TOKEN"
	adapter := New(
		WithAPIBase("https://api.telegram.org/"),
		WithHTTPClient(&http.Client{Transport: failingRoundTripper{}}),
	)
	err := adapter.Send(context.Background(), secretToken, &gobot.Bot{ID: "b"},
		gobot.OutboundMessage{ChatID: "1", Text: "hi"})
	if err == nil {
		t.Fatal("expected transport error")
	}
	if strings.Contains(err.Error(), secretToken) {
		t.Fatalf("bot token leaked in error: %v", err)
	}
	appErr, ok := goerror.As(err)
	if !ok || appErr.StatusCode != http.StatusBadGateway || appErr.Key != goerror.BotSendFailed {
		t.Fatalf("unexpected error mapping: %#v", err)
	}
}

func TestSendDoesNotFollowRedirects(t *testing.T) {
	var targetHits int32
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&targetHits, 1)
		w.WriteHeader(http.StatusOK)
	}))
	defer target.Close()

	redirector := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, target.URL+"/steal", http.StatusFound)
	}))
	defer redirector.Close()

	adapter := New(WithAPIBase(redirector.URL + "/"))
	err := adapter.Send(context.Background(), "token:abc", &gobot.Bot{ID: "b"},
		gobot.OutboundMessage{ChatID: "1", Text: "hi"})
	if err == nil {
		t.Fatal("expected redirect to fail")
	}
	if atomic.LoadInt32(&targetHits) != 0 {
		t.Fatal("redirect target was followed")
	}
}

func TestOptionsGuards(t *testing.T) {
	adapter := New(
		WithHTTPClient(nil),
		WithAPIBase(""),
		WithAPIBase("ftp://invalid.example.com"),
		WithAPIBase("not-a-url"),
	)
	if adapter.client == nil {
		t.Fatal("nil client overwrote default")
	}
	if adapter.apiBase != defaultAPIBase {
		t.Fatalf("invalid apiBase overwrote default: %q", adapter.apiBase)
	}
	adapter2 := New(WithAPIBase("https://proxy.example.com///"))
	if adapter2.apiBase != "https://proxy.example.com" {
		t.Fatalf("trailing slash not trimmed: %q", adapter2.apiBase)
	}
}
