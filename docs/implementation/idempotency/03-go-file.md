# Phase 3 — `go-file` upload and object-operation idempotency

**Status: in progress.** Upload initialization replay, compare-and-set
completion, bounded abandoned-session cleanup, and per-user quotas are
implemented on the existing pending `File` session. Multipart parts, object-part
cleanup, and storage-backed E2E coverage remain deferred.

## Objective

Make file uploads resumable and safe under client retries without storing file
contents in an idempotency table.

## Identity model

Use these identities:

- upload session ID for initialization and completion;
- `(upload session ID, part number, checksum)` for multipart parts;
- `(tenant/user, object ID, operation)` for metadata mutations;
- content hash for optional content-addressed deduplication.

## Operations

### Upload initialization

Repeated initialization with the same client key and same metadata returns the
existing upload session. A changed checksum, size, MIME type, or object scope is
a conflict.

### Multipart parts

Uploading the same part again with the same checksum is successful and returns
the existing part metadata. A different checksum for the same part number is a
conflict.

### Completion

Completion is a compare-and-set operation:

```text
open → completing → completed
                 ↘ failed
```

Only one completion may publish the object and create metadata. Repeated
completion returns the final object metadata.

### Delete and metadata updates

Delete should be naturally idempotent for an authorized owner. Metadata updates
require a version or idempotency key to prevent lost updates.

## Scaling controls

- stream uploads; never buffer entire objects in memory;
- enforce per-user and per-tenant quotas;
- bound concurrent multipart operations;
- expire abandoned upload sessions;
- clean orphaned object parts;
- verify checksums server-side;
- use bounded S3 retries with context deadlines;
- keep presigned URLs short-lived.

## Tests

- repeated initialization returns one session;
- multipart part retries do not duplicate parts;
- checksum mismatch is rejected;
- concurrent completion publishes one object;
- abandoned sessions are cleaned;
- unauthorized replay cannot access another user's object;
- large objects do not enter idempotency response storage;
- S3 transient failures are retried safely.

## Exit criteria

- Upload initialization and completion are idempotent.
- Multipart retries are checksum-safe.
- Cleanup and quota behavior are observable.
- Real MinIO/RustFS E2E tests pass.
