# go-util canonical engineering guide

This is the repository-wide guide for extending `go-util`, adding libraries, and
troubleshooting changes. More specific `AGENTS.md` files and directory `skill.md`
files add rules for their subtree.

## Repository shape

`go-util` is a Go workspace of independently installable modules:

```text
libs/go-error       shared error envelope and localization
libs/go-audit       audit capture, structured logging, OTEL metrics
libs/go-auth        authentication, sessions, RBAC, API keys, OTP
libs/go-crud        generic GORM CRUD, ownership, pipelines, audit
libs/go-file        S3-compatible files and presigned URLs
libs/go-notify      email, push, notification history and streaming
libs/go-pipe        source connectors, transforms, durable pipeline runs
libs/go-migrate     shared versioned, namespaced GORM migration runner
libs/go-bot         multi-bot webhooks, durable update queue, management API and UI
app/                runnable demo/reference API
app/clients/        demo Bun/Vite admin and user portals
cmd/go-util-gen/    project generator and source templates
e2e/                black-box verification module
db/                 local PostgreSQL/MinIO support
docs/requirements/  durable package and app specifications
```

Every library is a separate Go module. `go.work` is for local development only;
library dependencies must be declared in the library's own `go.mod`. The root
has no `go.mod`, so use the Makefile for workspace-wide commands.

## Source of truth

- Runtime behavior: library source and tests.
- Public package expectations: `docs/requirements/<package>.md`.
- Generated application behavior: `cmd/go-util-gen/templates/`.
- Demo application: generated output in `app/`, kept synchronized with `make gen`
  and checked with `make gen-check`.
- Go API guidance: `app/skill.md`.
- Client guidance: `app/clients/skill.md` and `app/clients/AGENTS.md`.
- Package-specific README files explain installation and public usage.
- Active cross-library implementation plans live under `docs/implementation/`
  and are split into reviewable phase documents.

Do not create long-lived implementation plans for work that has shipped. Capture
future behavior in a requirements document or a focused issue instead.

## Required workflow

Before changing code:

1. Read this file and the nearest subtree instructions.
2. Read the affected package README and requirements document.
3. Search for existing interfaces, options, routes, tests, and generator
   templates before introducing a new abstraction.
4. Decide whether the change belongs in a reusable library, the generator, or
   only the demo app.

After changing code:

```bash
gofmt -w <changed-go-files>
make check
make gen-check
```

Run additional gates when relevant:

```bash
make e2e            # API/auth/CRUD/file black-box behavior
make e2e-pipe       # go-pipe integration behavior
make e2e-bot        # go-bot webhook/queue/RBAC black-box behavior
make swagger-check  # changed annotations or routes
make ui-check       # changed go-pipe UI source/assets
make bot-ui-check   # changed go-bot UI source/assets
```

For client changes, use Bun only:

```bash
cd app/clients
bun run typecheck
bun run build
```

Never include `.opencode/` or local environment files in commits.

## Architecture rules

### Composition and generation

- **NEVER edit files under `app/` directly.** `app/` is generated output from
  `cmd/go-util-gen/templates/`. Always edit `libs/*`, `cmd/go-util-gen/`, or
  `cmd/go-util-gen/templates/` and regenerate with `make gen`. CI enforces this
  with `make gen-check`.
- Services belong in `internal/app/registry.go`.
- Process-level middleware, telemetry providers, and shutdown hooks may be
  initialized in `internal/app/app.go`.
- Routes belong in `internal/routes/<group>.go`.
- Generated modules come from hand-written models and the generator; do not
  hand-edit generated controllers, services, DTOs, or routes. Put hand-written
  indirect ownership (`FindMineQuery`), custom relations, status/approval
  pipelines, and lifecycle hooks in `<name>.custom.go` (created once and never
  overwritten by `--force`).
- Keep demo code and generator templates synchronized.
- Client apps use RTK Query through `@workspace/api`; never call `fetch` directly.
- Sessions use httpOnly cookies; never store tokens in JavaScript or
  `localStorage`.

### Library boundaries

- `go-error` owns stable client-safe error keys and the response envelope.
- `go-auth` owns identity, sessions, credentials, permissions, and auth-specific
  abuse controls.
- `go-crud` owns generic entity mutations, ownership, pagination, lifecycle
  pipelines, and transactional database behavior.
- `go-file` owns object-storage operations, upload sessions, checksums, and file
  ownership.
- `go-notify` owns notification delivery, provider retries, deduplication, and
  delivery state.
- `go-pipe` owns connector execution, checkpoints, leases, backpressure, and
  idempotent landing writes.
- `go-migrate` owns the versioned migration primitive: tracking, locks,
  checksums, baselines, and namespace isolation. It must not own domain tables.
- `go-bot` owns multi-bot webhook verification, durable update ingestion and
  deduplication, encrypted token storage, management/ops API, and embedded UI.
- `go-audit` observes actions and requests; it must not become the owner of
  business workflows.

