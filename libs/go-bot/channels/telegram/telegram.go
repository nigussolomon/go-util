// Package telegram implements the go-bot ChannelAdapter for Telegram webhooks.
// It imports the core package; the core never imports this package, so new
// channels can be added without changing the dispatcher or store.
package telegram

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/nigussolomon/go-util/libs/go-bot"
	goerror "github.com/nigussolomon/go-util/libs/go-error"
)

const (
	defaultAPIBase = "https://api.telegram.org"
	secretHeader   = "X-Telegram-Bot-Api-Secret-Token"
	maxReadBytes   = 1024
)

// Update is the subset of a Telegram update that go-bot needs for routing.
type Update struct {
	UpdateID      int64          `json:"update_id"`
	Message       *Message       `json:"message,omitempty"`
	EditedMessage *Message       `json:"edited_message,omitempty"`
	CallbackQuery *CallbackQuery `json:"callback_query,omitempty"`
}

// Message is a Telegram message.
type Message struct {
	MessageID int64  `json:"message_id"`
	Chat      Chat   `json:"chat"`
	Text      string `json:"text,omitempty"`
	Date      int64  `json:"date,omitempty"`
}

// Chat identifies the source chat.
type Chat struct {
	ID   int64  `json:"id"`
	Type string `json:"type,omitempty"`
}

// CallbackQuery is a Telegram inline-keyboard callback.
type CallbackQuery struct {
	ID      string   `json:"id"`
	Data    string   `json:"data,omitempty"`
	Message *Message `json:"message,omitempty"`
}

// MiniAppIdentity is the verified subset of Telegram Mini App initData.
type MiniAppIdentity struct {
	TelegramUserID string
	Username       string
	FirstName      string
	LastName       string
	AuthDate       time.Time
}

// VerifyMiniAppInitData verifies Telegram WebApp initData against the plaintext
// bot token. It is deliberately exposed from the Telegram channel package, not
// from core go-bot or go-auth.
func VerifyMiniAppInitData(botToken, initData string, ttl time.Duration) (*MiniAppIdentity, error) {
	if botToken == "" || initData == "" || len(initData) > 16<<10 {
		return nil, fmt.Errorf("telegram: invalid Mini App initData")
	}
	values, err := url.ParseQuery(initData)
	if err != nil {
		return nil, fmt.Errorf("telegram: invalid Mini App initData")
	}
	hash := values.Get("hash")
	if hash == "" {
		return nil, fmt.Errorf("telegram: missing initData hash")
	}
	values.Del("hash")
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	parts := make([]string, 0, len(keys))
	for _, key := range keys {
		parts = append(parts, key+"="+values.Get(key))
	}
	authUnix, err := strconv.ParseInt(values.Get("auth_date"), 10, 64)
	if err != nil || authUnix <= 0 {
		return nil, fmt.Errorf("telegram: invalid auth_date")
	}
	authAt := time.Unix(authUnix, 0).UTC()
	now := time.Now().UTC()
	if ttl <= 0 {
		ttl = 5 * time.Minute
	}
	if authAt.After(now.Add(time.Minute)) || authAt.Before(now.Add(-ttl)) {
		return nil, fmt.Errorf("telegram: stale initData")
	}
	var user struct {
		ID        int64  `json:"id"`
		Username  string `json:"username"`
		FirstName string `json:"first_name"`
		LastName  string `json:"last_name"`
	}
	if raw := values.Get("user"); raw == "" {
		return nil, fmt.Errorf("telegram: missing user")
	} else if err := json.Unmarshal([]byte(raw), &user); err != nil || user.ID <= 0 {
		return nil, fmt.Errorf("telegram: invalid user")
	}
	provided, err := hex.DecodeString(hash)
	if err != nil {
		return nil, fmt.Errorf("telegram: invalid hash")
	}
	secretMac := hmac.New(sha256.New, []byte("WebAppData"))
	secretMac.Write([]byte(botToken))
	checkMac := hmac.New(sha256.New, secretMac.Sum(nil))
	checkMac.Write([]byte(strings.Join(parts, "\n")))
	if !hmac.Equal(provided, checkMac.Sum(nil)) {
		return nil, fmt.Errorf("telegram: initData signature mismatch")
	}
	return &MiniAppIdentity{
		TelegramUserID: strconv.FormatInt(user.ID, 10),
		Username:       user.Username,
		FirstName:      user.FirstName,
		LastName:       user.LastName,
		AuthDate:       authAt,
	}, nil
}

