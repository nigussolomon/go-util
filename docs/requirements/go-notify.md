# go-notify — Requirements

## Purpose

Multi-channel notifications for Gin/GORM: FCM push, SMTP email, device-token
persistence, per-user notification history, and an optional WebSocket stream of
newly persisted notifications. Direct port of `@nest-util/nest-notify`.

## Dependencies

- `github.com/gin-gonic/gin`
- `gorm.io/gorm`
- `github.com/nigussolomon/go-util/libs/go-error` (**required**)
- `github.com/nigussolomon/go-util/libs/go-auth` (optional — JWT socket verification and RBAC bridge)
- `firebase.google.com/go/v4` (FCM `SendEach`)
- `github.com/wneessen/go-mail` (SMTP with HTML, cc/bcc/reply-to, attachments)
- `github.com/gorilla/websocket` (real-time gateway)

## Configuration surface

```go
type Options struct {
    DB *gorm.DB // required

    FCM  *FCMOptions
    SMTP *SMTPOptions
    Socket *SocketOptions
    Controller *ControllerOptions

    CurrentUserResolver func(*gin.Context) *NotifyUser // default: go-auth by reflection
    Authorizer Authorizer                              // go-auth permission bridge
    Verifier TokenVerifier                             // socket JWT verification
    Messenger Messenger                                // FCM seam
    Mailer Mailer                                      // SMTP seam
    Hub Hub                                            // stream fan-out seam
    Worker *WorkerOptions                              // optional durable delivery pool
    Classifier DeliveryErrorClassifier                 // retryable vs permanent
    Logger *slog.Logger
}

type FCMOptions struct {
    Enabled bool
    App *firebase.App // pre-initialized app (alternative to fields)
    ProjectID, ClientEmail, PrivateKey string
}

type SMTPOptions struct {
    Enabled bool
    Host string
    Port int
    Secure bool
    User, Pass string
    From From // { Name, Address }
}

type SocketOptions struct {
    Enable bool
    Path string            // default "/notify/ws"
    TokenQueryParam string  // default "token"
    Authorize func(token string) (string, error)
}

type ControllerOptions struct {
    Enable bool // default true
    Path string // default "notify"
    Permissions NotifyPermissions // Devices, Push, Email, History, Mine
}
```

| Option | Type | Default | Required when |
|---|---|---|---|
| `fcm.enabled` | bool | false | — |
| `fcm.app` or `projectId+clientEmail+privateKey` | either | — | `fcm.enabled` |
| `smtp.enabled` | bool | false | — |
| `smtp.transport` or `host+port+from.address` | either | — | `smtp.enabled` |
| `smtp.secure` | bool | false | — |
| `socket.enable` | bool | false | — |
| `socket.path` | string | `/notify/ws` | — |
| `socket.tokenQueryParam` | string | `token` | — |
| `socket.authorize` / `Options.Verifier` | func/interface | go-auth JWT | socket enabled |
| `controller.enable` | bool | true | — |
| `controller.path` | string | `notify` | — |

