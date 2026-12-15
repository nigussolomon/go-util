# Phase 0 — durable shared rate-limit store

**Status: implemented.** `GORMRateLimitStore`, `RateLimitRecord`,
`MigrateRateLimit`, `CleanupExpiredRateLimits`, and `StoreErrorPolicy` are in
`go-auth`. The upsert/`RETURNING` behavior is verified against both the SQLite
driver used by the library tests and PostgreSQL via a gated integration test in
the demo module (run by the `e2e` CI workflow). Columns in the `DO UPDATE`
expressions are table-qualified because PostgreSQL treats unqualified names as
ambiguous with the `EXCLUDED` row.

## Objective

Provide a default `RateLimitStore` implementation that shares counters across all
replicas using the application's existing GORM database, without changing
behavior for consumers that do not opt in.

## Public API additions (proposed)

Keep `RateLimitStore` unchanged:

```go
type RateLimitStore interface {
    Allow(ctx context.Context, key string, limit int, ttl time.Duration) (bool, error)
}
```

Add to `go-auth`:

- `GORMRateLimitStore` with an optional `Now func() time.Time` for deterministic
  tests. It implements `RateLimitStore`.
- `RateLimitRecord` with a hashed key primary key, count, expiry, and timestamps.
  `TableName()` returns `auth_rate_limit_counters`.
- `MigrateRateLimit(db *gorm.DB) error`, mirroring `gocrud.MigrateIdempotency`,
  for additive AutoMigrate in development and an explicit versioned migration in
  production.
- `CleanupExpiredRateLimits(ctx, db, batchSize) (int64, error)` for bounded,
  observable reclamation of expired rows.

No change to `RateLimitOptions.Store` itself: assigning `&goauth.GORMRateLimitStore{}`
is the opt-in.

## Atomic counter algorithm

For one `Allow(ctx, key, limit, ttl)` call:

1. If `limit <= 0` or `ttl <= 0`, allow without touching storage (preserves
   current "disabled limit" semantics).
2. Hash the incoming key with SHA-256 and store the hex digest. The digest is the
   primary key; raw keys never reach the database or logs. Reject empty keys and
   cap input length before hashing.
3. Use a single database upsert on the hash key. On insert set `count = 1` and
   `expires_at = now + ttl`. On conflict, conditionally reset when
   `expires_at <= now`, otherwise increment `count`, preserving the existing
   expiry. Use `clause.OnConflict` with `clause.Assignments` and
   `clause.Returning` so the resulting count is read atomically in one statement.
4. Allow when the returned `count <= limit`; deny otherwise.

Use `db.WithContext(ctx)` and honor cancellation. Verify the upsert/`RETURNING`
combination against both PostgreSQL (production) and the SQLite driver already
used by the library tests; if a dialect lacks `RETURNING`, fall back to an
explicit transaction with a row lock plus select, never to a read-then-write
race.

Consequence to document: counters are fixed-window, not sliding-window. This
matches the current in-memory behavior and avoids per-request zset or scan
costs. The window boundary may allow slightly more than `limit` across a reset;
do not claim strict sliding-window semantics.

## Failure policy

Add an explicit option to `RateLimitOptions`, defaulting to the current
behavior:

- `OnStoreError StoreErrorPolicy` with values `StoreErrorOpen` (default) and
  `StoreErrorClosed`.

Rules:

- `StoreErrorOpen` keeps today's behavior: log the route and error, allow the
  request. Raw keys are never logged.
- `StoreErrorClosed` denies with the generic 401 and returns the error to the
  caller path for structured logging. There is no silent process-local fallback
  when a durable store was explicitly configured.
- The MFA recovery path currently degrades to a local limiter when its store
  errors. Keep that as the default for compatibility, but honor
  `StoreErrorClosed` by denying instead. Update the existing fallback tests to
  cover both policies.
- Store errors are a bounded, alertable signal: emit a counter labelled only by
  route and store kind. Never label by key, IP, or identifier.

## Cleanup and bounds

- `GORMRateLimitStore.Allow` does not scan or delete rows on the request path.
- `CleanupExpiredRateLimits` deletes expired rows in bounded batches and returns
  the number removed. The application owns scheduling (see Phase 2).
- Index `expires_at` so cleanup and conflict resolution stay cheap.
- Do not store request bodies, credentials, tokens, or un-hashed identifiers.

## Exit criteria

- The store is covered by `go-auth` unit tests, including concurrent callers
  under `-race` and expiry reset behavior.
- Two `Service` instances sharing one database enforce one combined limit.
- `make check` and `go-auth` race tests pass.
- Existing consumers that leave `Store` nil see no behavior change.
