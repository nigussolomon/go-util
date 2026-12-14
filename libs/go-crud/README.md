# go-crud

Generic Gin + GORM CRUD engine with allowlisted filtering/sorting, offset & cursor pagination, ownership scoping, relation resolution, status & approval pipelines, and `go-audit` integration.

## Security & Robustness Highlights
- Filter fields require explicit `AllowedFilters`; `AllowedSortFields` fails closed to the primary key when empty.
- `PATCH` updates restrict unmarshaling to `UpdateDTO` fields and validate `StatusPipeline` transitions against pre-update state.
- Multi-step operations (`Create` + approval, `ChangeStatus`, `transitionApproval`, `RequestModification`) execute atomically in DB transactions with request `context.Context` propagation.
- `AuditService` implements both `goaudit.Sink` and `goaudit.BatchSink` (`CreateInBatches`) and caps `AuditLogQuery.Limit` at 100.
- HTTP cursor pagination supports page 1 via `?cursor=` or `?pagination=cursor`, with deterministic `(timestamp, id)` ordering for UUID cursors.

## Idempotent creates

Create mutations can opt into durable, transactionally completed idempotency:

```go
service := gocrud.New[Post, CreatePostDTO, UpdatePostDTO](db, gocrud.Options[Post]{
    Idempotency: gocrud.IdempotencyOptions{
        Required: true,
        Store:    gocrud.GORMIdempotencyStore{},
    },
})
if err := gocrud.MigrateIdempotency(db); err != nil {
    panic(err)
}
```

Clients send an `Idempotency-Key` header. The request fingerprint is scoped to
the authenticated principal, method, route, and canonical JSON body. Reusing a
key replays the original entity result; changing the request returns a conflict.
Reservation, entity creation, and completion commit in one GORM transaction.
PATCH, DELETE, status, and approval operations remain opt-in until their
operation-specific semantics are enabled.
