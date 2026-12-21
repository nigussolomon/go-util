# Phase 6 — demo, generator, and client integration

**Status: in progress.** Demo and generated CRUD migrations/configuration now
wire the durable idempotency store, and the client SDK preserves secure keys
across file-upload initialization and confirmation retries. Full generated
project regeneration and operational dashboards remain follow-up work.

## Objective

Expose library capabilities consistently in the demo and generated projects
without putting business idempotency logic in application code.

## Demo and generated Go apps

Update both `app/` and `cmd/go-util-gen/templates/` for:

- configuration options and safe defaults;
- versioned library/app migration baselines, with development-only AutoMigrate convenience;
- cleanup jobs and graceful shutdown;
- route-level idempotency policy;
- local PostgreSQL/MinIO/OTLP/Prometheus services;
- environment examples;
- structured logs and metrics;
- generated README/skill guidance.

Generated projects should opt into idempotency explicitly in their manifest or
feature configuration. A consumer must be able to require it for critical
mutations without enabling it for every endpoint.

## Client SDK

The browser SDK should:

- generate a cryptographically random key per user intent;
- reuse the key only while retrying the same mutation;
- never reuse a key for a new form submission;
- preserve the key across network retries and page-level retry UI;
- surface conflict and in-progress responses distinctly;
- never query storage backends directly.

RTK Query endpoint helpers should own the header behavior. Pages should not
manually construct `Idempotency-Key` headers.

## Admin operations

Add operational views only after the backend contract is stable:

- replay count;
- conflicts;
- in-progress requests;
- expired reservations;
- store failures;
- queue/lease health for notify and pipe.

Do not expose raw keys, fingerprints, payloads, or secrets.

## Exit criteria

- Demo and generated apps have matching behavior.
- A freshly generated project builds, tests, and starts.
- Client retries do not duplicate supported mutations.
- Documentation identifies which operations require keys.
