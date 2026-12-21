# `go-util-gen` — Project & Module Generator

`go-util-gen` scaffolds complete, production-ready **Go (Gin + GORM)** backends — with an optional **Bun + Vite + React** client monorepo (Admin + Web portals) — wired with the [`go-util`](../../README.md) libraries out of the box.

You don't need to know the internals of `go-util` to get started. Pick a preset, run one command, and start writing your domain models.

---

## Quick Start

### 1. Generate a new app

Run directly with `go run` (no global install needed):

```bash
go run github.com/nigussolomon/go-util/cmd/go-util-gen@v0.1.57 new \
  --preset full \
  --module github.com/your-org/my-app \
  --title "My App" \
  my-app
```

Or install the CLI once:

```bash
go install github.com/nigussolomon/go-util/cmd/go-util-gen@v0.1.57
go-util-gen new --preset full --module github.com/your-org/my-app my-app
```

### 2. Run the backend + local services

```bash
cd my-app
make run
```

`make run` (powered by `./run.sh`) automatically:
1. Copies `.env.example` → `.env` on first run.
2. Starts local Docker services (`docker-compose.yml`: PostgreSQL, MinIO, OTLP Collector, Prometheus).
3. Runs `go mod tidy`, builds the API, and starts it on `http://localhost:3000` with auto-reload in `APP_ENV=dev`.

### 3. Run the client portals (Admin & Web)

```bash
make client-install
make client-dev
```

- **Admin portal:** `http://localhost:5199`
- **Web portal:** `http://localhost:5200`
- **Swagger UI:** `http://localhost:3000/swagger/index.html`
- **go-pipe UI** *(also linked under **Pipelines** in the Admin sidebar)*: `http://localhost:5199/api/pipes/ui/`
- **go-bot UI** *(also linked under **Bots** in the Admin sidebar when `ENABLE_BOT=true`)*: `http://localhost:5199/api/bots/ui/`
- **Dev admin login** *(when `SEED_DEMO_DATA=true`, default in dev)*: `admin@example.com` / `password123`

---

## What You Get Out of the Box

Every generated app includes:

- **Authentication & RBAC (`go-auth`)**: Register, login, refresh, logout, httpOnly cookie sessions (single or multi-session), roles & permissions, API keys, OTP login, MFA, password reset, email verification, Google OAuth, admin impersonation, and rate limiting (in-memory or shared GORM DB store).
- **Standardized Errors (`go-error`)**: Consistent localized JSON error envelopes across all routes.
- **Audit Trail & Live Observability (`go-audit`)**: Structured logs, secret redaction, OpenTelemetry metrics exported to OTLP/Prometheus, and a real-time **Live Observability** dashboard over SSE (`/api/observability/stream`).
- **Optional modules** (toggled via presets or `--with-*` flags):
  - **Files (`go-file`)**: S3/MinIO presigned uploads, checksum verification, per-user quotas, abandoned upload cleanup, and entity attachments.
  - **Notifications (`go-notify`)**: FCM push, SMTP email (also wired for auth OTP/reset emails when SMTP is configured), durable background workers, and WebSocket streaming.
  - **Data Pipelines (`go-pipe`)**: Declarative REST/DB/CSV connectors, transforms, isolated pipe namespaces, and an embedded Pipelines UI.
  - **Bots (`go-bot`)**: Multi-bot webhook routing, durable update queue, encrypted tokens, management/ops API, and an embedded Bots UI.
  - **Swagger (`--with-swagger`)**: Merged OpenAPI 2.0 docs at `/swagger/index.html`.
  - **Client Monorepo (included by default)**: Bun + Turborepo workspace with `apps/admin`, `apps/web`, and shared `@workspace/api` (RTK Query), `@workspace/auth`, `@workspace/schemas` (Zod), `@workspace/ui` (shadcn/ui), and `@workspace/theme`.

---

## Commands Overview

Every generated project includes a pinned wrapper at `./tools/gen` so teammates and CI always run the exact same generator version.

| Command | Purpose |
|---|---|
| `go-util-gen new [flags] NAME` | Scaffold a new project |
| `./tools/gen module ./internal/model/order.go` | Generate a full CRUD resource (Go + RTK Query + Zod) from a GORM model |
| `./tools/gen ./internal/model/order.go` | Shorthand for `./tools/gen module ./internal/model/order.go` |
| `./tools/gen client` | Add the Bun/Vite client monorepo to a project created with `--no-client` |
| `./tools/gen zod` | Regenerate TypeScript Zod schemas from `*.dto.go` files |

---

## Google and Telegram identity

- Google OAuth is opt-in through `GOOGLE_CLIENT_ID` and `GOOGLE_CLIENT_SECRET`.
  The callback, login/register buttons, account linking, and public auth config
  are generated.
