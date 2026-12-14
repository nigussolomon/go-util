# go-audit

Request / response / client capture for Gin APIs, with built-in **secret redaction**
and a storage-agnostic `Sink` interface. It is the persistence-agnostic half of the
audit trail: `go-crud` observes a domain mutation and enriches the captured context
with before/after DB state, and `go-audit`'s middleware persists the combined
record. It also provides the platform's structured request logging and request
correlation helpers; operational logs and audit records remain separate streams.

## Operational request logging

Use `LoggingMiddleware` for one structured completion event per HTTP request.
It establishes a validated `X-Request-Id`, never captures bodies, and can enrich
the event with authenticated user and tenant IDs:

```go
logger := goaudit.NewLogger(goaudit.LoggerOptions{
    Level:  goaudit.ParseLogLevel(os.Getenv("LOG_LEVEL")),
    Format: os.Getenv("LOG_FORMAT"), // json or text
})
router.Use(goaudit.LoggingMiddleware(logger, goaudit.LoggingOptions{
    UserID: func(c *gin.Context) string {
        // Resolve the authenticated principal here.
        return ""
    },
}))
router.Use(goaudit.Middleware(auditSink, goaudit.Options{Logger: logger}))
```

The event is named `http.request.completed` and includes method, route, status,
status class, duration, response size, client IP, user agent, and request ID.
`goaudit.Logger(c)` returns the request-scoped logger for service events.
Application code must still avoid logging credentials, tokens, raw bodies, or
other sensitive payloads.

`NewTelemetry` records request histograms and status counters through
OpenTelemetry OTLP/HTTP. `PrometheusMetricsHandler` queries the configured
Prometheus API for P50/P95/P99 latency, status rates, and top routes. Expose it
only behind an administrator permission; if Prometheus is not configured, the
endpoint returns service unavailable rather than using process-local fallback
data.

```
             ┌─────────────────────────────────────────────┐
 request ──▶ │  goaudit.Middleware (registered first)       │
             │   • capture method/path/query/headers/body   │
             │   • wrap ResponseWriter, tee response         │
             │   • redact passwords/tokens/keys              │
             │                                              │
             │   handler → go-crud mutation                  │
             │       goaudit.Observe(c, Mutation{...})       │
             │       (before = snapshot, after = snapshot)   │
             │                                              │
             │   after c.Next(): write ONE record per        │
             │   mutation to the Sink (async/non-blocking)   │
             └─────────────────────────────────────────────┘
                              │
                              ▼
                       goaudit.Sink  (go-crud AuditService implements it)
```

## Install

```bash
go get github.com/nigussolomon/go-util/libs/go-audit
```

The audit capture path has no GORM import — `go-crud`'s `AuditService` satisfies
the `Sink` interface so the trail lands in the same `audit_logs` table as the
legacy direct writes. The optional structured logging/telemetry path uses
`log/slog` and OpenTelemetry OTLP/HTTP.

## Usage

```go
auditSvc := gocrud.NewAuditService(db) // implements goaudit.Sink

router := gin.New()
// Register FIRST, before the error handler, so response writes are captured.
router.Use(goaudit.Middleware(auditSvc))
router.Use(goerror.LocalizedErrorHandler(goerror.Options{}))
```

A service (e.g. `go-crud`) records a domain mutation; the middleware pairs it with
the HTTP evidence and writes one enriched row:

```go
goaudit.Observe(c, goaudit.Mutation{
    Action: "update", Entity: "Post", EntityID: "42",
    UserID: "7",
    Before: snapshot(preMutation),  // any JSON-serializable value
    After:  snapshot(postMutation),
})
```

If `go-audit.Middleware` is **not** installed, `goaudit.Observe` is a no-op and
`go-crud` falls back to its legacy direct write — so the library is safe to add
incrementally.

## What gets captured

| Field | Source |
|---|---|
| `details.request.method/path/query` | `c.Request` |
| `details.request.headers` | allow-listed headers only (`content-type`, `user-agent`, `x-request-id`, `x-forwarded-*`, …) |
| `details.request.body` | `io.ReadAll`, restored onto the request so handlers still bind it |
| `details.response.status` | captured from the wrapped `ResponseWriter` |
| `details.response.body` | teed from the response, redacted |
| `details.before` / `details.after` | snapshots from the service (pre/post DB state) |
| `ip` / `userAgent` / `requestId` / `userId` | `c.ClientIP()`, headers, generated `X-Request-Id` |
| `status` / `entity` / `action` / `user_id` | indexed row columns for fast filtering |

## Redaction (fail-closed)

Applied in **one place** before anything is persisted:

- **Headers**: only an allow-list is kept (`Authorization`, `Cookie`,
  `X-Api-Key`, `X-Refresh-Token`, … are dropped).
- **Bodies**: recursive key-based redaction — any key matching
  `password`, `passkey`, `token`, `refreshToken`, `accessToken`, `apiKey`,
  `secret`, `code`, `otpCode`, `currentPassword`, `newPassword`,
  `authorization`, `cookie`, `set-cookie` → `"***"`.
- **Non-JSON bodies** are never stored verbatim; they are recorded as
  `{ "_nonJSON": true, "bytes": N }`.
- **Size caps**: request bodies larger than `MaxReadBytes` (default 1 MB) are
  skipped; response/request bodies are truncated to `MaxBodyBytes` (default 32 KB).

Extend `e2e`'s `SecretSweep` to scan the persisted `audit_logs.details` so a
regression fails the gate (see `TestAuditSecretSweep`).

## Options

```go
goaudit.Middleware(sink, goaudit.Options{
    MaxBodyBytes: 32 * 1024,   // response/request body cap (default 32 KB)
    MaxReadBytes: 1 << 20,      // skip request-body capture above this (default 1 MB)
    RequestIDHeader: "X-Request-Id", // correlation header, generated when absent
})
```

## Performance & isolation

- A `Record` is written **after** the handler returns, so a slow audit write never
  blocks the response. The provided `go-crud` sink writes synchronously; swap in an
  async/batched `Sink` for high throughput.
- Audit-write failures are logged, never returned to the caller.
- Requests with no `goaudit.Observe` call produce **no** audit row — read-only
  endpoints stay quiet.
- Retention: `go-crud`'s `AuditService.PruneAuditLogs(retention)` deletes rows older
  than the duration (a non-positive retention is a safe no-op).

## Auth-side events (same trail, distinct entity)

`go-auth` already feeds this trail. Its route handlers call `goaudit.Observe`
(through `Service.emitAudit`) for `register`, `login`, `refresh`, `logout`,
`logout-all`, `change-password`, `otp-request`, `otp-login`,
`password-reset-request`, and `password-reset`. Because the `go-audit` capture
middleware is registered globally on the demo router, each auth event is persisted
with the **same** request/response/client evidence as CRUD mutations — so the
`audit_logs` table becomes one unified record, distinguished only by `entity`
(`"auth"` vs `"post"`) and `action`.

```go
// go-auth emits via Observe when the middleware is present; otherwise it writes
// directly to an optional Options.AuditSink. Both land in the same table.
authSvc := goauth.New(goauth.Options{
    // ...
    AuditSink: auditSvc, // optional fallback when the middleware is absent
})
```

`go-file` can be wired the same way for upload-url/confirm events.
