# go-error — Requirements

## Purpose

Standardized, localized, **generic** error system for the `go-util` ecosystem
(`go-crud`, `go-auth`, `go-file`). Every error is rendered through one
`LocalizedErrorHandler` middleware as a consistent JSON body driven by a stable
`ErrorKey`, a translatable message, and an HTTP `statusCode` — never leaking SQL,
stack traces, or raw user input to the client.

Direct port of `@nest-util/nest-error`.

## Dependencies

- `github.com/gin-gonic/gin`
- `gorm.io/gorm` (only for error mapping; import may be kept optional)

## Configuration surface

```go
type Options struct {
    // Messages is the translation catalog, shaped { lang: { errorKey: template } }.
    // Deep-merged over built-in defaults.
    Messages map[string]map[string]string

    // DefaultLang is the fallback language. Default: "en".
    DefaultLang string

    // SupportedLangs clamps Accept-Language to this set. Empty = all.
    SupportedLangs []string

    // AllowHeaderOverride lets the x-lang header override Accept-Language.
    // Default: false.
    AllowHeaderOverride bool

    // FallbackToDefault controls whether missing keys fall back to DefaultLang
    // (true) or leave the key unrendered (false). Default: true (nil = use default).
    FallbackToDefault *bool // use BoolPtr(v) to set explicitly

    // Debug includes params/details in the response body when true.
    // Default: false (production-safe).
    Debug bool
}
```

## Public API

```go
package goerror

// ErrorKey is a typed string; the single source of truth for error codes.
type ErrorKey string

// Predefined keys (subset; full list in implementation):
const (
    InternalError        ErrorKey = "INTERNAL_ERROR"
    ValidationFailed     ErrorKey = "VALIDATION_FAILED"
    NotFound             ErrorKey = "NOT_FOUND"
    AuthUnauthorized     ErrorKey = "AUTH_UNAUTHORIZED"
    AuthPermissionDenied ErrorKey = "AUTH_PERMISSION_DENIED"
    AuthUserNotFound     ErrorKey = "AUTH_USER_NOT_FOUND"
    AuthInvalidCredentials ErrorKey = "AUTH_INVALID_CREDENTIALS"
    AuthPasswordWeak     ErrorKey = "AUTH_PASSWORD_WEAK"
    AuthRoleAlreadyExists ErrorKey = "AUTH_ROLE_ALREADY_EXISTS"
    DBDuplicateEntry     ErrorKey = "DB_DUPLICATE_ENTRY"
    DBQueryFailed        ErrorKey = "DB_QUERY_FAILED"
    // ... plus the full auth/crud/file key sets defined in those specs.
)

// AppError is the canonical error type.
type AppError struct {
    StatusCode int
    Key        ErrorKey
    Params     map[string]any   // interpolated into the message (safe values only)
    SafeDetails any              // included ONLY when debug is enabled
    Err        error             // wrapped cause (never serialized)
}
func (e *AppError) Error() string
func (e *AppError) Unwrap() error

// Keyed builds an AppError. Params are string-interpolated; safeDetails are
// redacted from the client unless debug is enabled.
func Keyed(status int, key ErrorKey, params map[string]any, safeDetails ...any) *AppError

// New returns an AppError with InternalError key (for wrapping unknown causes).
func New(err error) *AppError

// I18n resolves a language and translates a key with {placeholder} interpolation.
type I18n struct { /* ... */ }
func NewI18n(opts Options) *I18n
func (i *I18n) Translate(key ErrorKey, params map[string]any, lang string) string
func (i *I18n) ResolveLang(c *gin.Context) string // Accept-Language, clamped; then x-lang

// LocalizedErrorHandler is the catch-all gin middleware. It:
//   - recovers from panics (500 INTERNAL_ERROR),
//   - maps *AppError and non-App errors to the standard body,
//   - maps GORM errors (duplicate key → 422 DB_DUPLICATE_ENTRY).
func LocalizedErrorHandler(opts Options) gin.HandlerFunc
```

## Response body

```json
{
  "status": "error",
  "code": "AUTH_USER_NOT_FOUND",
  "message": "The requested user was not found",
  "statusCode": 404,
  "details": null,
  "timestamp": "2026-08-22T12:00:00.000Z",
  "path": "/users/42"
}
```

- `code` — stable `ErrorKey`.
- `message` — localized generic message.
- `details` — populated **only** when `debug` is enabled.
- Non-`AppError` errors get generic keys (`ValidationFailed`, `NotFound`,
  `AuthUnauthorized`, `AuthPermissionDenied`, `InternalError`) while preserving
  their original message.

## Behavior & semantics

- `Keyed` must return an `*AppError` whose `Error()` string is the localized
  message (so loggers see a useful message) while the handler renders the JSON.
- `Params` are string-interpolated via `{key}` placeholders; unknown placeholders
  are left as-is. Params must be **safe values only** (lengths, codes) — never
  raw user input.
- `SafeDetails` is stripped unless `debug`. It must never contain secrets or user
  input.
- **GORM mapping:**
  - Postgres `23505` / MySQL `1062` unique violation → `422 DB_DUPLICATE_ENTRY`
    (no SQL leaked).
  - Other GORM/driver errors → `500 DB_QUERY_FAILED`.
- Panic recovery returns `500 INTERNAL_ERROR` and must log the stack server-side
  while returning a generic body.
- Translation: messages catalog deep-merges over built-in `defaultMessages`;
  missing language falls back to `DefaultLang`; missing key falls back per
  `FallbackToDefault`.
- `x-lang` overrides `Accept-Language` only when `AllowHeaderOverride` is true.

## Error keys

A non-exhaustive starting list (auth/crud/file add their own in their specs):

| Key | Default HTTP |
|---|---|
| `INTERNAL_ERROR` | 500 |
| `NOT_FOUND` | 404 |
| `VALIDATION_FAILED` | 400 |
| `AUTH_UNAUTHORIZED` | 401 |
| `AUTH_PERMISSION_DENIED` | 403 |
| `DB_DUPLICATE_ENTRY` | 422 |
| `DB_QUERY_FAILED` | 500 |

## Testing

- Unit tests for `I18n.Translate` (interpolation, fallback, missing key).
- Unit tests for `ResolveLang` (header parsing, clamping, `x-lang` override).
- Handler tests asserting the exact JSON body for: a `keyed` error, a non-App
  error, a GORM duplicate-key error, and a panic — with `debug` on/off.
- Shipped test helper: a table of "errorKey → expected status" assertions.

## Acceptance criteria

- One middleware renders every error as the standardized body.
- No SQL, stack trace, or raw input appears in any non-debug response.
- `go-crud`, `go-auth`, and `go-file` all raise errors exclusively through this package.

## Out of scope

- Multi-language file loading (embedded catalogs only for now).
- OpenTelemetry/tracing integration.
- Error reporting sinks (Sentry, etc.) — hook points may be added later.