- Telegram Mini App authentication uses the bot registry in `go-bot`; it does
  not duplicate Telegram bot tokens in auth environment variables.
- Telegram login requests should include `botId` when multiple enabled Telegram
  bots exist. A single enabled bot may be selected automatically.
- Telegram initData is verified before identity linking; raw initData is never
  persisted.

---

## Presets & Feature Flags (`new`)

### Presets

| Preset | Included features |
|---|---|
| `--preset full` | Auth, `go-crud` library (no demo entity), Files (`go-file`), Notifications (`go-notify`), Pipelines (`go-pipe`), Bots (`go-bot`), Swagger, and Client monorepo |
| `--preset minimal` | Auth, Audit/Observability, and Client monorepo (no Files, Notify, Pipes, Bots, or Swagger) |
| *(no preset)* | Same as `minimal`; compose any individual `--with-*` flags |

Individual `--with-*` flags always override the preset, so you can do e.g. `--preset full --with-pipes=false` or `--preset minimal --with-files --with-swagger`.

### All `new` Flags

| Flag | Default | Description |
|---|---|---|
| `--module` | `github.com/example/<NAME>` | Go module path written to `go.mod` |
| `--title` | Derived from `<NAME>` | Human-readable title for README, Swagger, and Admin/Web UI |
| `--preset` | `""` | `full` or `minimal` |
| `--db` | `postgres` | Database driver: `postgres` or `sqlite` |
| `--with-files` | `false` (`true` in `full`) | Include `go-file` (S3/MinIO uploads, quotas, cleanup) |
| `--with-notify` | `false` (`true` in `full`) | Include `go-notify` (FCM push, SMTP email, durable workers) |
| `--with-pipes` | `false` (`true` in `full`) | Include `go-pipe` (data pipelines + embedded UI + Admin sidebar link) |
| `--with-bots` | `false` (`true` in `full`) | Include `go-bot` (multi-bot webhooks + embedded ops UI) |
| `--with-swagger` | `false` (`true` in `full`) | Include Swagger UI at `/swagger/index.html` |
| `--no-client` | `false` | Skip generating the `clients/` Bun/Vite monorepo |
| `--out` | `<NAME>` | Output directory |
| `--force` | `false` | Allow overwriting existing files |
| `--dry-run` | `false` | Print files that would be created without writing anything |
| `--no-git` | `false` | Skip `git init` and the initial commit |
| `--manifest` | `""` | Regenerate from an existing `go-util-gen.yaml` |
| `--libs-version` | `v0.1.22` | Version pinned for `go-util` libraries in `go.mod` |
| `--gen-version` | `v0.1.57` | Generator version pinned in `./tools/gen` |
| `--local-libs-dir` | `""` | Emit local `replace` directives pointing to a local `go-util/libs` checkout |

### Common Recipes

```bash
# 1. Full-stack SaaS app (Postgres + Auth + Files + Notify + Pipes + Swagger + Admin/Web)
go-util-gen new --preset full --module github.com/acme/billing --title "Acme Billing" billing

# 2. API-only backend with Postgres, Files, and Swagger (no frontend)
go-util-gen new --no-client --with-files --with-swagger --module github.com/acme/api acme-api

# 3. Lightweight local SQLite prototype (no Docker required)
go-util-gen new --preset minimal --db sqlite --module github.com/acme/proto proto

# 4. Preview files before creating anything
go-util-gen new --preset full --dry-run my-app
```

---

## Adding Resources (`module`)

To add a new CRUD resource to your generated app, **write only the GORM model struct** and let `./tools/gen module` generate the rest.

### 1. Create a model file (e.g. `internal/model/order.go`)

Add optional `@gen:*` annotations above your struct:

```go
package model

import (
	"time"
	"gorm.io/gorm"
)

// @gen:resource orders
// @gen:owner authorId
// @gen:filters status,currency
// @gen:sorts createdAt,totalCents
// @gen:table orders
type Order struct {
	ID         uint           `gorm:"primaryKey" json:"id"`
	AuthorID   uint           `gorm:"index" json:"authorId"`
	Title      string         `json:"title"`
	Status     string         `gorm:"index" json:"status"`
	Currency   string         `json:"currency"`
	TotalCents int64          `json:"totalCents"`
	Notes      string         `json:"notes,omitempty"`
	Internal   string         `json:"-"` // excluded from DTOs
	CreatedAt  time.Time      `json:"createdAt"`
	UpdatedAt  time.Time      `json:"updatedAt"`
	DeletedAt  gorm.DeletedAt `gorm:"index" json:"deletedAt,omitempty"`
}
```

#### Supported `@gen:*` annotations

