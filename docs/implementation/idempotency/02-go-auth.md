# Phase 2 — `go-auth` replay protection and auth-specific idempotency

**Status: in progress.** Atomic delivery cooldown claims and one-time OTP,
verification, and password-reset consumption are implemented. Token-response
replay remains follow-up work in this phase. The durable shared rate-limit
store is implemented in [`../auth-rate-limits/`](../auth-rate-limits/README.md);
per-principal limits and application wiring there remain planned.

## Objective

Prevent duplicate security-sensitive operations while preserving anti-enumeration,
token rotation, and credential confidentiality.

## Operation matrix

| Operation | Approach |
|---|---|
| Register | optional idempotency; duplicate identity remains a domain conflict |
| Password-reset request | semantic dedupe by user + reset window; same public response |
| Password-reset completion | one-time token consumption, not response replay |
| Email verification | one-time code/token consumption |
| OTP request | cooldown and delivery dedupe |
| OTP login | one-time challenge consumption |
| MFA enrollment | transactionally bind one challenge to one account |
| API-key creation | idempotent only when explicitly requested; secret returned once |
| Login | do not replay token responses by default |
| Refresh | refresh-token rotation/reuse detection remains authoritative |
| Logout/revoke | naturally idempotent by target state |

## Capability design

Keep auth-specific state in `go-auth` rather than using generic CRUD response
storage. Add operation-specific options for:

- OTP send cooldown;
- reset/verification token consumption;
- API-key creation dedupe;
- session revocation dedupe;
- login and recovery rate limits.

Every challenge needs a unique challenge ID, purpose, principal, expiration,
attempt count, consumed timestamp, and delivery-attempt identity.

## Scaling controls

- O(1) API-key lookup by deterministic hash;
- distributed per-IP and per-principal rate limits;
- bounded login-attempt counters;
- single-flight refresh handling per session;
- short-lived caches only for revocation/configuration reads;
- no plaintext secret or token in idempotency records.

## Tests

- OTP retries do not send duplicates inside the cooldown;
- a code can be consumed once;
- reset completion cannot be replayed;
- refresh-token replay is rejected;
- API-key secret is returned only to the original successful call;
- anonymous reset requests have identical public responses;
- rate limits work across two service instances;
- store failure follows the configured fail-closed policy.

## Exit criteria

- Auth replay protections are operation-specific.
- No access/refresh token is replayed from generic response storage.
- Abuse controls remain enabled by default.
- Security tests and E2E auth flows pass.
