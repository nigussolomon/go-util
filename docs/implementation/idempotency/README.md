# Idempotency implementation plan

This directory plans durable, multi-instance-safe idempotency capabilities
embedded in the library that understands each operation's semantics.

Phases 0–6 are implemented and covered by library tests, with demo, generator,
and client wiring included. Phase 7 tracks verification, rollout, and the
remaining operational work; deferred capabilities are called out in the
individual phase documents.

## Documents

| Phase | Document | Scope |
|---|---|---|
| 0 | [`00-contract.md`](./00-contract.md) | shared vocabulary, headers, fingerprints, state machine, errors |
| 1 | [`01-go-crud.md`](./01-go-crud.md) | transactional HTTP idempotency for database mutations |
| 2 | [`02-go-auth.md`](./02-go-auth.md) | auth-specific replay protection, throttling, and safe retries |
| 3 | [`03-go-file.md`](./03-go-file.md) | upload sessions, checksums, multipart idempotency, cleanup |
| 4 | [`04-go-notify.md`](./04-go-notify.md) | notification deduplication, delivery state, retries, and DLQ |
| 5 | [`05-go-pipe.md`](./05-go-pipe.md) | run deduplication, leases, checkpoints, and sink recovery |
| 6 | [`06-app-generator-client.md`](./06-app-generator-client.md) | demo/generator wiring, migrations, configuration, and client behavior |
| 7 | [`07-verification-rollout.md`](./07-verification-rollout.md) | tests, observability, rollout, migration, and operational gates |

## Design rule

These are separate capabilities, not one generic middleware forced onto every
library:

- `go-crud` owns mutation idempotency because it owns the database transaction.
- `go-auth` owns credential and token replay protection.
- `go-file` owns upload-session and checksum identity.
- `go-notify` owns business-event deduplication and provider delivery state.
- `go-pipe` owns run identity, worker leases, and checkpoint recovery.

Shared conventions from Phase 0 should be reused, but storage and transaction
implementations remain local to each library unless a later requirement proves
that a shared module is necessary.

## Non-goals

- Claiming exactly-once behavior for external providers.
- Adding an in-memory production fallback.
- Applying idempotency automatically to every `POST`.
- Persisting request bodies containing credentials or file contents.
- Making retries invisible when the original result is unknown.
