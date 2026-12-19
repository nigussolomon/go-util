package gobot

import (
	"context"
	"encoding/json"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
	goaudit "github.com/nigussolomon/go-util/libs/go-audit"
)

// Channel identifies a messaging channel. Only allowlisted channels are
// accepted; the core does not import any channel implementation.
type Channel string

const (
	// ChannelTelegram is the first supported channel.
	ChannelTelegram Channel = "telegram"
)

// knownChannels is the channel allowlist. Adapters may only be registered for
// channels in this set.
var knownChannels = map[Channel]struct{}{
	ChannelTelegram: {},
}

// ValidChannel reports whether c is an allowlisted channel.
func ValidChannel(c Channel) bool {
	_, ok := knownChannels[c]
	return ok
}

// Bot is the public bot record. Credential fields are deliberately absent: the
// Telegram token is encrypted at rest and the webhook secret is stored as a
// hash, and neither is ever serialized to an API response.
type Bot struct {
	ID        string          `json:"id"`
	Channel   Channel         `json:"channel"`
	Name      string          `json:"name"`
	Slug      string          `json:"slug"`
	Metadata  json.RawMessage `json:"metadata,omitempty"`
	Enabled   bool            `json:"enabled"`
	CreatedAt time.Time       `json:"createdAt"`
	UpdatedAt time.Time       `json:"updatedAt"`
}

// RegisterBotInput is the write-only registration payload.
type RegisterBotInput struct {
	Name     string
	Channel  Channel
	Token    string // plaintext until the service encrypts it
	Metadata json.RawMessage
}

// UpdateBotInput is the mutable subset of a bot record.
type UpdateBotInput struct {
	Name     *string
	Metadata *json.RawMessage
	Enabled  *bool
}

// Provisioning is returned exactly once, at create or secret rotation. The
// plaintext secret is never persisted and cannot be recovered later.
type Provisioning struct {
	Bot         *Bot
	WebhookPath string
	WebhookURL  string
	SecretToken string
}

// UpdateEnvelope carries an inbound update to the application Handler. Parsed
// holds the channel-specific typed value; use telegram.UpdateOf for Telegram.
type UpdateEnvelope struct {
	Channel Channel
	ID      string
	Raw     []byte
	Parsed  any
}

// Handler is application-owned business logic. It must honor ctx cancellation
// and must not retain the bot token or assume a single application instance.
type Handler func(ctx context.Context, bot *Bot, update *UpdateEnvelope) error

// OutboundMessage is the minimal channel-neutral message shape used by Send.
type OutboundMessage struct {
	ChatID    string
	Text      string
	ParseMode string
}

// ChannelAdapter is the boundary between the core and a channel implementation.
type ChannelAdapter interface {
	Name() Channel
	ParseUpdate(raw []byte) (updateID string, parsed any, err error)
	Verify(r *http.Request, bot *Bot, secretHash []byte) error
	Send(ctx context.Context, token string, bot *Bot, msg OutboundMessage) error
}

// TokenCipher protects bot tokens at rest. Implementations bind ciphertext to
// botID as associated data so a row cannot be swapped between bots.
type TokenCipher interface {
	Encrypt(ctx context.Context, botID string, plaintext []byte) ([]byte, error)
	Decrypt(ctx context.Context, botID string, ciphertext []byte) ([]byte, error)
}

// Authorizer gates management routes. It mirrors go-pipe's seam; go-bot is
// stricter and denies access when a permission string is empty.
type Authorizer interface {
	Require(permission string) gin.HandlerFunc
}

// AuditQuery filters action-only audit records for a bot.
type AuditQuery struct {
	Entity string // "bot:<name>"
	Limit  int
}

// AuditReader is optional. go-audit is write-only, so the audit endpoint
// returns 501 when no reader is configured.
type AuditReader interface {
	Read(ctx context.Context, q AuditQuery) ([]goaudit.Record, error)
}

// BotQuery filters and paginates bot listings.
type BotQuery struct {
	Limit   int
	Offset  int
	Channel Channel
	Enabled *bool
}

// ListResult is a paginated result with a total count.
type ListResult[T any] struct {
	Items []T
	Total int64
}

// UpdateQuery filters and paginates queued updates.
type UpdateQuery struct {
	Status string
	Limit  int
	Offset int
}
