# go-crud — Requirements

## Purpose

A generic CRUD engine for Gin + GORM. From a single typed configuration struct
you get `findAll`, `findOne`, `create`, `update`, `remove`, and — crucially — a
user-scoped **`GET /resource/mine`** endpoint plus **ownership enforcement** on
read/update/delete, along with filtering, sorting, offset + cursor pagination,
lifecycle hooks, status/approval pipelines, and audit logging.

Direct port of `@nest-util/nest-crud`.

## Dependencies

- `github.com/gin-gonic/gin`
- `gorm.io/gorm`
- `github.com/go-playground/validator/v10` (DTO validation)
- `github.com/nigussolomon/go-util/libs/go-error` (**required**)
- `github.com/nigussolomon/go-util/libs/go-auth` (optional — only for ownership/current-user
  resolution; the service degrades gracefully without it)

## Configuration surface

```go
type Options[E any] struct {
    // Repository-ish config: a *gorm.DB scoped to the model.
    DB *gorm.DB // required (db.Model(&E{}))

    PrimaryKeyField string          // default: auto-detected via GORM schema, else "id"

    AllowedFilters   []string       // whitelist of filterable columns (default: none)
    AllowedSortFields []string      // whitelist of sortable columns (default: all)
    Include          []string       // GORM Preload relations (dot-notation supported)
    Relations        []RelationConfig // resolve {prop}Id payload fields into entities

    CreateDTO any // create DTO type (default: entity itself)
    UpdateDTO any // update DTO type

    DisabledEndpoints []Endpoint    // endpoints to skip when registering routes

    CursorStrategy *CursorStrategy  // override auto-detection

    Hooks             Hooks[E]
    TransactionConfig TransactionConfig

    // Ownership / findMine
    UserOwnershipField string      // column for simple findMine
    FindMineQuery      func(db *gorm.DB, userID any) *gorm.DB // custom findMine
    EnforceOwnership   bool        // scope findOne/update/remove to owner
    OwnershipBypassPermissions []string
    OwnershipBypass   func(user *OwnershipUser) bool
    SuperAdminPermission string

    // CurrentUserResolver extracts the authenticated user from gin.Context.
    // Default: reads go-auth's AuthUser by reflection (no import dependency).
    CurrentUserResolver func(*gin.Context) *OwnershipUser

    // Pipelines
    StatusPipeline   *StatusPipelineConfig
    ApprovalPipeline *ApprovalPipelineConfig

    // Audit
    AuditService *AuditService // optional; enables /auditlogs
}

type Endpoint string
const (
    FindAll Endpoint = "findAll"
    FindOne Endpoint = "findOne"
    Create  Endpoint = "create"
    Update  Endpoint = "update"
    Remove  Endpoint = "remove"
    ChangeStatus Endpoint = "changeStatus"
    FindAuditLogs Endpoint = "findAuditLogs"
    FindMine Endpoint = "findMine"
    GetApproval Endpoint = "getApproval"
    SubmitApproval Endpoint = "submitApproval"
    ApproveApproval Endpoint = "approveApproval"
    RejectApproval Endpoint = "rejectApproval"
    RequestModification Endpoint = "requestModification"
    ResubmitApproval Endpoint = "resubmitApproval"
)

type RelationConfig struct {
    Property string        // entity field (e.g. "Author")
    Repo     *gorm.DB      // related model DB
    IDField  string        // default: Property + "ID"
}

type TransactionConfig struct {
    IsolationLevel string // "READ UNCOMMITTED" | "READ COMMITTED" | "REPEATABLE READ" | "SERIALIZABLE"
    Timeout        time.Duration
}
```

### Route registration options

```go
type RouteOptions struct {
    Path            string                 // default: pluralized entity name
    EnableFindMine  bool                   // register GET /mine
    Permissions     Permissions            // permission per endpoint (optional)
    EntityName      string                 // audit/response naming (singular)
    EntityNamePlural string
    ResponseMessage string                 // default success message
    Middleware      []gin.HandlerFunc      // extra middleware applied to the group
    Authorizer      Authorizer             // optional go-auth bridge, applied per permission
}

// Authorizer is implemented by go-auth so go-crud has no compile-time dependency.
type Authorizer interface { Require(permission string) gin.HandlerFunc }

type Permissions struct {
    FindAll, FindOne, Create, Update, Remove string
    FindMine, ChangeStatus, FindAuditLogs    string
    GetApproval, SubmitApproval, ApproveApproval,
    RejectApproval, RequestModification, ResubmitApproval string
}
```