// Adapter implements gobot.ChannelAdapter for Telegram.
type Adapter struct {
	client  *http.Client
	apiBase string
}

// Option customizes an Adapter, primarily for tests.
type Option func(*Adapter)

// WithAPIBase overrides the Telegram API base URL. Empty values or URLs without
// an http/https scheme are ignored.
func WithAPIBase(base string) Option {
	return func(a *Adapter) {
		trimmed := strings.TrimRight(strings.TrimSpace(base), "/")
		if trimmed == "" {
			return
		}
		u, err := url.Parse(trimmed)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			return
		}
		a.apiBase = trimmed
	}
}

// WithHTTPClient overrides the HTTP client used for outbound calls. Nil is ignored.
func WithHTTPClient(client *http.Client) Option {
	return func(a *Adapter) {
		if client != nil {
			a.client = client
		}
	}
}

// New constructs the Telegram adapter with a bounded default HTTP client.
func New(opts ...Option) *Adapter {
	a := &Adapter{
		apiBase: defaultAPIBase,
		client: &http.Client{
			Timeout: 10 * time.Second,
			CheckRedirect: func(*http.Request, []*http.Request) error {
				return http.ErrUseLastResponse
			},
		},
	}
	for _, opt := range opts {
		if opt != nil {
			opt(a)
		}
	}
	return a
}

// Name returns the channel this adapter serves.
func (a *Adapter) Name() gobot.Channel { return gobot.ChannelTelegram }

// ParseUpdate decodes a Telegram update and returns its update_id as the
// deduplication identity.
func (a *Adapter) ParseUpdate(raw []byte) (string, any, error) {
	var update Update
	if err := json.Unmarshal(raw, &update); err != nil {
		return "", nil, invalid("telegram update is not valid JSON")
	}
	if update.UpdateID <= 0 {
		return "", nil, invalid("telegram update_id is missing")
	}
	return strconv.FormatInt(update.UpdateID, 10), &update, nil
}

// Verify checks Telegram's per-webhook secret token header in constant time.
func (a *Adapter) Verify(r *http.Request, bot *gobot.Bot, secretHash []byte) error {
	got := r.Header.Get(secretHeader)
	if got == "" || !gobot.SecureEqual(gobot.HashSecret(got), secretHash) {
		return goerror.Keyed(http.StatusUnauthorized, goerror.BotSecretMismatch, nil)
	}
	return nil
}

// Send calls Telegram's sendMessage endpoint. Provider response bodies are
// never returned or logged; only the HTTP status is surfaced.
func (a *Adapter) Send(ctx context.Context, token string, bot *gobot.Bot, msg gobot.OutboundMessage) error {
	payload := map[string]any{"chat_id": msg.ChatID, "text": msg.Text}
	if msg.ParseMode != "" {
		payload["parse_mode"] = msg.ParseMode
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	endpoint := a.apiBase + "/bot" + url.PathEscape(token) + "/sendMessage"
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return goerror.Keyed(http.StatusBadGateway, goerror.BotSendFailed, nil)
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := a.client.Do(req)
	if err != nil {
		return goerror.Keyed(http.StatusBadGateway, goerror.BotSendFailed, nil)
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, maxReadBytes))
	if resp.StatusCode < http.StatusOK || resp.StatusCode >= http.StatusMultipleChoices {
		return goerror.Keyed(http.StatusBadGateway, goerror.BotSendFailed, nil)
	}
	return nil
}

// UpdateOf safely extracts a typed Telegram update from an envelope.
func UpdateOf(envelope *gobot.UpdateEnvelope) (*Update, bool) {
	if envelope == nil || envelope.Channel != gobot.ChannelTelegram {
		return nil, false
	}
	update, ok := envelope.Parsed.(*Update)
	return update, ok
}

func invalid(format string, args ...any) error {
	return goerror.Keyed(http.StatusBadRequest, goerror.ValidationFailed, nil, fmt.Sprintf(format, args...))
}
