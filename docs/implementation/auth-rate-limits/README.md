# Distributed auth rate-limit implementation plan

**Status: in progress.** Phases 0 (durable shared store and failure policy) and
2 (demo/generator wiring, cleanup, metrics, verification) are implemented.
Phase 1 (per-principal limits) remains planned.

## Why

`go-auth` already exposes `RateLimitStore` and an `Options.RateLimit.Store` seam,
but its default is a bounded in-memory fixed-window limiter. With N replicas the
effective limit is multiplied by N, so per-IP and per-account abuse controls
silently weaken as the service scales out. `LoginAttempts` is already DB-backed
with compare-and-set updates; the route-level and per-principal limiters are not.

## Scope

- a durable, shared counter store owned by `go-auth`, usable across replicas;
- per-IP plus per-principal limits on credential, OTP, reset, and recovery
  endpoints;
- an explicit failure policy for store outages instead of an implicit local
  fallback in production;
- bounded cleanup, observability, configuration, and verification.

## Design rules

- The store stays in `go-auth`. Do not introduce a catch-all runtime package or
  duplicate this state in the application.
- `go-auth` already depends on GORM, so the default durable store uses the
  application's existing database. A Redis or other backend can be supplied by
  consumers through the existing `RateLimitStore` interface; no new dependency
  is added to the library for this phase.
- Behavior is unchanged when `Options.RateLimit.Store` is nil: the existing
  in-memory limiter remains the default.
- Rate-limit keys can contain client IPs or identifiers. Hash keys before they
  reach storage or logs; never log the raw key.
- Store rows and in-memory fallback entries remain bounded. Expired counters are
  cleaned by an explicit, observable job, not by unbounded growth.
- Deny responses stay generic (the same 401 as failed login) so limits cannot be
  used to enumerate accounts or reveal which throttle fired.

## Documents

| Phase | Document | Scope |
|---|---|---|
| 0 | [`00-durable-store.md`](./00-durable-store.md) | atomic shared counters, migration, key hashing, failure policy, cleanup |
| 1 | [`01-principal-limits.md`](./01-principal-limits.md) | per-account keys, combined budgets, anti-enumeration safeguards |
| 2 | [`02-app-wiring-verification.md`](./02-app-wiring-verification.md) | config, migrations, cleanup jobs, metrics, tests, rollout |

## Non-goals

- Token-response replay or refresh single-flight; those belong to the separate
  replay-protection follow-up in `docs/implementation/idempotency/02-go-auth.md`.
- Claiming exact enforcement under untrusted proxy headers or extreme clock
  skew. Trusted proxy configuration remains the consumer's responsibility.
- Enabling the durable store by default in every generated project. Consumers
  opt in for multi-replica deployments.
- Storing raw identifiers, credentials, or request bodies in counter rows.
