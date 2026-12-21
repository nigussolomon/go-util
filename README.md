# go-util

A collection of reusable, production-ready **Go (Gin)** utilities that remove the
boilerplate you usually write for APIs: errors, authentication, CRUD, auditing,
notifications, data pipelines, observability, and S3-compatible file uploads.

`go-util` is the Go port of [`nest-util`](https://github.com/nigussolomon/nest-util)
(NestJS). It keeps the same feature surface and configuration philosophy, expressed
idiomatically in Go + Gin + GORM.

> **Status: implemented.** The libraries, generator, black-box E2E suite, and
> runnable demo app are complete. Each library is an independent Go module.

---

## The packages

| Package | What it does | Requirements |
|---|---|---|
| `go-error` | Standardized, localized error responses for every package (required dependency) | [`docs/requirements/go-error.md`](./docs/requirements/go-error.md) |
| `go-auth` | Registration/login, JWT + refresh tokens (single- or multi-session), permissions/RBAC, API keys, OTP, password reset, verification, onboarding | [`docs/requirements/go-auth.md`](./docs/requirements/go-auth.md) |
| `go-crud` | Generic CRUD service + route registration, filtering, pagination, hooks, ownership (`/mine`), status/approval pipelines, audit logging | [`docs/requirements/go-crud.md`](./docs/requirements/go-crud.md) |
| `go-file` | S3/MinIO-compatible file uploads with presigned URLs and metadata tracking | [`docs/requirements/go-file.md`](./docs/requirements/go-file.md) |
| `go-audit` | Request/response capture, secret redaction, structured logs, OpenTelemetry metrics, and audit enrichment | [`libs/go-audit/README.md`](./libs/go-audit/README.md) |
| `go-notify` | FCM push, SMTP email, device tokens, delivery history, and WebSocket streaming | [`docs/requirements/go-notify.md`](./docs/requirements/go-notify.md) |
| `go-pipe` | REST/DB/CSV connectors, transforms, idempotent landing, quarantine, runs, and action-only audit | [`docs/requirements/go-pipe.md`](./docs/requirements/go-pipe.md) |
| `go-migrate` | Shared versioned, namespaced, locked GORM schema migrations with baselines and checksums | [`libs/go-migrate/README.md`](./libs/go-migrate/README.md) |
| `go-bot` | Multi-bot webhook routing, durable update queue, encrypted tokens, management/ops API, and embedded UI | [`docs/requirements/go-bot.md`](./docs/requirements/go-bot.md) |

The packages are designed to be used together in one Gin app, but each is
independently installable. Only `go-error` is a required dependency of the others.

The generator creates a reference application and Bun/Vite client from
`cmd/go-util-gen/templates`. The demo also includes an admin observability
dashboard backed by OpenTelemetry, an OTLP Collector, and Prometheus.

---

## Documentation

- **[`cmd/go-util-gen/README.md`](./cmd/go-util-gen/README.md)** — beginner-friendly
  guide to generating apps, presets, CLI flags, adding CRUD modules (`@gen:*`),
  and production configuration.
- **[`AGENTS.md`](./AGENTS.md)** — canonical engineering guide for repository
  structure, library boundaries, scaling capabilities, and verification.
- **[`docs/requirements/README.md`](./docs/requirements/README.md)** — requirements
  index and the requirements-writing conventions.
- **[`docs/requirements/`](./docs/requirements/)** — detailed per-package and
  demo-app requirements.
- **[`docs/RELEASE.md`](./docs/RELEASE.md)** — release and publishing procedure.
- **[`docs/implementation/idempotency/`](./docs/implementation/idempotency/)** —
  phased plan for library-owned idempotency and retry-safe scaling capabilities.

---

## Git hooks

Install the repository hooks once after cloning:

```bash
make hooks-install
```

- `pre-commit` runs formatting, app-generator consistency, bot UI build, and Swagger freshness checks.
- `pre-push` runs the full workspace `make check`, plus generator, bot UI, and Swagger gates.

Remove the repository hook configuration with:

```bash
make hooks-uninstall
```

The hooks are dependency-free Git hooks; no Husky or Node package installation is required.

---

## Swagger / OpenAPI

Every endpoint is documented with [`swaggo/swag`](https://github.com/swaggo/swag)
— the Go equivalent of `nest-util`'s `@nestjs/swagger` (reflection over
decorators, here expressed as build-time source comments). The demo app generates a
merged document covering `go-auth`, `go-file`, and `go-crud` (consumer-side) routes
and serves it at **`/swagger/index.html`** with a **Bearer** security scheme.

```bash
make swagger        # regenerate app/docs (Swagger 2.0 json/yaml + docs.go)
make swagger-check  # CI: fail if app/docs is out of date
```

Run the demo and open `http://localhost:3000/swagger/index.html`:

```bash
make db-up && cd app && go run .   # then browse /swagger/index.html
```

- `go-auth`/`go-file` annotations live **in the libraries** (lifted into named,
  swag-annotated handlers) so any consumer gets them for free.
- `go-crud` is generic, so its Swagger annotations live **in the consumer** — the
  demo's generated module controller under `app/internal/app/modules/` is the
  canonical consumer template
  (see [`docs/requirements/go-crud.md`](./docs/requirements/go-crud.md)).

Swagger generation is a demo-app build concern. OpenTelemetry runtime
dependencies belong to `go-audit`; the demo configures the collector and
Prometheus services.

---

## Quick orientation (what "done" looks like)

```go
// A Gin project that installs go-auth, go-crud, and go-file.

// 1. Error handling (go-error) — one middleware, consistent localized bodies.
r.Use(goerror.LocalizedErrorHandler(goerror.Options{DefaultLang: "en"}))

// 2. Auth (go-auth) — all auth endpoints + JWT/RBAC middleware.
authSvc := goauth.New(goauth.Options{
    UserEntity:       User{},
    IdentifierField:  "email",
    PasskeyField:     "password",
    JWTSecret:        os.Getenv("JWT_SECRET"),
    OTP:              goauth.OTPOptions{Enabled: true, DeliverCode: deliverOTP},
    PasswordReset:    goauth.PasswordResetOptions{Enabled: true, DeliverToken: deliverReset},
})
goauth.RegisterRoutes(r.Group("/auth"), authSvc)

// 3. CRUD (go-crud) — generate endpoints + a /mine endpoint by configuring a struct.
posts := gocrud.New[Post, CreatePostDTO, UpdatePostDTO](db, gocrud.Options[Post]{
    AllowedFilters:     []string{"title", "author_id"},
    UserOwnershipField: "author_id",
    EnforceOwnership:   true,
})
gocrud.RegisterRoutes(r.Group("/posts"), posts, gocrud.RouteOptions{
    EnableFindMine: true,
    Permissions:    gocrud.Permissions{Create: "posts.create", Update: "posts.update"},
})

// 4. Files (go-file) — S3-compatible uploads with presigned URLs.
files := gofile.New(gofile.Options{S3: gofile.S3Options{Bucket: "...", Region: "..."}})
gofile.RegisterRoutes(r.Group("/files"), files)

// 5. Audit (go-audit) — capture request/response/client + enrich go-crud rows.
//    One AuditService backs both the go-crud observations and the middleware, so a
//    single enriched record is written per mutation.
auditSvc := gocrud.NewAuditService(db)
r.Use(goaudit.Middleware(auditSvc))
```

---

## Demo app

`app/` is a runnable Gin API (`github.com/nigussolomon/go-util-demo`) that wires
the core libraries together with PostgreSQL (or in-memory SQLite for tests),
MinIO, an OTLP Collector, and Prometheus.
It includes:

- Auth via `go-auth` (register/login/JWT/RBAC/OTP/reset/onboarding/api-keys,
  opt-in Google OAuth, and Telegram Mini App identity linking).
- CRUD posts via `go-crud` with ownership, `/mine`, status + approval pipelines, audit.
- File uploads via `go-file` with presigned S3/MinIO URLs and ownership.
- A rich audit trail via `go-audit`: every CRUD mutation (and every auth action —
  login, logout, password change/reset, OTP, registration) records the request
  body, the actual response sent, the pre/post DB state, and requesting-client
  info, with secrets redacted before storage. All land in one `audit_logs` table,
  distinguished by `entity`/`action`.
- Idempotent seeding of an `admin` user/role and a `user` role.
- Versioned library/app migrations through `go-migrate`; development may use
  additive GORM `AutoMigrate`, while production uses namespaced migration baselines.
- Google OAuth and Telegram Mini App identity linking, composed with the
  `go-bot` registry for Telegram credentials.
- Admin-only `/api/observability/metrics` with P50/P95/P99 latency, status
  analytics, and route performance.

```bash
# Start the complete local app stack (Postgres, object storage, OTLP, Prometheus)
cd app
make dev-up

DATABASE_DSN='host=localhost user=postgres password=postgres dbname=go_util port=5432 sslmode=disable' \
S3_ENDPOINT='http://localhost:9000' go run .
```

Run the demo tests (in-memory, no Docker needed):

```bash
make test          # runs go test ./... in every module
```

OTP codes and password-reset tokens are logged to stdout instead of being emailed.
See [`app/README.md`](./app/README.md) for the full endpoint map and example calls.

---

## Repository layout

```
go-util/
├── libs/go-error   # standardized localized errors
├── libs/go-auth    # auth, JWT, RBAC, OTP, reset, onboarding, api keys
├── libs/go-crud    # generic CRUD, ownership, status/approval, audit, cursor pagination
├── libs/go-file    # S3-compatible uploads + presigned URLs
├── libs/go-audit   # request/response/client capture + secret redaction
├── libs/go-notify  # email, push, notification history and streaming
├── libs/go-pipe    # connectors, transforms, runs, quarantine and audit
├── libs/go-migrate # shared versioned, namespaced GORM migration runner
├── libs/go-bot     # multi-bot webhook routing, durable update queue, management API and UI
├── app/            # runnable demo API, client, and local observability stack
├── cmd/go-util-gen # project generator and frozen application/client templates
├── e2e/            # black-box verification module
├── db/             # docker-compose (Postgres + MinIO) + migration/seed notes
└── docs/           # requirements, migration, and release documentation
```
```
