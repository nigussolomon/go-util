# Phase 1 — per-principal limits with combined budgets

**Status: implemented.** `allowPrincipal` replaces the recovery-only helper,
`PrincipalLimits` opts operations in, and login/OTP/reset/recovery handlers
return the generic 401 when a principal limit fires. `mfa/recover` stays capped
by default; other operations are opt-in.

## Objective

Extend distributed limiting beyond client IPs to per-account identifiers for
credential, OTP, reset, and recovery endpoints, while preserving
anti-enumeration and avoiding victim lockout. This generalizes the existing
`allowMFARecover` pattern rather than adding a second store.

## Identity model

Use two independent scopes, both hashed before storage:

- per-client scope: `route + ":" + client IP`, keyed from `KeyGenerator` or
  `securityClientIP` for security-sensitive paths;
- per-principal scope: `operation + ":" + normalized identifier`, where the
  identifier is lower-cased and trimmed before hashing.

Never use raw email, phone, or user ID as a storage key or log field.

## Enforcement rules

1. Route middleware continues to enforce the per-client limit before the
   handler runs.
2. Per-principal limits are checked inside handlers after the identifier is
   parsed, via a shared helper such as `s.allowPrincipal(ctx, operation,
   identifier, c)`. `allowMFARecover` becomes a thin caller of that helper.
3. Both scopes must allow the request. A caller who rotates source IPs is capped
   by the principal budget; a caller who sprays many identifiers is capped by
   the per-client budget.
4. Per-principal budgets are deliberately higher than per-client budgets. Use an
   explicit multiplier (the existing MFA recovery multiplier is 5) so a victim
   can still authenticate from a different address while IP rotation is capped.
5. Only apply principal limits to endpoints whose responses are already generic
   (login, OTP login, reset, recovery). If a limit fires, return the same 401 as
   invalid credentials; never reveal whether the principal exists or which
   throttle was hit.
6. Honor `OnStoreError` from Phase 0 on these paths too.

## Options

Add `PrincipalLimits map[string]RateLimit` (or explicit fields) to
`RateLimitOptions`, keyed by operation (`login`, `otp/login`,
`password-reset/reset`, `mfa/recover`). Defaults reuse the existing
`MFARecover` constants so configuration remains compatible. Do not require
callers to provide a separate store: the same `RateLimitOptions.Store` backs all
scopes.

## Tests

- rotating client IPs cannot exceed the principal budget;
- two different principals from one IP are independently counted and still
  capped by the per-client budget;
- a principal limit never exposes account existence (identical response bodies);
- expired principal counters reset through the shared store;
- store outage obeys the configured `OnStoreError` policy;
- no raw identifier appears in the database, logs, or audit details.

## Exit criteria

- `allowMFARecover` and the new helper share one implementation.
- Per-principal limits are opt-in through configuration and default to the
  current recovery behavior.
- `make check`, `go-auth` race tests, and the E2E auth/abuse suite pass.