## Public API

```go
package gocrud

// New returns a typed CRUD service.
func New[E any, C any, U any](db *gorm.DB, opts Options[E]) *Service[E, C, U]

type Service[E, C, U any] struct { /* ... */ }

// Core methods (return (result, error)):
func (s *Service[E,C,U]) FindAll(c *gin.Context, q ListQuery) (ListResult, error)
func (s *Service[E,C,U]) FindAllWithCursor(c *gin.Context, q CursorQuery) (CursorResult, error)
func (s *Service[E,C,U]) FindOne(c *gin.Context, id any) (any, error)
func (s *Service[E,C,U]) Create(c *gin.Context, payload C) (any, error)
func (s *Service[E,C,U]) Update(c *gin.Context, id any, payload U) (any, error)
func (s *Service[E,C,U]) Remove(c *gin.Context, id any) (bool, error)
func (s *Service[E,C,U]) FindMine(c *gin.Context, userID any, q ListQuery) (ListResult, error)
func (s *Service[E,C,U]) ChangeStatus(c *gin.Context, id any, status string) (any, error)
// Approval:
func (s *Service[E,C,U]) GetApproval(c *gin.Context, id any) (any, error)
func (s *Service[E,C,U]) SubmitApproval(c *gin.Context, id any) (any, error)
func (s *Service[E,C,U]) ApproveApproval(c *gin.Context, id any) (any, error)
func (s *Service[E,C,U]) RejectApproval(c *gin.Context, id any) (any, error)
func (s *Service[E,C,U]) RequestModification(c *gin.Context, id any, payload RequestModificationPayload) (any, error)
func (s *Service[E,C,U]) ResubmitApproval(c *gin.Context, id any) (any, error)
func (s *Service[E,C,U]) FindAuditLogs(c *gin.Context, q AuditLogQuery) (any, error)

// RegisterRoutes wires all non-disabled endpoints onto a gin.RouterGroup.
func RegisterRoutes[E, C, U any](rg *gin.RouterGroup, s *Service[E,C,U], opts RouteOptions)

// Response + audit helpers:
func (s *Service[E,C,U]) ToResponseDTO(entity any) any // applies ResponseDTO hook
```

## Endpoints

| Method | Path | Notes |
|---|---|---|
| GET | `/` | List: `page`, `limit`, `filter[...]`, `cursor`, `includeTotal`, `orderBy`, `orderDirection` |
| GET | `/mine` | User-scoped (needs `EnableFindMine` + `UserOwnershipField`/`FindMineQuery`) |
| GET | `/:id` | Single record |
| POST | `/` | Create |
| PATCH | `/:id` | Update |
| DELETE | `/:id` | Delete |
| GET | `/auditlogs` | (when `AuditService` configured) |
| POST | `/:id/status` | (when `StatusPipeline` configured) |
| GET | `/:id/approval` | (when `ApprovalPipeline` configured) |
| POST | `/:id/approval/submit` | draft → submitted |
| POST | `/:id/approval/approve` | — |
| POST | `/:id/approval/reject` | — |
| POST | `/:id/approval/request-modification` | body `{modifications:[...], note}` |
| POST | `/:id/approval/resubmit` | modification_requested → resubmitted |

## Filtering

Query format `filter[field_operator]=value`. Operators:

`eq`, `ne`, `cont` (ILIKE %v%), `notcont`, `starts`, `ends`, `gte`, `lte`, `gt`,
`lt`, `in` (comma list), `nin`, `isnull`.

Grouping via a **single level** of `filter[and][N][field_op]=…` /
`filter[or][N][field_op]=…` (N is a 0-based per-group index). Arbitrary nesting is
**not** supported. A group collects several conditions that combine by its logic
(`and`/`or`); the optional `and` and/or `or` groups are each combined with the
top-level `filter[field_op]` conditions via AND. Field names validated against
`^[A-Za-z][A-Za-z0-9_]*$` and must be in `AllowedFilters`; unknown fields silently
ignored. Only whitelisted fields are processed — **no SQL injection surface**.

Pagination: `page` (≥1, default 1), `limit` (≥1, default 10), `orderBy`
(in `AllowedSortFields`), `orderDirection` (`ASC`/`DESC`, default `DESC`).

## Cursor pagination

- Pass `?cursor=<base64url>` to switch to cursor mode. Response meta:
  `{ limit, hasMore, nextCursor, total? }` (total only when `includeTotal=true`).
