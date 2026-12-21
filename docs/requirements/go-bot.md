# go-bot — Requirements

## Purpose

`go-bot` is a multi-bot webhook hub. It stores bot registrations (name, channel,
routing slug, encrypted credentials, metadata), resolves an inbound channel
webhook to exactly one bot, durably queues the update, and dispatches it to
application-owned business logic. The first channel is Telegram; the core must
not import a channel package so more channels can be added later. The library
also provides go-auth-guarded management/ops routes and an embedded React ops UI.

## Dependencies

- `github.com/gin-gonic/gin` — webhook, management, and UI routes
- `gorm.io/gorm` — `bots` and `bot_updates` tables via the default `Store`/`Queue`
- `github.com/nigussolomon/go-util/libs/go-error` (**required**) — envelope and stable error keys
- `github.com/nigussolomon/go-util/libs/go-auth` (**required for management routes**) — `Authorizer` bridge
- `github.com/nigussolomon/go-util/libs/go-audit` (**required**) — request metrics, action audit, optional `AuditReader`
- Standard library only for Telegram I/O (`net/http`, `encoding/json`, `crypto/*`); no third-party Telegram SDK

## Configuration surface

```go
type Options struct {
    DB               *gorm.DB                   // required
    Cipher           TokenCipher                // required; AES-GCM default provided
    Handler          Handler                    // required
    Adapters         map[Channel]ChannelAdapter // required; core never imports a channel package
    Queue            Queue                      // default: GORM queue on bot_updates
    Metrics          Metrics                    // default: bounded slog events (see note)
    Worker           *WorkerOptions             // defaults documented below
    WebhookBaseURL   string                     // optional: renders full webhook URLs only; never calls setWebhook
    MaxMetadataBytes int64                     // default 64KiB
    Controller       *ControllerOptions        // management routes + RBAC
    AuditReader      AuditReader               // optional; audit endpoint returns 501 when nil
    Logger           *slog.Logger
}

type WorkerOptions struct {
    PoolSize        int           // default 4; 1..64
    BatchSize       int           // default 32; 1..256
    PollInterval    time.Duration // default 500ms; >= 100ms
    LeaseTTL        time.Duration // default 30s; >= 5s
    MaxAttempts     int           // default 5; 1..20
    BaseBackoff     time.Duration // default 1s
    MaxBackoff      time.Duration // default 5m
    MaxPayloadBytes int64         // default 256KiB
    ShutdownGrace   time.Duration // default 10s
}

type ControllerOptions struct {
    Path            string          // default "bots"
    WebUIPath       string          // default "bots/ui"
    Permissions     BotPermissions  // read/write/delete/ops/audit/send
    Authorizer      Authorizer      // default: go-auth bridge; fail closed when unset
    SendAllowlist   []string        // operator chat IDs permitted for test sends; empty disables Send endpoint
    RateLimitPerMin int             // default 20 for test sends
}
```

| Option | Type | Default | Required when |
|---|---|---|---|
| `db` | `*gorm.DB` | — | always |
| `cipher` | `TokenCipher` | AES-GCM, key from app | always; construction fails without a usable key |
| `handler` | `Handler` | — | always |
| `adapters` | map | none; `New` fails fast when empty | always; supply `telegram.New()` for v1 |
| `queue` | `Queue` | GORM queue on `bot_updates` | alternative durable backends |
| `metrics` | `Metrics` | bounded slog events | go-audit request metrics still come from host middleware |
| `webhookBaseURL` | string | empty | operator wants full URLs printed by the API/UI |
| `maxMetadataBytes` | `int64` | 64KiB | always; larger values rejected on write |
| `controller.authorizer` | `Authorizer` | go-auth bridge | management routes mounted |
| `controller.sendAllowlist` | `[]string` | empty (Send disabled) | test-send endpoint enabled |
| `auditReader` | `AuditReader` | nil | audit tab must return records instead of 501 |

Construction fails fast on missing DB, missing/invalid cipher key, unknown configured channel, or invalid option bounds.

## Public API

