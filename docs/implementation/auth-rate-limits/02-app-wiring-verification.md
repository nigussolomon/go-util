# Phase 2 — application wiring, observability, and verification

**Status: implemented.** Demo and generated projects expose the store/failure
settings, gate the migration, run a bounded cleanup job, and export bounded
decision/cleanup metrics. Generator and app tests cover the wiring; the Postgres
integration test runs in the `e2e` workflow.

## Objective

Expose the durable store and cleanup job in the demo and generated projects,
observe failures safely, and prove multi-instance behavior end to end.

## Configuration

- Add `AUTH_RATE_LIMIT_STORE` with values `memory` (default) and `gorm`. Keep the
  default as `memory` so existing consumers and E2E determinism are unchanged.
- Add `AUTH_RATE_LIMIT_ON_STORE_ERROR` with `open` (default) and `closed`.
- Add per-principal limits to the demo/generator configuration only when the
  corresponding features are enabled; document each default in `.env.example`,
  `app/skill.md`, `cmd/go-util-gen/templates/skill.md.tmpl`, and
  `docs/requirements/go-auth.md`.
- Validate configuration at startup: fail closed on unknown values rather than
  silently falling back.

## Migrations and lifecycle

- Register `goauth.MigrateRateLimit(db)` in `app/internal/config/database.go`
  and `cmd/go-util-gen/templates/internal/config/database.go.tmpl`, gated by the
  `gorm` store selection so deployments that stay on `memory` do not create an
  unused table.
- Wire a bounded cleanup loop in the application process (not in the library):
  short batch size, configurable interval, `context.Context` cancellation, and
  graceful shutdown. The demo must run it only when the durable store is
  selected. Generated projects mirror the same wiring.
- Document the production recommendation to use a versioned migration instead
  of AutoMigrate.

## Observability

- Emit bounded counters/histograms for denials, store errors, and cleanup rows.
  Allowed labels: route/operation and store kind only. Never label by key, IP,
  identifier, or request body.
- Return an explicit unavailable state from the admin metrics endpoint when the
  chosen store is not configured, matching the existing observability contract.
- Structured logs use route and error category only.

## Verification

- Unit tests for key hashing, atomic increment/reset, cancellation, cleanup
  batches, and both failure policies.
- Integration test with two `goauth.Service` instances sharing one database:
  combined per-IP limit, combined per-principal limit, and expiry reset.
- Negative tests: store outage under both policies, spoofed forwarded headers,
  long/malformed keys, and no raw identifier in storage or logs.
- E2E: dedicated multi-instance auth abuse scenario; update the E2E manifest
  only by adding scenarios, never by weakening the coverage gate.
- Generator tests assert the config fields, migration registration, and
  documented defaults exist in generated output.

## Rollout

1. Ship the durable store and cleanup helper with no default change.
2. Enable `gorm` in the demo and generated projects behind the environment flag.
3. Opt selected deployments into `StoreErrorClosed` after reviewing denial
   metrics.
4. Enable per-principal limits on credential/reset/recovery routes last.

## Exit criteria

- `make check`, `make e2e`, `go-auth` race tests, and generator tests pass.
- Demo and generated source stay synchronized.
- No secret, raw key, or high-cardinality label enters logs, metrics, or audit.