- Integer PKs → `id > cursor`. UUID PKs → composite `(created_at, id)` cursor.
- Auto-detected via GORM schema; override with `CursorStrategy`.
- Helpers exported: `EncodeCursor`, `DecodeCursor`, `ApplyCursorFilter`,
  `BuildNextCursor`, `DetectCursorStrategy`.

## Lifecycle hooks

```go
type Hooks[E any] struct {
    BeforeCreate Hook[E] // ctx: { Payload }
    AfterCreate  Hook[E] // ctx: { Entity, Payload }
    BeforeUpdate Hook[E] // ctx: { Payload, Entity, ID }
    AfterUpdate  Hook[E] // ctx: { Entity, Payload, ID }
    BeforeRemove Hook[E] // ctx: { Entity, ID }
    AfterRemove  Hook[E] // ctx: { ID, Deleted }
    BeforeFindOne Hook[E] // ctx: { ID }
    AfterFindOne  Hook[E] // ctx: { Entity, ID }
}
type Hook[E any] struct {
    Handler     func(ctx *HookContext[E]) error
    Transaction bool // run inside a DB transaction
}
```

- `Transaction: true` wraps the hook in a `gorm.DB.Transaction`; a returning
  error rolls back the CRUD operation too.
- `Payload` is a snapshot of the original DTO **before relation resolution**.
- For true PATCH semantics, pass the raw request body to `Create`/`Update`
  (the generated routes do this); direct struct calls should use `omitempty`
  tags on update DTOs so omitted fields are not zeroed.
- **Mass-assignment note:** `Update` unmarshals the raw request body directly
  into the entity, so any field with a JSON tag is settable by the caller. The
  **primary key is always restored** after the unmarshal (a forged `id` in the
  body cannot redirect the save to another row), but other sensitive columns
  (`password`, `role`, `isActive`, …) must be protected by tagging them
  `json:"-"` on the entity so they are never present in the PATCH body. The
  update DTO (`U`) is only a type hint for generated handlers; it is not a
  whitelist.
- `TransactionConfig.IsolationLevel` sets the isolation level for hook transactions.

## Ownership & `/mine`

- `UserOwnershipField: "author_id"` enables simple `findMine` (column match) and
  create-time enforcement.
- `FindMineQuery` enables custom/complex ownership (e.g. author OR collaborator);
  it is a **read-time** concept and does **not** auto-enforce on create.
- `EnforceOwnership: true` scopes `findOne`/`update`/`remove` to the owner:
  - non-owned → `404` (no existence leak),
  - unauthenticated → `403` (fail-closed),
  - bypass users (permission/predicate/super-admin) → full unscoped access.
- On `create` with enforcement + `UserOwnershipField`: if the ownership value is
  present and mismatches the user → `404` (impersonation attempt); if absent →
  auto-set to `user.ID`. Bypass users may set any value.

## Status pipeline

```go
type StatusPipelineConfig struct {
    Field       string           // status column
    Initial     string           // e.g. "draft"
    Transitions []Transition     // or map[string][]string
    OnTransition func(ctx *TransitionContext) error
}
type Transition struct {
    From string
    To   []string
    Permission string          // optional permission to take this edge
    Action func(ctx *TransitionContext) error
}
```

- **Create:** status auto-set to `Initial` (explicit statuses rejected unless in
  `AllowCreateStatuses`).
- **Update / POST /:id/status:** a change must be a registered edge; else `400`
  listing allowed targets. Edge `Permission` gated (403 via resolver).
- Status validation runs **after** `BeforeUpdate` hooks.
- `Action` (then `OnTransition`) run **after** the transition is saved; never for
  same-status no-ops or rejected transitions.

## Approval pipeline

```go
type ApprovalPipelineConfig struct {
    InitialStatus  string // "draft" (default) | "submitted"
    Permissions    ApprovalPermissions // submit/approve/reject/requestModification/resubmit
    VisibleStatuses []string           // optional read filter
    ResubmitCheck  ResubmitCheck
    Hooks          ApprovalHooks       // before/after<Action>
}
```

State machine: `draft → submitted → approved | rejected`, with
`modification_requested → resubmitted → approved | rejected`.

- **Create:** record + an `approval_statuses` row (entity = table name, entityId =
  stringified PK) are written in one transaction. `draft` = no `requestedBy`;
  `submitted` sets `requestedBy` to the creator.