Construction fails fast when an enabled provider lacks credentials (mirrors
nest-util's startup throw).

## Public API

```go
func New(Options) (*Service, error)
func Migrate(db *gorm.DB) error
func (s *Service) RegisterRoutes(rg *gin.RouterGroup)
func (s *Service) RegisterSocket(rg *gin.RouterGroup)

func (s *Service) RegisterDeviceToken(userID, token, platform, deviceID string) (*DeviceToken, error)
func (s *Service) UnregisterDeviceToken(userID, token string) (bool, error)
func (s *Service) ListDeviceTokens(userID string) ([]DeviceToken, error)
func (s *Service) Push(userID string, payload PushPayload) (SendPushResult, error)
func (s *Service) PushToToken(token string, payload PushPayload) (SendPushResult, error)
func (s *Service) Email(payload EmailPayload, userID string) error
func (s *Service) GetNotifications(NotifyHistoryQuery) (ListResult, error)
```

`SendPushResult` is `{successCount, failureCount, results:[{token,success,code?,error?}]}`
— identical to nest-util. `PushPayload` carries `title/body/imageUrl/clickAction/data`
plus Android/APNS maps (only a small documented Android subset is forwarded; the Go
Firebase SDK's typed APNS config does not accept opaque maps). `EmailPayload` carries
`to/subject/text/html/cc/bcc/replyTo/attachments`.

Seams: `Messenger.SendEach`, `Mailer.Send`, `Hub.EmitToUser/Register`,
`TokenVerifier.Verify`.

## Endpoints

| Method | Endpoint | Permission | Description |
|---|---|---|---|
| POST | `/notify/devices` | `devices` | Register `{token, platform?, deviceId?}` |
| GET | `/notify/devices` | `devices` | Current user's tokens |
| DELETE | `/notify/devices` | `devices` | Unregister `{token}` |
| POST | `/notify/push` | `push` | Send push (defaults to current user) |
| POST | `/notify/email` | `email` | Send email (defaults to current user) |
| GET | `/notify/history` | `history` | Caller's paginated history |
| GET | `/notify/mine` | `mine` | Alias of history |
| GET | `/notify/ws` | — | WebSocket (when `socket.enable`) |

All REST routes use JWT + `Require(permission)` when a go-auth bridge is supplied.
Pagination defaults to page 1 / limit 20 and caps limit at 100. `history`/`mine`
always force `userId` to the authenticated caller. `push` and
`email` accept a request `userId` only from callers holding `AdminPermission`
(default `admin.access`); everyone else is forced to their own ID — a deliberate
tightening over nest-util.

## Behavior & semantics

- Push sends in batches of 500 via `SendEach`; results are aggregated per token.
- Dead-token codes pruned: `messaging/registration-token-not-registered`,
  `messaging/invalid-registration-token`, `messaging/invalid-argument`,
  `messaging/mismatched-credential`.
- No device tokens → one `failed` push row, zero counts, no error.
- Email failures are recorded as `failed` and then returned.
- Device token is globally unique. An owner may re-register it to update
  platform/deviceId; another user cannot claim it — that raises
  `NOTIFY_DEVICE_TOKEN_INVALID` (404), as does unregistering another user's token.
  This is a deliberate divergence from nest-util's silent ownership transfer.
- Realtime: authenticated sockets join `notify:{userId}`; `EmitToUser` sends
  `{"event":"notification:created","data":<row>}` (the Go port wraps the event name
  and payload in one frame; nest-util emits the bare row as the event payload).
  `PushToToken` has no recipient and is never streamed. Disabled/unverified sockets
  are rejected with 401. Writes are serialized per connection and use a short
  deadline; stalled clients are closed so they cannot block request handlers.
- No provider credentials or other users' data appear in responses or logs.

## Data model

- `device_tokens`: `id` (uuid PK), `user_id` (index), `token` (unique), `platform`
  (default `web`), `device_id`, `last_used_at`, `created_at`, `updated_at`.
- `notifications`: `id` (uuid PK), `user_id` (nullable, index), `channel`,
  `provider`, `status`, `title`, `body`, `subject`, `to`, `error`, `metadata` (jsonb),
  `sent_at`, `created_at`.
- `Migrate(db)` creates both tables. Both models are library-owned.

## Error keys

`NOTIFY_DEVICE_TOKEN_INVALID`, `NOTIFY_SOCKET_DISABLED`, `NOTIFY_FCM_DISABLED`,
`NOTIFY_SMTP_DISABLED`, `NOTIFY_INVALID_CONFIG`; socket rejection reuses
`AUTH_UNAUTHORIZED`. All are translated in `go-error/i18n.go`.

## Testing

SQLite in-memory with injected `Messenger`, `Mailer`, `Hub`, and `TokenVerifier`
fakes — no network. Required coverage: construction guards, device upsert and
ownership 404, push batching at 500, dead-token pruning, no-token failure path,
email success/failure rows, history pagination/channel/caller scoping, hub events,
and permission-denied routes.

## Acceptance criteria

- `go-notify` is in `go.work`, `Makefile` `MODULES`, and build/test/vet CI matrices.
- `make check` green with the module included.
- Public API, endpoint paths, result shapes, entity columns, dead-token codes,
  batch size, and `notification:created` event name match `nest-notify` (documented
  divergences: WS framing, opaque APNS maps, no Socket.IO namespace).

## Out of scope

- Demo app integration (`ENABLE_NOTIFY`) and E2E scenarios — phase 2 follow-up.
- `go-payment`, push templates/scheduling, provider retries/backoff, and metrics.
