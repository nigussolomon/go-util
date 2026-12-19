# Requirements — Index & Conventions

This directory holds the authoritative **requirements specifications** for each
`go-util` package. They are written to be implemented directly: a package is
"done" when its spec is implemented and its tests cover the spec.

## Index

| Document | Package | Scope |
|---|---|---|
| [`go-error.md`](./go-error.md) | `go-error` | Error keys, `keyed()`, localized handler, i18n, GORM mapping |
| [`go-auth.md`](./go-auth.md) | `go-auth` | Auth endpoints, JWT/RBAC, OTP, reset, verification, onboarding, API keys, user management |
| [`go-crud.md`](./go-crud.md) | `go-crud` | Generic CRUD service + routes, filtering/pagination, hooks, ownership/`mine`, pipelines, audit |
| [`go-file.md`](./go-file.md) | `go-file` | S3-compatible uploads, presigned URLs, metadata, ownership |
| [`../../libs/go-audit/README.md`](../../libs/go-audit/README.md) | `go-audit` | Request capture, structured logging, OpenTelemetry metrics, audit enrichment |
| [`go-notify.md`](./go-notify.md) | `go-notify` | FCM push, SMTP email, device tokens, history, WebSocket stream |
| [`go-pipe.md`](./go-pipe.md) | `go-pipe` | Read-only data pipe: REST/DB/CSV → transform → disposable GORM sink, action-only audit |
| [`go-bot.md`](./go-bot.md) | `go-bot` | Multi-bot webhook routing, durable update queue, management/ops API, embedded UI |
| [`demo-app.md`](./demo-app.md) | app | Demo app + `db/` compose stack |

## How to read a requirements doc

Each spec follows this structure (see the [template](#requirements-template)):

1. **Purpose** — one paragraph.
2. **Dependencies** — other packages / third-party modules it requires.
3. **Configuration surface** — the full options struct(s) with types and defaults,
   named identically to `nest-util` where possible.
4. **Public API** — exported types, constructors, methods, and middleware.
5. **Endpoints** — (for route-registering packages) the HTTP surface.
6. **Behavior & semantics** — edge cases, security rules, anti-enumeration,
   fail-closed behavior.
7. **Data model** — consumer-owned columns and library-owned tables.
8. **Error keys** — `go-error` codes raised.
9. **Testing** — required test coverage and shipped test helpers.
10. **Acceptance criteria** — how we know it is done.
11. **Out of scope** — explicitly deferred.

## Conventions used across all specs

- **Naming parity** — config field names mirror `nest-util` (`IdentifierField`,
  `PasskeyField`, `UserOwnershipField`, `ttlSeconds` → `TTLSeconds`, etc.). Where
  Go idiom requires a rename, the `nest-util` name is noted in a comment.
- **Durations** — config durations are `int` seconds (`TTLSeconds`,
  `CooldownSeconds`, `LockSeconds`), matching `nest-util`.
- **Errors** — every failure is raised through `go-error` with a stable `ErrorKey`.
- **Security** — anti-enumeration, fail-closed ownership, and "no secrets in
  responses" are non-negotiable and repeated per spec where they apply.
- **Defaults** — omitted config fields always have a documented, safe default;
  "enabled" features default to `false` unless the option block is present.

---

## Requirements template

> Copy this into a new `requirements/<package>.md` for future packages
> (`go-notify`, `go-payment`).

```markdown
# <package> — Requirements

## Purpose
## Dependencies
## Configuration surface
| Option | Type | Default | Required | Description |
|---|---|---|---|---|
## Public API
## Endpoints
## Behavior & semantics
## Data model
## Error keys
## Testing
## Acceptance criteria
## Out of scope
```