Cross-cutting behavior should be embedded as a capability in the library that
understands its semantics. For example, CRUD idempotency belongs in `go-crud`,
OTP throttling belongs in `go-auth`, notification deduplication belongs in
`go-notify`, and upload resumability belongs in `go-file`. Avoid a catch-all
runtime package unless multiple libraries genuinely share the same contract.

### Migrations

- Library-owned tables are provisioned through versioned migrations in
  `libs/go-migrate`, not by implicit production `AutoMigrate` calls.
- Each library owns a namespaced baseline and exposes `MigrateContext`; the app
  also owns a namespaced baseline for consumer tables.
- GORM `AutoMigrate` may exist as a development convenience only for additive
  tables and columns. Production never uses it as the schema authority.
- Destructive changes, renames, type changes, constraints, and data backfills
  require a new versioned step. Never edit or reuse an applied step; publish a
  checksum-stable step and fail closed if drift is detected.
- Never change `Fingerprint` on a published step during routine library or
  generator releases; use descriptive, release-independent fingerprints for new
  steps (for example `"2026-12-21-add-orders-v1"`).
- Consumer application migrations (`Version >= 2`) must keep
  `internal/config/migrations.go` as a thin registry (holding `Version: 1`
  baseline so it can call `baselineGeneratedModules(db)`) and place each new
  migration in its own file under `internal/migrations/` (e.g.
  `0002_<name>.go`) wired through an explicit `Steps() []migrate.Step` function
  in `internal/migrations/steps.go` — never `init()` auto-registration.
- Adding a new generated module (`./tools/gen module`) updates
  `baselineGeneratedModules(db)` for fresh installs only; existing production
  databases already ran v1, so you MUST also add a new versioned step calling
  `migrate.Baseline(db, &model.<NewModel>{})`.
- Keep `Up` transaction-safe and dialect-safe (SQLite `:memory:` in tests,
  Postgres in production): prefer `db.Migrator()` or branch on
  `db.Dialector.Name()`, never run non-transactional Postgres DDL (such as
  `CREATE INDEX CONCURRENTLY`) inside `migrate.Run`, and freeze local model
  structs or use explicit SQL in v2+ steps rather than referencing mutable live
  domain models.
- Every new consumer migration step must update `internal/config/migrations_test.go`
  to cover both fresh databases and upgrading from an already-applied prior
  version (v1 -> v2+).

### Reliability and scaling

New distributed capabilities must:

- work across multiple application instances;
- use a durable or explicitly supplied store in production;
- define TTL, retry, lease, and cleanup behavior;
- propagate `context.Context` and honor cancellation;
- bound memory, concurrency, request size, and queue depth;
- distinguish retryable from permanent failures;
- expose structured logs and OpenTelemetry metrics;
- fail explicitly instead of silently falling back to process-local state.

Idempotency must use a scoped key and request fingerprint. A repeated key with a
different request is a conflict; a concurrent request is not a second execution.
For database mutations, reserve the key and commit the business result
transactionally whenever possible. External effects such as email or object
storage require provider-aware deduplication rather than a false exactly-once
claim.

## Observability

`go-audit` emits structured request completion logs and OpenTelemetry request
counters/histograms. The demo and generated projects export OTLP metrics to the
local collector, which exposes them to Prometheus. The admin UI calls the
application's authenticated `/api/observability/metrics` endpoint; browsers must
not query Prometheus directly.

When adding metrics:

- keep label cardinality bounded;
- never use user IDs, raw URLs, request bodies, or secrets as labels;
- return an explicit unavailable state when the backend is not configured;
- update both demo and generator configuration;
- update the admin API types/dashboard only through the shared client SDK.

## Security defaults

- Fail closed for authorization, ownership, and missing configuration.
- Never expose passwords, tokens, API-key secrets, cookies, SQL, stack traces, or
  raw provider responses.
- Hash high-entropy secrets for lookup; use slow password hashing for passwords.
- Validate routes, filters, sort fields, upload sizes, object names, and remote
  URLs against allowlists.
- Treat user-supplied identifiers as untrusted even after authentication.
- Add negative tests for unauthorized, cross-tenant, replay, and malformed input.

## Adding a new library

1. Create `libs/go-<name>/` with its own `go.mod`, package documentation,
   README, tests, and requirements document.
2. Keep the public API explicit: options, constructor, interfaces, errors, and
   lifecycle methods.
3. Add the module to `go.work` and the Makefile module list.
4. Add generator wiring only when generated applications should opt into it.
5. Add demo wiring, configuration, migrations, and local services only when the
   demo exercises the capability.
6. Add black-box coverage for every public route and security-sensitive path.
7. Update the root README, requirements index, generator skill, and relevant
   subtree instructions.
8. Run `make check`, `make gen-check`, and the relevant integration gates.

Do not add a workaround in the demo or client when the behavior belongs in a
library or generator. Open an upstream issue with a reproduction and proposed
API instead.
