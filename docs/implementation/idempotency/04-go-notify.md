# Phase 4 — `go-notify` delivery deduplication and durable retries

**Status: in progress.** Opt-in event IDs reserve durable notification records,
deduplicate delivered push/email events, reject changed payloads, and permit
retry after failed delivery. A bounded worker pool now leases queued/retryable
rows, classifies failures, dead-letters terminal deliveries, and supports
explicit replay and bounded retention. Per-recipient/tenant quotas and provider
circuit breakers remain deferred.

## Objective

Prevent duplicate email, push, and webhook deliveries while accepting that
external providers generally provide at-least-once semantics.

## Deduplication identity

Prefer a caller-supplied business event ID:

```text
tenant + event ID + channel + recipient + template/version
```

Do not deduplicate only by recipient and message text; two legitimate events can
have identical content.

## Delivery state

Persist:

- event ID and dedupe scope;
- channel/provider/recipient hash;
- payload/template version;
- status: queued, sending, delivered, retryable, permanent, dead-letter;
- attempt count and next attempt time;
- provider message ID;
- lease owner and lease expiry;
- last safe error category.

Provider payloads must be redacted or encrypted according to the channel.

## Worker behavior

1. Reserve a queued delivery with a lease.
2. Send with a provider-specific timeout.
3. Classify the result.
4. Mark delivered, schedule retry, or move to dead letter.
5. Release or expire the lease safely.

Retries require exponential backoff and jitter. A provider timeout may mean the
provider accepted the message; the dedupe key must protect the retry where the
provider supports it.

## Scaling controls

- bounded worker pool;
- per-provider concurrency limit;
- per-recipient and tenant quotas;
- circuit breaker for unhealthy providers;
- dead-letter retention and replay tools;
- batch insertion for queued events;
- metrics for queue depth, age, attempts, delivery, and drops.

## Tests

- identical business event is delivered once;
- different event IDs are both delivered;
- concurrent workers claim one delivery;
- lease expiry permits recovery;
- retryable and permanent provider errors diverge;
- dead-letter replay is explicit;
- secrets are absent from logs and audit;
- provider timeout behavior is documented.

## Exit criteria

- Notification deduplication is durable and multi-instance-safe.
- Delivery is explicitly documented as at-least-once.
- Worker recovery and dead-letter behavior are tested.
