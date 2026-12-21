# Agent rules for go-util-demo

Read `skill.md` in this directory for the full contract.

- Services are constructed in `internal/app/registry.go` — never in `app.go`.
- Routes live in `internal/routes/<group>.go` — never in a controller.
- One folder per controller under `internal/app/modules/<name>/`: service,
  controller, and `<name>.dto.go` in separate files.
- DTOs belong only in `<name>.dto.go`; run `make zod` for frontend schemas.
- Add modules from hand-written Go models with `./tools/gen module ./internal/model/<name>.go`;
  never hand-write a controller, service, route, or DTO file.
- Library option builders live in `internal/app/util-config/`.
- Notification features come from `go-notify`; enable with `--with-notify` and
  configure only in `internal/app/util-config/config_notify.go`. Never
  hand-write notify routes in a generated project.
- `internal/app/modules/*` must not import `internal/routes` or `internal/app`.
- Swagger annotations stay in the controller file.
- Regenerate, don't hand-edit: `go.sum` and `docs/docs.go` are tool output.
- Development may use additive GORM `AutoMigrate`; production uses namespaced
  versioned migrations through `libs/go-migrate`.
- **Strict consumer migration rules:**
  - Keep `internal/config/migrations.go` as a thin registry (holding `Version: 1`
    baseline) and put each v2+ migration in its own file under
    `internal/migrations/` (e.g. `0002_<name>.go`), registered explicitly in
    `internal/migrations/steps.go` (`func Steps() []migrate.Step`) — never use
    `init()` auto-registration.
  - Never edit a released migration step or change its `Fingerprint` (never tie
    fingerprints to library/generator release versions). Always add a new
    `Version` with a descriptive, stable fingerprint.
  - When adding a new module with `./tools/gen module`, also add a new v2+
    migration step calling `migrate.Baseline(db, &model.<NewModel>{})` so
    existing production databases (which already applied v1) create the table.
  - Keep `Up` transaction-safe and dialect-safe (SQLite in tests, Postgres in
    prod): avoid non-transactional DDL like `CREATE INDEX CONCURRENTLY` inside
    `migrate.Run`, and freeze local structs or use explicit SQL in v2+ steps
    instead of referencing mutable live models.
  - Update `internal/config/migrations_test.go` for every new step, testing both
    fresh databases and upgrading from an already-applied prior version.
- Standalone generation creates `.gitignore` and an initial commit; use `--no-git` to skip.
- Client is Bun-only: apps consume `@workspace/api`, `@workspace/auth`, `@workspace/ui`, and `@workspace/schemas`.
- No direct `fetch` in apps; all integrations are RTK Query slices in `packages/api`.
- Sessions are httpOnly cookies; never store tokens in JS or `localStorage`.
- The sidebar config lives in `clients/apps/web/src/config/sidebar.tsx`; keep the dashboard page empty.
- Admin pages use the shared `DataTable`; put column config in pages, server search in `@workspace/api`.
- Zod schemas in `clients/packages/schemas` are generated; never hand-edit them.
- When adding a module: service → controller → registry field → route file.

- **Publish an upstream issue for workarounds.** If a change needs a workaround
  that the libraries or the generator should support natively (new params on
  existing components, app-local copies of shared primitives, duplicated
  helpers, or a custom endpoint that belongs in a library), open an issue at
  https://github.com/nigussolomon/go-util/issues with a minimal reproduction
  and proposed API. Do not ship the workaround as the permanent solution.
