# go-util demo API — structure & library guide

Load this file before changing code. It defines the layout, the rules that keep
the generator's output deterministic, and how to use each go-util library here.

## Quick start

```bash
cp .env.example .env
make dev-up            # from app/: Postgres, storage, collector, Prometheus
make run               # load .env, build, run, auto-restart in dev
make check             # tidy + swagger + vet + test + build
make zod               # regenerate frontend Zod schemas from *.dto.go
```

Standalone projects are generated with a `.gitignore` and an initial git
commit (`--no-git` skips this). Regenerating inside an existing repo never
creates commits.

Public entry points:

- `GET /api/health` — health check
- `GET /swagger/index.html` — Swagger UI (bearer token persists in dev)
- `GET /api/pipes/ui/` — embedded go-pipe admin console
- `GET /api/bots/ui/` — embedded go-bot console (enable with `ENABLE_BOT=true`)
- `GET /api/observability/metrics` — admin-only Prometheus-backed metrics

## Layout

```
main.go                 process entry + graceful shutdown
docs.go                 global swagger annotations only
internal/config/        env, DB open/migrate, build-tag e2e seams
internal/migrations/    consumer v2+ versioned migration steps (one file per step + steps.go)
internal/model/         consumer-owned entities (User, plain entities)
internal/app/
  app.go                composition root — router + middleware only
  registry.go           constructs every service, controller, permission map
  seed.go               idempotent demo roles + admin user
  util-config/          library option builders (config_<lib>.go)
internal/routes/        one file per route group; deps.go holds Deps + Register()
internal/model/         hand-written model files fed to the module generator
web/schemas/            generated Zod schemas
tools/gen               pinned go-util-gen wrapper
go-util-gen.yaml        manifest: project settings + module metadata
```

The split exists so adding a feature never grows `app.go`: services are built in
`registry.go`, HTTP surface lives in `internal/routes/`, and library options
live in `util-config/`.

## Golden rules

1. **No service construction in `app.go`.** Add it to `registry.go`.
2. **No routes in controllers or services.** Add `internal/routes/<group>.go` and
   call it from `routes.Register`.
3. **DTOs live in `<module>.dto.go`** beside the service and controller.
4. **Generated module files are disposable.** Change the hand-written model and
   rerun the generator; never hand-edit DTOs, services, controllers, or module
   routes.
5. **Modules must not import `internal/routes` or `internal/app`.** Pass data via
   `routes.Deps` to avoid import cycles.
6. **Swagger annotations stay in controller files.**
7. **Library wiring goes in `util-config/config_<lib>.go`**, exported for
   `registry.go`.
8. **Never expose raw causes to clients.** Use keyed errors and safe params.
9. **Do not hand-edit tool output:** `go.sum` (`go mod tidy`) and
   `docs/docs.go` (`make swagger`).
10. **Database authority:** development may use additive GORM `AutoMigrate`; production
   uses namespaced versioned migrations through `libs/go-migrate`.

## Library guide

### go-migrate (consumer migrations)

Keep `internal/config/migrations.go` as a thin registry/manifest and put every
consumer migration (`Version >= 2`) in its own file under `internal/migrations/`:

```text
internal/
  config/
    migrations.go          # holds v1 baseline + appends migrations.Steps()
  migrations/
    steps.go               # explicit ordered slice of all v2+ steps (no init())
    0002_add_orders.go     # one file per migration step
    0003_add_status_idx.go
```

Example step (`internal/migrations/0002_add_orders.go`):

```go
package migrations

import (
    migrate "github.com/nigussolomon/go-util/libs/go-migrate"
    "gorm.io/gorm"
)

var step0002AddOrders = migrate.Step{
    Version:     2,
    Name:        "add_orders",
    Fingerprint: "2026-12-21-add-orders-v1",
    Up: func(db *gorm.DB) error {
        // Prefer db.Migrator() with a frozen local struct or dialect-safe SQL.
        return nil
    },
}
```

Register steps explicitly in `internal/migrations/steps.go` (`func Steps() []migrate.Step`)
and append them in `internal/config/migrations.go`:

```go
func MigrateApp(ctx context.Context, db *gorm.DB) error {
    steps := append([]migrate.Step{baselineStep}, migrations.Steps()...)
    return migrate.Run(ctx, db, "go-util-demo", steps)
}
```

