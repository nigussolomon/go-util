# Phase 0 — idempotency contract and shared conventions

**Status: complete.** The stable error vocabulary is implemented in
`libs/go-error`; storage and operation behavior remain deferred to later phases.

## Objective

Define behavior before implementing library-specific storage. Every library must
use compatible terminology and safe HTTP semantics while retaining ownership of
its domain rules.

## Request contract

For HTTP mutations, accept:

```text
Idempotency-Key: <opaque client-generated value>
```

Rules:

- trim surrounding whitespace;
- reject an empty key;
- maximum length: 128 bytes;
- accept printable ASCII only;
- never generate a server key silently;
- treat the key as opaque and never log it in full;
- scope the key to authenticated principal, tenant, method, route, and operation;
- anonymous operations must use an endpoint-specific scope.

The key alone is not enough. Store a request fingerprint containing:

```text
HTTP method
normalized route pattern
authenticated principal / tenant
content type
canonical request payload
selected query parameters
```

Use SHA-256 for the fingerprint. Do not store raw credentials, tokens, file
contents, or unrestricted request bodies.

## State machine

```text
absent → pending → completed
                  ↘ failed/expired
```

`pending` must include an owner/lease and creation timestamp. A process crash
must not permanently block a key.

### Repeated request behavior

| Condition | Result |
|---|---|
| no key and route does not require one | execute normally |
| no key and route requires one | `400 IDEMPOTENCY_KEY_REQUIRED` |
| same scope/key/fingerprint, completed | replay the stored safe response |
| same scope/key, different fingerprint | `409 IDEMPOTENCY_CONFLICT` |
| same scope/key, pending and lease valid | `409` or `425 IDEMPOTENCY_IN_PROGRESS` |
| pending lease expired | reclaim only through an atomic compare-and-set |
| expired completed record | execute as a new request |

Replay must preserve the original status and safe response envelope. Never replay
`Set-Cookie`, access tokens, refresh tokens, passwords, or provider credentials.

## Storage contract

Each implementation needs equivalent operations:

```go
Begin(ctx, scope, key, fingerprint) (Decision, error)
Complete(ctx, reservation, result) error
Fail(ctx, reservation, result) error
ReclaimExpired(ctx, scope, key) error
```

The API must distinguish:

- new reservation;
- replay;
- conflict;
- active duplicate;
- unavailable store.

Storage unavailability must be explicit. The default production behavior is
fail-closed for routes marked `Required`; an optional route may continue only if
the application explicitly chooses a documented degraded mode.

## Transaction rule

For database mutations:

```text
BEGIN
  reserve idempotency key
  execute domain mutation
  persist response/result
COMMIT
```

Middleware alone cannot guarantee this because it cannot automatically join an
arbitrary GORM transaction. Library services must expose the transaction-aware
integration point.

## Metrics and audit

Every implementation emits bounded metrics:

- `idempotency.started`
- `idempotency.replayed`
- `idempotency.conflict`
- `idempotency.in_progress`
- `idempotency.expired_reclaimed`
- `idempotency.store_error`

Labels may include library, operation, and result class. Never use raw keys,
user IDs, request bodies, or arbitrary route values as labels.

Audit records describe the business operation once. A replay should reference
the original operation and must not create a second business mutation audit row.

## Phase 0 acceptance criteria

- Contract is reviewed by every affected library.
- Error keys and response behavior are stable.
- Fingerprint rules have table-driven tests.
- Replay redaction rules have tests.
- Lease expiry and concurrent reservation behavior are specified.