| Annotation | Example | What it configures |
|---|---|---|
| `@gen:resource` | `orders` | API route (`/api/orders`), package name, and permission prefix (`orders.*`). Defaults to pluralized struct name. |
| `@gen:owner` | `authorId` | Enables ownership enforcement (`EnforceOwnership: true`) and `/api/<resource>/mine`. |
| `@gen:filters` | `status,currency` | Allowlisted query filter fields (`?status=paid`). |
| `@gen:sorts` | `createdAt,totalCents` | Allowlisted sort fields (`?orderBy=createdAt&orderDirection=desc`). |
| `@gen:table` | `orders` | Database table name. Defaults to resource name. |

Read-only fields (`ID`, `CreatedAt`, `UpdatedAt`, `DeletedAt`) and `json:"-"` fields are automatically excluded from `Create*DTO` and `Update*DTO`. Fields with `omitempty` become optional in `Create*DTO`.

### 2. Run the module generator

```bash
./tools/gen module ./internal/model/order.go
```

Flags for `module`:
- `--project DIR` (default `.`): project root containing `go-util-gen.yaml`
- `--force`: replace an existing module with the same name
- `--dry-run`: preview files without writing

### 3. Safe by design — your edits are never overwritten

`./tools/gen module` **only** writes/updates generator-owned files:
- `internal/app/modules/orders/` (`orders.dto.go`, `order.service.go`, `order.controller.go`)
- `internal/routes/orders.go`
- `internal/app/registry_modules_gen.go` (controller wiring + permissions)
- `internal/routes/routes_modules_gen.go` (route mounting)
- `internal/config/database_modules_gen.go` (AutoMigrate registration)
- `go-util-gen.yaml` (records the module in your project manifest)
- When `clients/` is enabled:
  - `clients/packages/api/src/endpoints/orders.ts` (typed RTK Query hooks using `@workspace/schemas` + idempotency headers)
  - `clients/packages/api/src/endpoints/generated.ts` (re-exports all generated modules)
  - `clients/packages/schemas/src/orders.ts` (Zod schemas)

Your hand-edited files (`registry.go`, `deps.go`, `database.go`, `seed.go`, `config.go`, `README.md`, and `clients/apps/*`) are **never touched**.

---

## Database migrations

Every generated project includes `internal/config/migrations.go` and calls library
`MigrateContext` functions at startup:

- `go-migrate` owns the shared tracking table and namespaced, checksummed,
  locked version runner.
- Libraries own their baseline migrations; the app owns application baseline
  migrations.
- Development may use GORM `AutoMigrate` as an additive convenience.
- Production is versioned-migration-only: AutoMigrate is not called outside
  development.
- Destructive changes and data backfills must be added as new versioned steps;
  never edit an applied step or change its `Fingerprint` on library/generator
  releases.

Library migrations and app migrations are namespaced independently, so library
and application version numbers cannot collide.

### Adding consumer migrations (`Version >= 2`)

Keep `internal/config/migrations.go` as a thin manifest (retaining `Version: 1`
baseline so it can call package-private `baselineGeneratedModules(db)`) and put
each new migration in its own file under `internal/migrations/`:

```text
internal/
  config/
    migrations.go          # v1 baseline + appends migrations.Steps()
  migrations/
    steps.go               # explicit ordered slice: func Steps() []migrate.Step
    0002_add_orders.go     # one file per migration step
```

- **No `init()` auto-registration:** list every step explicitly in `steps.go`.
- **New generated modules need a v2+ step:** `./tools/gen module` updates
  `baselineGeneratedModules(db)` for fresh installs only; add a new step
  calling `migrate.Baseline(db, &model.<NewModel>{})` for existing production
  databases.
- **Freeze structs or use explicit SQL in v2+ steps** rather than referencing
  mutable live structs in `internal/model/`.
- **Keep `Up` transaction-safe and dialect-safe** (SQLite in tests, Postgres in
  production; avoid `CREATE INDEX CONCURRENTLY` inside `migrate.Run`).
- **Update `internal/config/migrations_test.go`** to verify both fresh DB runs
  and upgrading from an already-applied prior version.

---

## Adding the Client Later (`client`) & Regenerating Schemas (`zod`)

If you started with `--no-client`, you can add the full Bun/Vite monorepo at any time:

```bash
./tools/gen client
```

This adds `clients/`, generates RTK Query endpoints for every module already listed in `go-util-gen.yaml`, and generates Zod schemas into `clients/packages/schemas/src/`.

If you edit any `*.dto.go` file later, refresh the TypeScript Zod schemas with:

```bash
make zod
# or directly:
./tools/gen zod --dir ./internal/app/modules --out ./clients/packages/schemas/src
```