Strict rules:

1. **Never edit a released step or its `Fingerprint`.** `go-migrate` fails
   closed on checksum drift. Always add a new `Version` (2, 3, …) with a
   descriptive, release-independent `Fingerprint` — never tie fingerprints to
   library or generator release versions.
2. **No `init()` auto-registration.** List every step explicitly in
   `internal/migrations/steps.go` so version ordering and duplicates are
   auditable at a glance.
3. **New generated modules need a v2+ step for existing prod DBs.**
   `./tools/gen module` updates `baselineGeneratedModules(db)`, which only runs
   in `Version: 1`. Add a new step calling `migrate.Baseline(db, &model.<NewModel>{})`
   (safe and idempotent on both fresh and existing databases).
4. **Freeze structs or use explicit SQL in v2+ steps.** Do not rely on live
   mutable structs in `internal/model/` for historical v2+ schema changes; if a
   field is later renamed or removed, replaying old steps on a fresh DB will
   drift.
5. **Keep `Up` transaction-safe and dialect-safe.** `migrate.Run` wraps pending
   steps in one transaction, and `migrations_test.go` runs on SQLite `:memory:`
   while production runs on Postgres. Prefer `db.Migrator()` or branch on
   `db.Dialector.Name()`, and never run non-transactional Postgres DDL (such as
   `CREATE INDEX CONCURRENTLY`) inside `migrate.Run`.
6. **Update `internal/config/migrations_test.go` for every new step.** Assert
   the updated step count/version and new schema objects on both a fresh DB and
   an upgrade path where v1 was already applied.

### go-error

Configured in `app.go` via `goerror.LocalizedErrorHandler`. It is the catch-all
Gin middleware: it recovers panics, translates keyed errors, and renders the
standard error envelope. Use it for every API error:

```go
c.Error(goerror.Keyed(http.StatusBadRequest, goerror.ValidationFailed,
    map[string]any{"reason": "invalid field"}))
c.Abort()
```

Rules:

- `goerror.Keyed(status, key, params, safeDetails...)` sets the HTTP status and
  stable key. `params` are safe to interpolate; `safeDetails` are only visible
  when `DEBUG=true`.
- Never put SQL, credentials, hostnames, or raw upstream bodies in params.
- Unknown errors become `INTERNAL_ERROR`; the real cause is never serialized.
- Auth, CRUD, file, and pipe libraries already return keyed errors — pass them
  through with `c.Error(err)` / `e.failHTTP(c, err)` instead of wrapping blindly.

### go-audit

Configured in `util-config/config_audit.go`: one `goaudit.AsyncSink` over
`gocrud.NewAuditService(db)`. Registered as middleware in `app.go`, so
mutations are observed centrally. The same middleware stack also installs
`goaudit.LoggingMiddleware`, which emits one structured `http.request.completed`
event per request. `LOG_LEVEL`, `LOG_FORMAT`, and `LOG_SOURCE` configure the
stdout logger. `registry.Close()` drains the sink on exit.

Use it two ways:

- **HTTP mutations:** `goaudit.Middleware` captures request/response metadata
  automatically; go-crud writes enriched rows through its `AuditService`.
- **Explicit records:** `goaudit.Record` / library auditors emit action-only
  entries. Never put payload data, credentials, or raw identifiers in audit.
- **Operational logs:** use `goaudit.Logger(c)` for request-correlated service
  logs. Do not log passwords, tokens, cookies, raw bodies, or provider secrets.
- **Observability:** `/api/observability/metrics` is admin-only and returns
  bounded request volume, status rates, P50/P95/P99 latency, and top routes for
  the generated admin dashboard. Metrics are exported through OpenTelemetry to
  the local OTLP Collector and Prometheus; there is no in-process metrics
  fallback. Configure `OTEL_SERVICE_NAME`, `OTEL_EXPORTER_OTLP_ENDPOINT`, and
  `PROMETHEUS_URL`. If Prometheus is unavailable, the endpoint returns `503`
  rather than fabricated or process-local data.