```go
func New(Options) (*Service, error)
func (s *Service) Migrate(db *gorm.DB) error

func (s *Service) RegisterWebhookRoutes(rg *gin.RouterGroup)
func (s *Service) RegisterManagementRoutes(rg *gin.RouterGroup)
func (s *Service) MountWebUI(rg *gin.RouterGroup, opts ...WebUIOptions)

func (s *Service) RegisterBot(ctx context.Context, in RegisterBotInput) (*Provisioning, error)
func (s *Service) ListBots(ctx context.Context, q BotQuery) (ListResult[Bot], error)
func (s *Service) GetBot(ctx context.Context, id string) (*Bot, error)
func (s *Service) UpdateBot(ctx context.Context, id string, in UpdateBotInput) (*Bot, error)
func (s *Service) DeleteBot(ctx context.Context, id string) error
func (s *Service) RotateSecret(ctx context.Context, id string) (*Provisioning, error)
func (s *Service) Send(ctx context.Context, slug string, msg OutboundMessage) error

func (s *Service) QueueStatus(ctx context.Context, id string) (*QueueStatus, error)
func (s *Service) ListUpdates(ctx context.Context, id string, q UpdateQuery) (ListResult[UpdateItem], error)
func (s *Service) RetryUpdate(ctx context.Context, id, updateID string) error
func (s *Service) DiscardUpdate(ctx context.Context, id, updateID string) error
```

```go
type Channel string
const ChannelTelegram Channel = "telegram"

type Bot struct {
    ID           string
    Channel      Channel
    Name         string
    Slug         string          // routing key, unique per channel
    Metadata     json.RawMessage // capped; validated on write
    Enabled      bool
    CreatedAt    time.Time
    UpdatedAt    time.Time
    // Token and secret hash are deliberately absent from the public struct.
}

type RegisterBotInput struct {
    Name     string
    Channel  Channel
    Token    string          // plaintext in, encrypted at rest, never returned
    Metadata json.RawMessage
}

type Provisioning struct {
    Bot         *Bot
    WebhookPath string // /webhook/<channel>/<slug>
    WebhookURL  string // populated only when WebhookBaseURL is configured
    SecretToken string // plaintext, shown ONCE
}

type UpdateEnvelope struct {
    Channel Channel
    ID      string // channel update id, e.g. Telegram update_id
    Raw     []byte
    Parsed  any    // *telegram.Update for Telegram; apps use telegram.UpdateOf
}

type Handler func(ctx context.Context, bot *Bot, update *UpdateEnvelope) error
```

Seams: `Store`, `Queue`, `TokenCipher`, `ChannelAdapter`, `Handler`, `Authorizer`, `AuditReader`, `Metrics`.

`Metrics.Observe(operation, outcome, channel)` records the domain counters below
with bounded labels. go-audit's own middleware continues to emit request metrics;
go-audit has no generic counter API, so domain counters use this seam (the
default implementation emits structured logs) until such an API exists.

```go
type TokenCipher interface {
    Encrypt(ctx context.Context, botID string, plaintext []byte) ([]byte, error)
    Decrypt(ctx context.Context, botID string, ciphertext []byte) ([]byte, error)
}

type Store interface {
    Create(ctx context.Context, bot *Bot, token []byte, secretHash []byte) error
    Get(ctx context.Context, id string) (*Bot, error)
    GetByRoute(ctx context.Context, channel Channel, slug string) (*Bot, error)
    List(ctx context.Context, q BotQuery) ([]Bot, int64, error)
    Update(ctx context.Context, bot *Bot) error
    Delete(ctx context.Context, id string) error
    TokenCipherText(ctx context.Context, id string) ([]byte, error)
    SecretHash(ctx context.Context, id string) ([]byte, error)
    SetSecretHash(ctx context.Context, id string, hash []byte) error
}

type Queue interface {
    Enqueue(ctx context.Context, item WorkItem) error // idempotent by (BotID, UpdateID)
    Claim(ctx context.Context, limit int, lease time.Duration, workerID string) ([]WorkItem, error)
    Ack(ctx context.Context, id string) error
    Requeue(ctx context.Context, id string, delay time.Duration, attempts int, safeError string) error
    Fail(ctx context.Context, id string, safeError string) error
    Status(ctx context.Context, botID string) (*QueueStatus, error)
    List(ctx context.Context, botID string, q UpdateQuery) ([]UpdateItem, int64, error)
    Retry(ctx context.Context, botID, updateID string) error
    Discard(ctx context.Context, botID, updateID string) error
}

type ChannelAdapter interface {
    Name() Channel
    ParseUpdate(raw []byte) (updateID string, parsed any, err error)
    Verify(r *http.Request, bot *Bot, secretHash []byte) error
    Send(ctx context.Context, token string, bot *Bot, msg OutboundMessage) error
}

// Mirrors go-pipe's seam; go-bot is stricter: an empty permission denies access.
type Authorizer interface {
    Require(permission string) gin.HandlerFunc
}

type AuditQuery struct {
    Entity string // "bot:<name>"
    Limit  int
}

type AuditReader interface {
    Read(ctx context.Context, q AuditQuery) ([]goaudit.Record, error)
}

type Metrics interface {
    Observe(operation, outcome, channel string)
}
```