---

## Generated Project Layout & `Makefile`

```text
my-app/
├── main.go                           # HTTP server & graceful shutdown
├── run.sh                            # Local runner (env, Docker, build, dev watch)
├── Makefile                          # Common dev/build/check targets
├── go-util-gen.yaml                  # Project manifest (source of truth)
├── docker-compose.yml                # Postgres, MinIO, OTLP Collector, Prometheus, Mailpit
├── tools/gen                         # Version-pinned generator wrapper
├── internal/
│   ├── config/
│   │   ├── config.go                 # Environment loading & fail-fast prod validation
│   │   ├── database.go               # DB open + core migrations
│   │   └── database_modules_gen.go   # Auto-generated module migrations (DO NOT EDIT)
│   ├── model/                        # Your hand-written GORM structs
│   ├── app/
│   │   ├── app.go                    # Gin router, middleware, telemetry, workers
│   │   ├── registry.go               # Service & controller construction
│   │   ├── registry_modules_gen.go   # Auto-generated module wiring (DO NOT EDIT)
│   │   ├── seed.go                   # Idempotent role & bootstrap admin seeding
│   │   ├── util-config/              # Per-library configuration (auth, bot, files, notify, pipe)
│   │   └── modules/<resource>/       # Generated DTOs, service, controller per resource
│   └── routes/
│       ├── deps.go                   # Route dependencies & registration
│       └── routes_modules_gen.go     # Auto-generated module routes (DO NOT EDIT)
└── clients/                          # Bun + Turborepo monorepo (when enabled)
    ├── client.config.json            # Brand name, theme, feature flags, portals
    ├── apps/admin/                   # Admin portal (port 5199)
    ├── apps/web/                     # User portal (port 5200)
    └── packages/                     # @workspace/{api,auth,schemas,theme,ui}
```

### Everyday `Makefile` commands inside a generated project

| Command | What it does |
|---|---|
| `make run` | Loads `.env`, starts Docker services, builds and watches the API |
| `make dev-up` / `make dev-down` | Start or stop Docker Compose services |
| `make dev-reset` | Drop & recreate the local database (or delete `local.db` on SQLite) |
| `make client-install` | Install client workspace dependencies with Bun |
| `make client-dev` | Run Admin (`:5199`) and Web (`:5200`) dev servers via Turborepo |
| `make client-check` / `make client-build` | Typecheck or build all client apps |
| `make zod` | Regenerate Zod schemas from `*.dto.go` |
| `make swagger` | Regenerate Swagger docs (requires `swag` CLI) |
| `make check` | `go mod tidy`, `swagger`, `go vet`, `go test`, `go build` |

---

## Environment Variables & Production Checklist

See `.env.example` in your generated project for the complete list. Key settings to review before deploying outside `APP_ENV=dev`:

- **Required in production (`APP_ENV=production`)**:
  - `DATABASE_DSN` — PostgreSQL connection string (startup fails fast if empty).
  - `JWT_SECRET` & `REFRESH_TOKEN_SECRET` — at least 32 bytes each (startup fails fast if shorter).
- **Admin seeding**:
  - Roles (`admin`, `user`, `api`) are always converged on startup.
  - The demo `admin@example.com` / `password123` account is **never** created unless `SEED_DEMO_DATA=true`.
  - To bootstrap an initial admin in production, set `SEED_ADMIN_EMAIL` and `SEED_ADMIN_PASSWORD` (then remove them after first boot if desired).
- **Multi-instance scaling**:
  - Set `AUTH_RATE_LIMIT_STORE=gorm` (and optionally `AUTH_RATE_LIMIT_ON_STORE_ERROR=closed`) to share auth rate limits across replicas.
  - Set `REQUIRE_CREATE_IDEMPOTENCY=true` if all CRUD `POST` creates must require an `Idempotency-Key` header.
- **Notifications & Auth Emails (`--with-notify`)**:
  - Set `NOTIFY_ENABLED=true` plus `SMTP_HOST`, `SMTP_PORT`, and `SMTP_FROM_ADDRESS` (and optional `SMTP_USER`/`SMTP_PASS`). When SMTP is configured, auth OTP and password-reset emails are sent automatically through `go-notify`.
  - Set `NOTIFY_WORKERS_ENABLED=true` to enable durable background delivery with retries.
  - For local email testing, run `docker compose --profile mail up -d` and open Mailpit at `http://localhost:8025`.
- **Observability**:
  - Set `OTEL_EXPORTER_OTLP_ENDPOINT` (e.g. `http://localhost:4318`) and `PROMETHEUS_URL` (e.g. `http://localhost:9090`) to power live SSE + Prometheus metrics in the Admin **Observability** page.