- go-auth emits `user.create/update/delete/activate/deactivate`,
  `user.role.assign/remove`, `role.create`, and `role.permissions.assign/remove`
  for admin mutations. Request evidence (including redacted passwords) is
  captured by the go-audit middleware; only action metadata goes in `after`.
go-pipe uses this same sink. Its `Auditor` hashes identifiers by default and
stores action metadata only; the UI reads records through `pipeAuditReader`.

### go-auth

Configured in `util-config/config_auth.go`. The consumer entity is
`internal/model.User`; it embeds `goauth.UserFields` so the library owns
tokens, OTP/reset/verification state, lockout counters, status, and direct
permissions. The app only owns ID/email/phone/name/password.

Key options set here:

- `IdentifierField`, `PasskeyField`, `MeFields` — identity and safe `/me` fields.
- `JWTSecret` / `RefreshTokenSecret` — from `.env`; must be >= 32 bytes in prod.
- `PermissionRegistry` — declares resources and permission names.
- `RBAC.SuperAdminPermission` — `admin.access` bypasses permission checks.
- `RateLimit`, `LoginAttempts` — always on outside e2e seams.
  `TrustedClientIPHeader` is only set behind a trusted reverse proxy so
  per-client MFA-recovery limits use the original IP. The rightmost value in a
  comma-separated header is used; `TrustedClientIPHops` shifts that selection
  left for each additional trusted proxy that appends. By default the connection
  peer (`Request.RemoteAddr`) is used.
- `AUTH_RATE_LIMIT_STORE=gorm` shares counters through the database for
  multi-replica deployments (`goauth.GORMRateLimitStore`); the default `memory`
  store is per process. `AUTH_RATE_LIMIT_ON_STORE_ERROR=closed` denies with the
  generic 401 on a store outage instead of failing open. Cleanup is bounded by
  `AUTH_RATE_LIMIT_CLEANUP_INTERVAL_SECONDS` and
  `AUTH_RATE_LIMIT_CLEANUP_BATCH`; decisions and reclaimed rows are exported as
  OTLP metrics with bounded labels. `AUTH_PRINCIPAL_RATE_LIMITS` opts
  operations into per-account limits (`login`, `otp/login`,
  `password-reset/reset`, `mfa/recover`); an empty list keeps only the
  always-on recovery cap. Denials stay generic 401s.
- `OTP`, `Onboarding`, `PasswordReset` — delivery callbacks log or capture codes
  in dev; wire real email/SMS in production. `Verification` is opt-in via
  `VERIFICATION_ENABLED`; the demo leaves it off so registration signs in
  immediately, while production deployments should enable it.
- `Session` — single-session by default; `SESSION_MULTI=true` enables multiple.
- `APIKey` — server-to-server keys; raw key is returned once and stored hashed.
  Key management (`/auth/api-keys*`) is admin-only (`admin.access`).
- `AuditSink` — auth events share the main audit ledger.

Routes are registered at `/api/auth` (register, login, refresh, logout, `/me`,
password reset, OTP, onboarding, roles, users, sessions, API keys).
Protect your own handlers with:

```go
group := api.Group("/private", d.Auth.JWTMiddleware())
group.GET("", d.Auth.Require("orders.read"), handler)
```

Read the caller with `goauth.CurrentUser(c)`; never trust a body-supplied user
ID. Roles are assigned by the register hook and admin endpoints.

### go-crud

go-crud is the generic CRUD engine. Each entity module has:

- `<name>.dto.go` — create/update DTOs (request shapes)
- `<name>.service.go` — `gocrud.Service[Entity, CreateDTO, UpdateDTO]` alias,
  `NewService`, and `BuildPermissions`
- `<name>.controller.go` — swagger-annotated handlers delegating to the service
- `internal/routes/<name>.go` — route group with `requireOrPass`

Options worth knowing (set in `NewService`):

- `AllowedFilters`, `AllowedSortFields` — whitelists; keep them narrow.
- `Relations` — resolves `{prop}Id` payload fields into entities.
- `UserOwnershipField` — simple owner column; `EnforceOwnership` scopes
  `findOne`/`update`/`remove` to the caller.
- `FindMineQuery` — custom ownership SQL through GORM, e.g. author OR
  collaborator. It is a read-time/mutation scoping hook, not create-time.