## Endpoints

Auth column names a `go-auth` permission; webhook verification is by secret token, not a session.

| Method | Endpoint | Auth | Description |
|---|---|---|---|
| POST | `/webhook/:channel/:slug` | secret token | Resolve bot, verify, enqueue, return 200 |
| POST | `/bots` | `bots:write` | Create bot; returns one-time secret + webhook URL |
| GET | `/bots` | `bots:read` | List bots, paginated |
| GET | `/bots/:id` | `bots:read` | Bot detail (never token/secret) |
| PATCH | `/bots/:id` | `bots:write` | Update name/metadata/enabled |
| DELETE | `/bots/:id` | `bots:delete` | Delete bot and its queued updates |
| POST | `/bots/:id/rotate-secret` | `bots:write` | New secret; old one stops working immediately |
| GET | `/bots/:id/queue` | `bots:ops` | Status counts, depth, oldest age |
| GET | `/bots/:id/updates` | `bots:ops` | Recent queue items, paginated/redacted |
| POST | `/bots/:id/updates/:updateID/retry` | `bots:ops` | Requeue a failed/dead-letter item |
| POST | `/bots/:id/updates/:updateID/discard` | `bots:ops` | Terminally discard an item |
| GET | `/bots/:id/audit` | `bots:audit` | Audit records; **501 when `AuditReader` is nil** |
| POST | `/bots/:id/send` | `bots:send` | Test send to an allowlisted chat ID |
| GET | `/bots/ui/*path` | UI session | Embedded SPA (assets + SPA fallback) |

Login/session endpoints belong to the host's `go-auth`, not to `go-bot`.

## Behavior & semantics

- **Identity:** slug is generated with `crypto/rand` (24 URL-safe chars), globally
  unique per channel, validated against `^[A-Za-z0-9_-]{24}$` on every lookup.
  Name is display-only and never used for routing.
- **Secrets:** the Telegram token is encrypted at rest with AES-GCM, with the bot
  ID as associated data; it is only decrypted for outbound calls. The webhook
  secret is 32 random bytes base64url-encoded, stored as SHA-256, and verified by
  hashing the request header and comparing in constant time. Plaintext secret is
  returned exactly once at create/rotate; afterwards only a hash exists.
- **Ack path:** resolve channel+slug → fail closed on unknown channel or
  malformed slug (404) → verify secret → enforce payload limit → extract
  `update_id` → durable enqueue → 200. Duplicate `(botID, updateID)` is a
  successful no-op. A known-but-disabled bot is logged and returns 200 so
  Telegram does not retry forever; an unknown slug fails closed with 404.
- **Worker:** `SELECT ... FOR UPDATE SKIP LOCKED` leases in the GORM queue;
  bounded pool and batch; handler invoked with a channel envelope; panic is
  recovered and recorded as a failure. Retryable (5xx/network/timeout) vs
  permanent (4xx) classification, exponential backoff with jitter, max attempts,
  then dead-letter. Cancellation and graceful shutdown stop claiming and let
  in-flight leases expire or be completed.
- **Outbound:** `Send` calls the channel adapter directly with a context timeout,
  requires `bots:send`, restricts recipients to `SendAllowlist`, rate-limits, and
  never places tokens or provider bodies in errors/logs/audit.
- **Audit:** action-only records (`bot.create`, `bot.update`, `bot.delete`,
  `bot.rotate`, `bot.send`, `bot.retry`, `bot.discard`) with entity `bot:<name>`,
  no payloads, no secrets. The audit tab uses an injected `AuditReader`; when it
  is absent the endpoint returns 501 and the UI renders an explicit unavailable
  state.
- **Metrics (go-audit):** `bot.webhook.received`, `bot.webhook.rejected`,
  `bot.update.enqueued`, `bot.update.duplicate`, `bot.update.processed`,
  `bot.update.failed`, `bot.update.retried`, `bot.update.deadletter`,
  `bot.queue.depth`, `bot.send.sent`, `bot.send.failed`. Labels are limited to
  `channel`, `outcome`, `operation` — never slug, bot name, chat ID, URL, body.