- **request-modification:** body `{ modifications: [{field, currentValue?, wantedValue, note?}], note? }`.
  `currentValue` auto-captured from the live record when omitted. The `field` is
  resolved as a **top-level** field on the entity — dot-path traversal and relation
  loading are **not** supported. Each value stores a SHA-256
  `current_value_hash` of its canonical JSON form; circular refs sanitized to
  `"[Circular]"`.
- **resubmit:** with `ResubmitCheck`, rejected with `400 CRUD_APPROVAL_RESUBMIT_NOT_SATISFIED`
  until each requested field changed. `Mode` `all` (default) | `any`; `IgnoreFields`
  exempt; `CustomChecker` overrides.
- Hooks use the same `{Handler, Transaction}` shape; approval actions respect
  `EnforceOwnership` and per-action permissions.
- Endpoints return `404` when the pipeline/endpoint is disabled.

## Audit logging

Two mechanisms:

1. **DB-backed** — `AuditService` writes `audit_logs`. It implements the
   `goaudit.Sink` interface, so the `go-audit` capture middleware hands it a fully
   enriched `Record` (request, response, client info, before/after state) for each
   observed mutation; the legacy `LogEntityAction(action, entity, entityID, opts)`
   path is used only when the middleware is absent. Auto-recorded by the route
   handlers for `create`/`update`/`remove`.
2. **Event-based** — an internal event bus emits `crud.<entity>.<action>.success`
   / `.error`; pluggable handlers (a built-in `ConsoleHandler`). Mirrors
   `AuditEventModule`.

`audit_logs` columns (`id`, `tenant_id`, `action`, `entity`, `entity_id`,
`user_id` [indexed], `ip`, `user_agent`, `request_id` [indexed], `status`
[indexed], `metadata` [jsonb], `details` [jsonb], `created_at` [indexed]). The
`details` jsonb holds the full evidence: `request { method, path, query, headers,
body }`, `response { status, body }`, and `before` / `after` entity snapshots
taken by `go-crud` at exactly the right point (pre-hook for `update`/`remove`,
post-save for `after`). All bodies/headers are redacted by `go-audit` before
storage. `PruneAuditLogs(retention)` deletes rows older than the duration.

`AuditEvent` shape: `{ action, entity, entityId?, userId?, ip?, userAgent?,
tenantId?, timestamp, metadata?, before?, after? }`.

## Relations

On `create`/`update`, each `RelationConfig` looks for a payload field named
`{IDField}` (default `{Property}ID`), fetches the related entity, assigns it to
`{Property}`, and removes the `{IDField}` key before save.

## Data model (library-owned tables)

- `audit_logs` — `id` (uuid), `tenant_id`, `action`, `entity`, `entity_id`,
  `user_id` [index], `metadata` (jsonb), `ip`, `user_agent`, `request_id` [index],
  `status` [index], `details` (jsonb: request/response/before/after), `created_at`
  [index].
- `approval_statuses` — `id`, `entity`, `entity_id`, `status`, `requested_by`,
  `decided_by`, `decided_at`, `current_modifications` (jsonb), `created_at`, `updated_at`.
- `approval_modification_history` — `id`, `approval_id`, `field`, `current_value`
  (jsonb), `current_value_hash`, `wanted_value`, `note`, `created_at`.

## Error keys

`CRUD_ENTITY_NOT_FOUND` (404), `CRUD_INVALID_FILTER` (400), `CRUD_INVALID_SORT`
(400), `CRUD_STATUS_INVALID_TRANSITION` (400), `CRUD_STATUS_REQUIRED` (404),
`CRUD_APPROVAL_NOT_FOUND` (404), `CRUD_APPROVAL_ILLEGAL_TRANSITION` (400),
`CRUD_APPROVAL_RESUBMIT_NOT_SATISFIED` (400), `CRUD_OWNERSHIP_FORBIDDEN` (403),
`CRUD_OWNERSHIP_NOT_FOUND` (404), `DB_DUPLICATE_ENTRY` (422), plus `go-error` defaults.

## Testing

- Service tests per method (list/filter/sort/pagination, create/update/remove,
  findMine, cursor, ownership enforcement incl. bypass, status transitions,
  approval lifecycle + resubmit check, hooks incl. transaction rollback, audit).
- Shipped test helpers mirroring `nest-crud/testing`: `MockRepository` (SQLite
  in-memory), `MockQb`, and generated suites (`CrudServiceTests`, `CrudRouteTests`).