- `OwnershipBypassPermissions`, `OwnershipBypass`, `SuperAdminPermission` —
  controlled escapes from ownership.
- `StatusPipeline`, `ApprovalPipeline` — lifecycle endpoints.
- `AuditService` — enables `/auditlogs`.
- `Idempotency` — configures durable create replay protection. Set
  `REQUIRE_CREATE_IDEMPOTENCY=true` to require `Idempotency-Key`; the client
  SDK generates one key per user intent and reuses it only for retries.

Endpoints: `GET /`, `POST /`, `GET /:id`, `PATCH /:id`, `DELETE /:id`,
`GET /mine`, `GET /auditlogs`, plus status/approval endpoints when configured.
List supports `page`, `limit`, `filter[...]`, `cursor`, `orderBy`,
`orderDirection`, and `includeTotal`.

DTOs are type hints for schema/swagger, **not** a field whitelist. Sensitive
columns must be hidden with `json:"-"` on the entity.
### go-file

Configured in `util-config/config_files.go`. It stores file metadata in GORM
and objects in S3/MinIO. `.env` supplies `S3_ENDPOINT`, `S3_REGION`,
`S3_BUCKET`, credentials, and `S3_PUBLIC_URL`; MinIO needs `ForcePathStyle`.

Three-step upload:

1. `POST /api/files/upload-url` → `{ uploadUrl, key, fileId }`
2. client `PUT`s bytes directly to `uploadUrl`
3. `POST /api/files/confirm` finalizes metadata

Other endpoints: `GET /api/files`, `/mine`, `/:id`, `/:id/download`, `DELETE`.
Ownership is enforced on mine/update/delete; reads may be shared and are
protected by route permissions. Allowed MIME types and max size come from
`UploadOptions`. `FILE_PENDING_TTL_SECONDS` bounds unconfirmed sessions and a
bounded cleanup job removes their objects and metadata; `FILE_MAX_PENDING_PER_USER`
and `FILE_MAX_USER_BYTES` enforce per-user quotas (0 = unlimited). Rejections
use the generic `FILE_TOO_LARGE` 413.
### go-notify

Available with `--with-notify` (`features.notify`). It sends FCM push and SMTP
email, persists device tokens and notification history, and can stream
`notification:created` over a WebSocket.

Configured in `util-config/config_notify.go`. `NOTIFY_ENABLED` exposes
`/api/notify/*`; FCM needs `FCM_PROJECT_ID`, `FCM_CLIENT_EMAIL`,
`FCM_PRIVATE_KEY`; SMTP needs `SMTP_HOST`, `SMTP_PORT`, `SMTP_FROM_ADDRESS`
(plus optional `SMTP_USER`/`SMTP_PASS`/`SMTP_FROM_NAME`). Endpoints: devices
(POST/GET/DELETE), push, email, history, mine. History and mine are always
scoped to the current user. Socket streaming is opt-in in the library via
`socket.authorize` or a `TokenVerifier`; the generated wiring leaves it off.
### go-pipe

Configured in `util-config/config_pipe.go`. go-pipe is **read-only pull**:
source → coerce → stages → mapping → throwaway landing table. No write-back,
push, sync, incremental, or scheduling in v1.

Planes:

- **Data plane (disposable):** per-pipe SQLite namespaces plus identity map and
  quarantine. `drop(namespace)` is the full-refresh seam.
- **Control plane (durable):** definitions, versions, runs, projects.
- **Audit plane (durable):** action-only records through go-audit.

Workflow: upload a strict `version: 1` definition, enable the pipe, run it
manually, inspect runs/audit. Credentials are always `secret:NAME` refs; values
live in the per-pipe encrypted store or env/file resolver and are never logged.

Definitions may use `streams` to pull REST/DB/CSV sources into separate tables.
Join them at read time in the data explorer, never by flattening. Preprocessing
stages run on coerced records: anonymize, filter, dedupe, sort, derive, select,
group. Pseudonym domains keep identifiers joinable across tables.

Admin permissions map to `admin.access` here: definitions, runs, projects,
secrets, and `data.read`. The data explorer allows SELECT-only queries with row
caps and a timeout; writes are rejected. Its API accepts `?pipeId=` to scope
reads to one pipe's namespace.

## Client workspace
The `clients/` monorepo is Bun-only and generated by `go-util-gen`:

