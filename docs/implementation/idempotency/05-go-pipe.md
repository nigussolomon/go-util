# Phase 5 — `go-pipe` run identity, leases, and checkpoint recovery

**Status: in progress.** Explicit trigger IDs now deduplicate durable runs,
support lease expiry/reclamation, and expose the same behavior through the run
route's `Idempotency-Key` header. Per-batch checkpoint persistence and worker
pool recovery remain follow-up work.

## Objective

Ensure repeated triggers do not create duplicate active runs and that interrupted
pipeline work can resume without duplicating landed data.

## Run identity

A run key should include:

```text
pipeline ID + source identity + requested cursor/window + trigger ID
```

The caller may provide an explicit trigger ID. Scheduled and manual triggers
must generate deterministic identities before enqueueing.

## Run state

```text
queued → running → completed
                 ↘ failed
                 ↘ cancelled
```

Store worker lease, heartbeat, attempt, checkpoint, row counts, and safe error
category in the durable control plane.

## Execution rules

- only one active run owns a run key;
- expired leases can be reclaimed with compare-and-set;
- checkpoints are committed with landed batches where possible;
- sink identity keys make replayed batches idempotent;
- quarantine writes must not be repeated for the same record identity and reason;
- control/audit data remains durable even when the data plane is discarded.

## Scaling controls

- per-pipeline concurrency limit;
- global worker limit;
- connector page/batch size limits;
- source rate limits;
- bounded transform memory;
- backpressure when the sink is slow;
- exponential retry for transient connector failures;
- cancellation and graceful shutdown.

## Tests

- duplicate trigger returns the existing run;
- concurrent workers cannot own one run;
- expired lease is recoverable;
- restart resumes from the last committed checkpoint;
- replayed source rows produce one landing row;
- partial failure preserves counts and quarantine;
- data-plane rebuild produces the same result;
- audit records remain action-only.

## Exit criteria

- Run-level idempotency and lease recovery work across processes.
- Existing identity-map/upsert behavior remains intact.
- `make e2e-pipe` and audit safety tests pass.