## Acceptance criteria

- One `gocrud.New[E,C,U](db, opts)` + `gocrud.RegisterRoutes(...)` yields the full
  endpoint set for any GORM entity, with filtering/pagination/hooks/ownership.
- `/mine` works with a single `UserOwnershipField` line; `EnforceOwnership` makes
  read/update/delete fail closed (404/403) without existence leaks.
- Status and approval pipelines are declared as data, not code.

## Swagger / OpenAPI (consumer-side annotations)

go-crud is **generic**, so `swaggo/swag` cannot annotate the library's routes
(the entity type `E` only becomes concrete at the call site). The pattern mirrors
`nest-util`, where the CRUD controller is instantiated with the consumer's
concrete DTO/Entity types: the library ships **standalone, generic handler
methods** and the consumer writes a thin, annotated controller that wires them
with concrete types.

### Standalone handlers

`*Service[E, C, U]` exposes one handler per endpoint (no permission checks —
the caller applies authorization middleware). Wire them in a consumer controller:

```go
func (s *Service[E, C, U]) HandleList(c *gin.Context)            // GET    /{path}
func (s *Service[E, C, U]) HandleListMine(c *gin.Context)        // GET    /{path}/mine
func (s *Service[E, C, U]) HandleAuditLogs(c *gin.Context)       // GET    /{path}/auditlogs
func (s *Service[E, C, U]) HandleChangeStatus(c *gin.Context)    // POST   /{path}/:id/status
func (s *Service[E, C, U]) HandleGetApproval(c *gin.Context)     // GET    /{path}/:id/approval
func (s *Service[E, C, U]) HandleSubmitApproval(c *gin.Context)  // POST   /{path}/:id/approval/submit
func (s *Service[E, C, U]) HandleApproveApproval(c *gin.Context) // POST   /{path}/:id/approval/approve
func (s *Service[E, C, U]) HandleRejectApproval(c *gin.Context)  // POST   /{path}/:id/approval/reject
func (s *Service[E, C, U]) HandleRequestModification(c *gin.Context) // POST /{path}/:id/approval/request-modification
func (s *Service[E, C, U]) HandleResubmitApproval(c *gin.Context)    // POST /{path}/:id/approval/resubmit
func (s *Service[E, C, U]) HandleFindOne(c *gin.Context)        // GET    /{path}/:id
func (s *Service[E, C, U]) HandleCreate(c *gin.Context)         // POST   /{path}
func (s *Service[E, C, U]) HandleUpdate(c *gin.Context)         // PATCH  /{path}/:id
func (s *Service[E, C, U]) HandleRemove(c *gin.Context)         // DELETE /{path}/:id
```

Set display names once so success messages read correctly:
`s.SetDisplayNames("post", "posts", "")`.

### Consumer controller (copy this for your entity)

The generated post module controller under `app/internal/app/modules/` is the
canonical template. A minimal version:

```go
type PostController struct {
    s *gocrud.Service[model.Post, model.CreatePostDTO, model.UpdatePostDTO]
}

// List godoc
// @Summary      List posts
// @Tags         posts
// @Produce      json
// @Security     Bearer
// @Success      200 {array} model.Post
// @Router       /posts [get]
func (ctrl *PostController) List(c *gin.Context) { ctrl.s.HandleList(c) }

// ...one annotated method per endpoint...
```

```go
posts := gocrud.New[model.Post, model.CreatePostDTO, model.UpdatePostDTO](db, opts)
posts.SetDisplayNames("post", "posts", "")
ctrl := api.NewPostController(posts)
g := api.Group("/posts", auth.JWTMiddleware())
g.GET("", auth.Require("posts.read"), ctrl.List)
g.POST("", auth.Require("posts.create"), ctrl.Create)
// ...wire the rest; use a passthrough when the permission resolves to ""...
```

The demo's module controller is the canonical consumer-side annotation example.
Generating docs:

```bash
# from the demo app (or any consumer with these modules in its build graph)
swag init -g docs.go -o ./docs \
  -d ./,../libs/go-auth,../libs/go-crud,../libs/go-file,../libs/go-error \
  --parseInternal --parseDependency
```

`--parseDependency` resolves the local `replace` directives so library endpoints
are documented automatically. The generated `docs` package must be imported
(blank) where the router is built so `swag.Register` runs.

## Out of scope

- GraphQL resolvers, gRPC.
- Soft-delete semantics beyond GORM's built-in `DeletedAt`.
