# go-crud

Generic Gin + GORM CRUD engine with allowlisted filtering/sorting, offset & cursor pagination, ownership scoping, relation resolution, status & approval pipelines, and `go-audit` integration.

## Security & Robustness Highlights
- Filter fields require explicit `AllowedFilters`; `AllowedSortFields` fails closed to the primary key when empty.
- `PATCH` updates restrict unmarshaling to `UpdateDTO` fields and validate `StatusPipeline` transitions against pre-update state.
- Multi-step operations (`Create` + approval, `ChangeStatus`, `transitionApproval`, `RequestModification`) execute atomically in DB transactions with request `context.Context` propagation.
- `AuditService` implements both `goaudit.Sink` and `goaudit.BatchSink` (`CreateInBatches`) and caps `AuditLogQuery.Limit` at 100.
- HTTP cursor pagination supports page 1 via `?cursor=` or `?pagination=cursor`, with deterministic `(timestamp, id)` ordering for UUID cursors.