- **Channel expansion:** the core depends only on `ChannelAdapter`. A new channel
  adds a subpackage plus an entry in `Adapters`; no dispatcher or store change.
- **Embedded UI:** purposely uses go-pipe-style Bearer auth with a token in
  `localStorage`. This is a **documented exception** to the repo's httpOnly
  rule; mitigations are short-lived tokens, clear-on-401, no token in URLs or
  logs, and a restrictive CSP. It must be called out in the README and review
  checklist.

## Data model

```text
bots
  id            text primary key
  channel       text not null            -- allowlisted enum
  name          text not null
  slug          text not null            -- unique(channel, slug)
  token_cipher  bytea not null
  secret_hash   bytea not null
  metadata      jsonb                    -- capped on write
  enabled       boolean not null
  created_at    timestamptz
  updated_at    timestamptz

bot_updates
  id            text primary key
  bot_id        text not null            -- delete removes rows transactionally
  update_id     text not null            -- unique(bot_id, update_id): dedup
  channel       text not null
  payload       jsonb not null           -- redacted in UI; capped on ingest
  status        text not null            -- pending|processing|done|failed
  attempts      int not null
  lease_owner   text
  lease_until   timestamptz
  available_at  timestamptz
  last_error    text                     -- safe category only
  created_at    timestamptz
  finished_at   timestamptz
  index (status, available_at)
```

No tenant columns: the registry is single-tenant/global by decision.

## Error keys

`go-error` owns the stable vocabulary. `go-bot` adds library-specific keys there
rather than defining its own error type, and reuses `NotFound`,
`ValidationFailed`, `AuthPermissionDenied`, `DBDuplicateEntry`, and
`DBQueryFailed` where they fit.

Proposed additions: `BotNotFound`, `BotDisabled`, `BotSlugConflict`,
`BotSecretMismatch`, `BotInvalidChannel`, `BotQueueUnavailable`,
`BotUpdateNotFound`, `BotInvalidTransition`, `BotPayloadTooLarge`,
`BotSendFailed`, `BotRateLimited`, `BotAuditUnavailable`.

## Testing

- Unit: slug/secret generation, constant-time verification, cipher round-trip and
  tamper detection, adapter parse/verify/send, option validation.
- Integration (Postgres): store uniqueness, concurrent queue claim has one
  winner, lease expiry recovery, retry/dead-letter transitions, cascade delete.
- Black-box (`e2e`, build-tagged `bot`): webhook happy path, missing/wrong secret,
  duplicate delivery, unknown slug, disabled bot, oversize payload, RBAC matrix,
  one-time secret, rotate invalidation, cross-bot isolation, send allowlist,
  audit 501.
- UI: `webui_test.go` mount/asset/SPA-fallback/traversal; `bot-ui-check`; UI
  typecheck and build.

## Acceptance criteria

- Bots can be registered and routed by slug across multiple simultaneous bots.
- Duplicate Telegram deliveries execute the handler once.
- An update is never acknowledged before it is durably queued.
- Tokens and secrets never appear in responses, logs, audit, or UI after creation.
- Management routes fail closed without the right go-auth permission.
- The queue and worker are safe with multiple app instances against Postgres.
- `make check`, `make bot-ui-check`, `make swagger-check`, `make gen-check`, and
  `make e2e-bot` pass.

## Telegram Mini App identity

Telegram bot credentials remain owned by `go-bot` and are never duplicated in
`go-auth` configuration or environment variables. A composition seam allows
`go-auth` to verify Telegram Mini App `initData` through the enabled bot registry.

- `go-bot` resolves an enabled Telegram bot and decrypts its bot token.
- The Telegram channel package verifies Telegram `initData` HMAC and freshness.
- `go-auth` stores the numeric Telegram user identity as a linked account and
  issues normal application sessions.
- Raw `initData`, bot usernames, and plaintext bot tokens are not persisted.
- Multiple enabled bots require an explicit bot ID; a single bot may be auto-selected.

## Out of scope

- Calling Telegram `setWebhook` automatically; the operator configures the URL
  and secret copied from create/rotate.
- Multi-tenancy, tenant-scoped bots, and per-tenant quotas.
- Additional channels in v1 (Discord, Slack, WhatsApp).
- Redis/SQS queue as the default; external backends may implement `Queue` later.
- Exactly-once claims for outbound delivery.
- A typed schema for `metadata`; it is capped opaque JSON in v1.
- Key-ID/rotation infrastructure for the cipher; the app supplies the key.