- `apps/web` — Vite admin app; `/api` is proxied to the Go server in dev.
- `packages/ui` — shadcn/ui components (preset `b312h4lnDk`, base `radix`).
- `packages/api` — the **only** integration layer: RTK Query store, base query
  with 401 refresh, and endpoint slices. All apps consume `@workspace/api`.
- `packages/auth` — `AuthProvider`, login/logout/refresh, RBAC hooks, protected
  routes. It uses `@workspace/api`; never implement auth calls in an app.
- `packages/schemas` — generated Zod schemas from `*.dto.go`; do not hand-edit.
- `packages/theme` — shared theme helpers.

The web app uses a small router at `/`, `/dashboard` (protected empty shell with
the shadcn `sidebar-07` layout) and `/signout`. Sign-in uses the shadcn `login-02`
block. Sessions are **httpOnly cookies** written by go-auth; the client never
stores tokens in JS and RTK Query sends `credentials: "include"`.

The web app has an empty dashboard plus admin pages at `/users` and
`/access-control`, both guarded by `admin.access` and built with the shared
`DataTable` from `@workspace/ui/components/data-table.tsx`. Search and pagination
for those pages are server-driven through RTK Query slices in `packages/api`.
`components/file-upload.tsx` implements the go-file upload flow (presigned PUT
with progress and previews).

The sidebar is config-driven. Edit `clients/apps/web/src/config/sidebar.tsx`:
one workspace in `teams`, labeled `sections` with `{ label, items }`, and an
optional `user` (the authenticated user is injected at runtime). Every item needs
an `icon` so it stays usable when collapsed. Expandable groups expand inline when
open and show a hover flyout when collapsed. Types live in `sidebar-types.ts`.

Rules:

- No direct `fetch` in apps — use RTK Query hooks from `@workspace/api`.
- No duplicate API clients — add endpoints to `packages/api/src/endpoints`.
- Components belong in `packages/ui`; add with `bunx --bun shadcn@latest add ... -c apps/web`.
- Never store tokens client-side; keep cookie-based auth in `@workspace/auth`.
- Generated module endpoints land in `clients/packages/api/src/endpoints/<resource>.ts`.
- Use `make client-install`, `client-dev`, `client-build`, and `client-check`.

## Generated project tools

- `go-util-gen new ...` scaffolds a project; flags must precede NAME. Optional
  features: `--with-files`, `--with-notify`, `--with-pipes`, `--with-bots`, `--with-swagger`.
- `./tools/gen` is pinned to `v0.1.56` and runs the generator without
  a local go-util checkout.
- `./tools/gen client` adds the client monorepo to a project started with
  `--no-client`.
- `./tools/gen module ./internal/model/<name>.go` generates a full module from a
  hand-written model. Annotate the struct with `@gen:resource`, `@gen:owner`,
  `@gen:filters`, `@gen:sorts`, `@gen:table`. Rerun with `--force` to regenerate.
- `make zod` emits Zod schemas from `*.dto.go` into
  `clients/packages/schemas`.
- `go-util-gen.yaml` is the manifest: project settings plus module metadata.
  Regenerating from it keeps modules wired automatically.

## Local development

Use `./run.sh` (or `make run`). It loads `.env`, starts Compose when present,
builds, runs, and watches source files in dev mode. `make dev-up`, `dev-down`,
`dev-logs`, and `dev-reset` manage infrastructure. Optional Compose profiles:
`--profile tools` (Adminer) and `--profile mail` (mail catcher).

## Feature set of this project

- auth: yes (go-auth)
- crud library: yes (go-crud, ready to use)
- example entity: yes (posts module)
- files: yes (go-file)
- pipes: yes (go-pipe + embedded UI)
- bots: yes (go-bot + embedded UI; set ENABLE_BOT=true to activate)
- swagger: yes

- **Publish an upstream issue for workarounds.** If a change needs a workaround
  that the libraries or the generator should support natively (new params on
  existing components, app-local copies of shared primitives, duplicated
  helpers, or a custom endpoint that belongs in a library), open an issue at
  https://github.com/nigussolomon/go-util/issues with a minimal reproduction
  and proposed API. Do not ship the workaround as the permanent solution.
