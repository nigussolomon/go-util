# Phase 7 — verification, rollout, and operations

**Status: in progress.** Unit coverage, generator contract coverage, client
checks, and race-detector runs pass for the completed library capabilities.
The full E2E suite still requires local PostgreSQL/MinIO services, and
`make gen-check` retains pre-existing generated-app drift outside this change.

## Objective

Ship idempotency incrementally with proof of correctness and without silently
changing existing consumers.

## Test layers

### Unit tests

- key validation;
- canonical fingerprinting;
- state transitions;
- conflict detection;
- lease expiration;
- response redaction;
- retry classification.

### Library integration tests

Use real PostgreSQL where transactions, unique constraints, leases, or cleanup
are involved. Run concurrent callers with the race detector where practical.

### E2E tests

Add black-box scenarios for:

- repeated create;
- concurrent create;
- changed payload conflict;
- store outage;
- authorization on replay;
- file upload retry;
- notification duplicate event;
- pipe duplicate trigger and worker recovery.

### Generator tests

- generated project has the expected migration/config;
- generated client sends the key correctly;
- demo and generated source remain synchronized;
- no local fallback appears in generated code.

The generator test suite now asserts the migration, configuration flag, and
secure client key helper. Generated endpoint tests also cover the
`Idempotency-Key` header contract.

## Rollout stages

1. Add metrics and dry-run conflict detection.
2. Enable replay for selected low-risk endpoints.
3. Require keys for critical create/payment-like operations.
4. Enable transactional completion for database mutations.
5. Enable durable notification and pipeline deduplication.
6. Remove temporary compatibility/degraded paths only after adoption data is
   reviewed.

## Migration

Existing consumers must continue to work when idempotency is disabled. Schema
migrations must be additive and safe to run repeatedly. Cleanup jobs must be
bounded and observable before retention is shortened.

## Operational runbook

Document:

- how to inspect stuck pending records;
- how to reclaim an expired lease;
- how to replay a dead-letter notification;
- how to cancel a stuck pipeline run;
- how to rotate or purge old records;
- what metrics indicate a storage or provider outage.

Never provide a generic “delete the idempotency row” instruction without
describing the business risk of allowing the mutation to execute again.

## Final acceptance criteria

- All phases have passing unit and integration tests.
- Multi-instance concurrency is tested against durable storage.
- Metrics and logs contain no secrets or high-cardinality keys.
- Generated projects and the demo follow the same contract.
- Documentation and requirements describe enabled versus optional behavior.
- `make check`, `make gen-check`, applicable E2E suites, and client checks pass.
