# Phase 1 — `go-crud` transactional mutation idempotency

## Objective

Make generated and manually registered CRUD mutations safe to retry across
multiple API instances without duplicating database rows or lifecycle changes.

## Scope

Required first:

- `POST /{path}` create
- custom mutation handlers using the CRUD service

Opt-in after create is stable:

- `PATCH /{path}/:id`
- `DELETE /{path}/:id`
- status transitions
- approval transitions

Read endpoints do not use idempotency records.

## API design

Add an optional `IdempotencyOptions` block to `go-crud.Options` or
`RouteOptions`:

```go
type IdempotencyOptions struct {
    Required       bool
    TTL            time.Duration
    PendingTTL     time.Duration
    MaxResponseBytes int
    Store          IdempotencyStore
}
```

Keep the store interface in `go-crud` initially so consumers can provide a
PostgreSQL implementation without introducing a new umbrella module.

Route registration should allow per-operation policy:

```go
RouteOptions{
    Idempotency: map[Endpoint]IdempotencyOptions{
        Create: {Required: true},
    },
}
```

## PostgreSQL model

Create a library-owned table with:

- scope
- key
- request hash
- status
- lease owner
- lease expiry
- response status
- safe response headers
- response body or serialized result
- created/completed/expired timestamps

Use a unique index on `(scope, key)`. Add an expiration index for cleanup.
Response size must be bounded; large results should store a resource reference
and re-read the resource on replay.

## Transaction integration

Refactor mutation execution so the reservation and business mutation share the
same GORM transaction. The flow must be:

1. Validate authentication, ownership, permissions, and request body.
2. Compute the fingerprint.
3. Insert the pending record using the unique constraint.
4. Replay/conflict/return in-progress when insertion loses a race.
5. Run hooks and mutation in the same transaction.
6. Serialize the safe response.
7. Mark completed and commit.

If the transaction rolls back, the pending reservation must not remain
permanently active.

## Security rules

- Scope must include the authenticated principal and tenant when available.
- Ownership and permission checks happen before replay.
- A replay cannot bypass current authorization.
- Do not cache raw entity fields marked sensitive.
- Do not cache response headers that contain cookies or bearer credentials.

## Tests

- same key creates one row;
- same key returns the original response;
- same key with changed payload returns conflict;
- concurrent requests produce one mutation;
- failed transaction can be retried;
- expired pending lease can be reclaimed;
- unauthorized replay remains unauthorized;
- hooks and audit execute once;
- multi-instance behavior works against PostgreSQL;
- response-size limits are enforced.

## Exit criteria

- CRUD create is transactionally idempotent.
- Generated modules can opt in without custom middleware.
- `make check`, `make gen-check`, and PostgreSQL E2E tests pass.
- Admin metrics expose replay/conflict counts.
