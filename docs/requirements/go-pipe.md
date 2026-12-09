# go-pipe — Requirements

## Purpose

A declarative, config-driven **read-only data pipe**: connect to a remote system
(REST API, external SQL database, or an uploaded CSV), authenticate per that
system's requirements, map the remote schema onto a local model, transform as
needed, and land the result in an **isolated, disposable GORM database** that can
be thrown away and rebuilt at any time — while the **audit ledger and pipe
definitions survive**.

The guiding invariant: *throw away the data, keep the definitions, runs, and the
audit ledger.*

## Dependencies

- `github.com/gin-gonic/gin` — admin/management HTTP API.
- `gorm.io/gorm` (+ a driver) — the throwaway data plane and the durable control plane.
- `database/sql` (+ registered drivers) — external DB source reads.
- `github.com/nigussolomon/go-util/libs/go-error` (**required**) — typed/keyed error taxonomy.
- `github.com/nigussolomon/go-util/libs/go-audit` (**required**) — action-only audit via `Sink`/`BatchSink`.
- `github.com/nigussolomon/go-util/libs/go-auth` (optional) — RBAC on pipe management (`Authorizer`).
- `github.com/nigussolomon/go-util/libs/go-file` (optional) — uploaded CSV objects (S3-compatible).
- `golang.org/x/oauth2` — OAuth2 client-credentials token handling.
- `encoding/csv`, `crypto/*` — CSV parsing; HMAC, AES-GCM, mTLS.

**Not** `go-crud`: go-pipe writes to GORM through its own sink and stays decoupled.

## Persistence planes (the invariant)

| Plane | Durability | Contents |
|---|---|---|
| Data plane | **Disposable** | landing tables, identity map, quarantine |
| Control plane | Durable | pipe definitions (versioned), run metadata |
| Audit plane | Durable | action-only audit ledger (via go-audit `Sink`) |

Discarding the data plane means: drop the isolated database, re-upload CSV (or
re-run REST/DB pipes), re-pull. Definitions, run history, and audit are untouched.

## Configuration surface

The pipe is described by a **`PipeDefinition` file** (YAML primary, JSON accepted).
Uploading a definition validates it, version-stamps it, and registers it as
runnable.

```go
type Options struct {
    DataDB    *gorm.DB        // required: throwaway landing database
    // Namespaces gives each pipe an isolated data-plane namespace (SQLite file /
    // Postgres schema). Off by default for backward compatibility.
    Namespaces   bool
    NamespaceDir string          // per-pipe SQLite file directory
    ControlDB    *gorm.DB        // required: durable definitions + runs
    AuditSink goaudit.Sink    // required: durable audit ledger
    Secrets   Secrets         // required: credential ref resolution

    Authorizer          Authorizer               // optional: go-auth permission bridge
    CurrentUserResolver func(*gin.Context) *User // optional: go-auth by reflection
    Controller          *ControllerOptions       // optional: admin API
    Logger              *slog.Logger             // defaults to slog.Default()
    MaxRecordBytes      int64                    // caps a single raw record (default 1 MiB)
    MaxUploadBytes      int64                    // caps the admin upload body (default 1 MiB)

    // AuditReader is OPTIONAL: a sink capability to serve stored audit records back
    // over the admin API. When nil the read-audit endpoint returns 501.
    AuditReader AuditReader
}

// AuditQuery scopes a read-audit request. Empty fields are wildcards.
type AuditQuery struct {
    Action, Entity, EntityID string
    Limit                    int
}

// Engine.Close flushes the async audit sink; call on shutdown so no audit is lost.
func (e *Engine) Close() error

type ControllerOptions struct {
    Enable      bool             // default true
    Path        string           // default "pipes"
    Permissions PipePermissions  // optional RBAC per endpoint
}

type PipePermissions struct {
    List, Upload, Enable, Disable, Run, GetRun, ReadAudit, Secrets, Update, Data string
}
```

### The `PipeDefinition` file format

```yaml
version: 1
name: customer-master
description: pull of customer master from upstream bank

source:
  type: rest                                # rest | db | csv
  auth: { ref: "secret:upstream-prod", type: mtls }   # rest/db only
  connection:
    baseUrl: https://api.upstream.example.com
    # db:  { driver: postgres, dsnRef: "secret:upstream-db", sslMode: require }
    # csv: { bucket: ingest, key: customer-master.csv, delimiter: ",", hasHeader: true }
  pull:
    resource: /v1/customers                 # or query/table for db; columns for csv
    pagination: cursor                      # offset | cursor | page | none
    pageSize: 500
    # For pagination: cursor the next-page token is read from the X-Next-Cursor
    # response header, or a next_cursor/nextCursor/cursor field in a wrapped object
    # (data/results/items/records). Override with cursorHeader / cursorField.
    # A missing or non-advancing token terminates the pull (no infinite loop).
    incremental: { field: updatedAt }       # reserved; ignored in v1

schema:
  fields:
    - { name: external_id, type: string, required: true, key: natural }
    - { name: full_name,   type: string, required: true }
    - { name: balance,     type: decimal, precision: 18, scale: 2 }
    - { name: status,      type: enum, values: [active, closed, frozen] }
    - { name: last_seen,   type: datetime, format: RFC3339 }

mapping:
  target: { table: customers }
  identity: { remote: external_id, local: external_id }
  fields:
    - { remote: external_id, local: external_id, type: string }
    - { remote: full_name,   local: name,         type: string, transform: trim }
    - { remote: balance,     local: balance_cents, type: integer, transform: multiply(100) }
    - { remote: status,      local: status,       type: string, transform: lower }
    - { remote: last_seen,   local: updated_at,   type: datetime }
  strictUnknownFields: true

policy:
  encryption: { fields: [balance_cents] }
  audit: { recordLevelSuccess: false, hashIdentifiers: true }
  retry: { maxAttempts: 3, backoff: exponential }
```

The downloadable **example template** is this same file, fully populated, plus a
field-reference document describing every key, type, and transform.

## Public API

```go
package gopipe

func New(opts Options) (*Engine, error)

type Engine struct { /* ... */ }

func (e *Engine) Register(ctx context.Context, def PipeDefinition) (*Pipe, error)
func (e *Engine) List(ctx context.Context) ([]Pipe, error)
func (e *Engine) Enable(ctx context.Context, pipeID string) error
func (e *Engine) Disable(ctx context.Context, pipeID string) error
func (e *Engine) Run(ctx context.Context, pipeID string) (Run, error)
func (e *Engine) GetRun(ctx context.Context, runID string) (Run, error)

// RegisterRoutes wires the admin API onto a gin router group. Unset permissions in
// Options.Controller.Permissions default to the endpoint table below; enforcement
// still requires an Authorizer to be configured.
func (e *Engine) RegisterRoutes(rg *gin.RouterGroup, opts RouteOptions)
```

### Supporting types

```go
// Secrets resolves credential references (env/Vault/KMS/file backends).
type Secrets interface {
    Get(ctx context.Context, ref string) ([]byte, error)
}

// Connector is the read-only source abstraction.
type Connector interface {
    TestConnection(ctx context.Context) error
    Read(ctx context.Context, req ReadRequest) (<-chan Batch, error)
    Close(ctx context.Context) error
}

type ReadRequest struct{ Cursor string; PageSize int }
type Batch       struct{ Records []RawRecord; NextCursor string; Done bool }
type RawRecord   map[string]any

// AuthProvider authenticates outbound requests to the remote system.
type AuthProvider interface {
    Authenticate(ctx context.Context, req *http.Request) error
    Validate(ctx context.Context) error
    Refresh(ctx context.Context) error
}

// TLSConfigProvider is an OPTIONAL capability implemented by mTLS. The REST
// connector type-asserts it; providers that do not implement it need no client
// certificate. This keeps AuthProvider at the three-method surface above.
type TLSConfigProvider interface {
    TLSConfig(ctx context.Context) (*tls.Config, error)
}

type User struct{ ID any; Permissions []string }

// Trigger is the run-trigger seam. v1 ships ManualTrigger only.
type Trigger interface {
    Kind() string // "manual" | "schedule" | "webhook" (latter two reserved)
}
```

## Endpoints (admin API)

| Method | Path | Permission | Purpose |
|---|---|---|---|
| `GET` | `/projects` | `projects.read` | list projects + pipe counts |
| `POST` | `/projects` | `projects.write` | create a project |
| `GET` | `/projects/:id` | `projects.read` | get one project |
| `PUT` | `/projects/:id` | `projects.write` | rename/update a project |
| `DELETE` | `/projects/:id` | `projects.write` | delete a project (pipes become ungrouped) |
| `PUT` | `/pipes/:id/project` | `pipes.update` | assign/reassign a pipe (`{"projectId":"…"}`, empty to unassign) |
| `GET` | `/pipes` | `pipes.read` | list pipes (`?projectId=` filters) |
| `GET` | `/pipes/:id` | `pipes.read` | get one pipe (status/version) |
| `GET` | `/pipes/:id/definition` | `pipes.read` | get the stored definition (for re-edit) |
| `PUT` | `/pipes/:id/definition` | `pipes.update` | validate + replace a definition in place (version bump, status preserved) |
| `POST` | `/pipes` | `pipes.create` | upload + validate + register a definition |
| `POST` | `/pipes/:id/enable` | `pipes.enable` | enable a pipe |
| `POST` | `/pipes/:id/disable` | `pipes.disable` | disable a pipe |
| `POST` | `/pipes/:id/run` | `pipes.run` | manual trigger |
| `GET` | `/pipes/:id/runs` | `pipes.read` | list a pipe's runs (newest first) |
| `GET` | `/pipes/:id/runs/:runId` | `pipes.read` | run status + counts |
| `GET` | `/pipes/:id/audit` | `audit.read` | read the pipe's audit trail |
| `GET` | `/pipes/:id/secrets` | `pipes.secrets` | list secret key names only |
| `PUT` | `/pipes/:id/secrets/:key` | `pipes.secrets` | store a per-pipe secret (encrypted at rest) |
| `DELETE` | `/pipes/:id/secrets/:key` | `pipes.secrets` | remove a per-pipe secret |
| `GET` | `/data/tables` | `data.read` | list landing tables + row estimates |
| `GET` | `/data/tables/:table/schema` | `data.read` | table columns/types |
| `GET` | `/data/tables/:table/rows` | `data.read` | paginated read-only rows |
| `POST` | `/data/query` | `data.read` | run a read-only SELECT |

CSV upload is the standard go-file presigned-PUT flow; the pipe definition then
references the object by `bucket` + `key`.

## Behavior & semantics

- **Read-only**: source → transform → throwaway store. No write-back, no sync, no
  conflict resolution.
- **Streaming**: sources are read in batches (`pageSize`); the engine never loads
  the whole source into memory.
- **Idempotent**: the landing table has a unique index on the identity column;
  the sink upserts. Re-running a pipe upserts the same rows; a failed run resumes
  or re-runs cleanly.
- **Full-refresh default**: no incremental watermark in v1; the `incremental` key
  is reserved and ignored. Source-side deletions resolve on rebuild.
- **Fail-safe on validation**: a raw record that fails schema validation is
  quarantined (throwaway DB, with reason); it never fails the whole run.
- **Strict unknown fields** (`strictUnknownFields: true`): records with unmapped
  remote fields are rejected rather than silently dropped.
- **Secrets never persisted** in config, logs, errors, or audit; credentials are
  materialized in memory and redacted everywhere. `basic` auth accepts either an
  inline `username` or a `secret:NAME` ref for it; only `ref` (the password) is
  required. Upstream credential rejection maps to 502 (Bad Gateway), never 401 —
  HTTP 401 is reserved for an expired admin session.
- **Any string field** in a definition may be a `secret:NAME` ref (for example
  `connection.baseUrl`, `auth.header`, `mapping.target.table`). Refs are resolved
  from the pipe's secret store on a throwaway copy at run time; the stored
  definition keeps only refs, so resolved values never reach the control DB,
  errors, or audit.

## Data model

**Data plane (throwaway):**

- `*` landing tables — generated deterministically from `mapping.target` +
  `schema.fields`, one per pipe. Unique index on the identity column.
- `pipe_identity_map` — `(pipe_id, table, external_id) → local_id`; the stable
  external→local link (idempotency, future sync). In v1 this is a pass-through
  (`local_id == external_id`) written on every upsert; it is the seam for a future
  surrogate local id.
- `pipe_quarantine` — `(pipe_id, run_id, external_id, reason, raw, created_at)`;
  rejected raw records for debugging. Disposable.

**Control plane (durable):**

- `pipe_projects` — `(id, name, description, color, created_at, updated_at)`. A
  durable grouping of pipes; control-plane only. A pipe has at most one project
  (`pipe_definitions.project_id`); ungrouped pipes have an empty id. Deleting a
  project unassigns its pipes — pipes are never deleted.
- `pipe_definitions` — `(id, name, version, status, project_id, definition JSON,
  created_at, updated_at)`. Versioned; config changes are themselves audited.
- `pipe_runs` — `(id, pipe_id, status, counts, watermark, started_at, finished_at,
  error)`.
- `pipe_secrets` — `(pipe_id, key, value, created_at, updated_at)`; per-pipe
  credentials encrypted at rest with AES-GCM under a master key from
  `SecretStoreKeyRef`. Values are never returned by the API or written to audit.

**Audit plane (durable):** go-audit's own store; go-pipe writes `goaudit.Record`.

## Multi-source pipes and namespaces

A pipe may declare `streams` instead of a single `source`. Each stream is one
ingress point (REST endpoint, DB query/table, or CSV file(s)) landing into its
own table inside the pipe's namespace. Streams at the same dependency level run
in parallel; streams referenced through `mapping.references` run after their
parents. A legacy single-`source` definition is still valid and is treated as
one implicit stream.

- **Namespaces** are per-pipe data-plane containers. SQLite uses one file per
  pipe (or a shared-cache in-memory DB); Postgres uses a schema. `drop` removes
  only that pipe's tables and is the full-refresh seam.
- **CSV streams** accept `connection.files` with `mode: union` (all files append
  into one table) or `mode: split` (one table per file).
- **Pseudonym domains** (`policy.pseudonym`) bind a `keyRef` to `stream.field`
  entries across tables. The same input hashes to the same output everywhere, so
  foreign-key joins keep working after anonymization. Columns in a
  `mapping.references` link may only use deterministic `hash` anonymization with
  a key; `mask`/`generalize`/`suppress` on a join key is rejected at validation.
- **Orphan semantics** (`stream.orphans`): `tolerate` (default), `flag` (write
  orphaned child rows to quarantine with reason `orphaned_reference`), or
  `cascade` (delete orphaned child rows). `flag`/`cascade` require the FK graph.
- The data explorer accepts `?pipeId=` to scope table listing, row reads, and
  SQL to one pipe's namespace. Without it, the legacy shared data plane is used.

The full design and phase plan live in
[`go-pipe-multi-source.md`](./go-pipe-multi-source.md).

## Preprocessing (pipelines)

An optional `pipeline.stages` list runs on coerced, schema-named records between
pull and mapping. Stage types: `anonymize` (hash/mask/generalize/tokenize/suppress),
`filter`, `dedupe`, `sort`, `derive`, `select`, and `group` (with `by` + `aggregates`).
A field map's `remote` may be a list, and a multi-value transform (`concat(sep)`,
`format(template)`, `coalesce`) combines them into one local column — for example
`remote: [first_name, last_name], transform: concat(" ")` → `full_name`.

`hash` anonymization uses HMAC-SHA256 with a `keyRef` salt resolved from the pipe's
secret store; it is deterministic when the same salt is shared. `group` derives the
landing primary key from `by` (composite), so re-runs upsert the same groups.
Stages are validated at parse time: unknown types, unknown field references, bad
expressions, and non-key identities are rejected with `PipeConfigInvalid`.

## Read-only data explorer

A separate `data.read` permission gates read access to the disposable data plane.
Four endpoints list tables, describe schemas, page rows, and run a single SELECT
(optionally with `WITH` CTEs). The SQL guard rejects multi-statement input, comments
that hide statements, and all write/DDL keywords; statements additionally run in a
read-only transaction. Results are capped (10,000 rows, truncated flag), timed out,
and never audited — audit records contain only the action and a SHA-256 fingerprint
of the query.

The explorer reflects whatever is currently landed; discarding the data plane drops
the tables. A long-running query can contend with a pipe run when the data DB is a
single-connection SQLite (as in the demo); production deployments should use a
separate read pool or replica.

## Per-pipe secret store

Secrets are declared in definitions only as refs (`secret:NAME`) — never as values.
At run time the ref is resolved from the pipe's own encrypted `pipe_secrets` row,
falling back to the root env/file `Secrets` resolver on a miss (preserving v1
behavior and providing the bootstrap key). The master key comes from
`SecretStoreKeyRef` via the root resolver; if it cannot be resolved the store is
disabled and all refs resolve globally. `secret.set` / `secret.deleted` are audited
(by key name only, never the value). Rotation is overwrite/delete in v1; versioning
and Vault/KMS backends are deferred.

## Error keys

`PipeConfigInvalid`, `PipeAuthFailed`, `PipeSourceUnreachable`, `PipeRecordRejected`,
`PipeSinkConflict`, `PipeRateLimited`, `PipeRunFailed`, `PipeQuarantined`,
`PipeNotFound`, `PipeDisabled` (running a not-yet-enabled pipe),
`PipeQueryRejected` (non-SELECT / multi-statement query), `PipeQueryFailed`. A record-level
rejection never fails the run.

## Testing

- **Unit** — definition validation (strict/unknown/type errors); each transform;
  type coercion (decimal vs float); identifier hashing; auth redaction.
- **Connector tests** — REST (httptest server, offset/cursor/page/none), DB
  (test database, parameterized query/table), CSV (delimited/header/encoding,
  oversized input), using fakes and table-driven cases.
- **Engine tests** — idempotent re-run, partial failure + quarantine, retry/backoff.
- **Audit tests** — record carries only action metadata (assert no `Details`
  before/after); hashing on by default; batching via `BatchSink`.
- **Security tests** — secrets never in logs/errors/audit; SSRF allowlist; field
  encryption round-trip; parameterized sink writes (no dynamic SQL).
- **Example template** — a test that loads the shipped example and validates it.

## Acceptance criteria

1. A pipe definition (REST, DB, or CSV) can be uploaded, validated, enabled, and
   manually run, landing mapped rows into the throwaway store.
2. Re-running is idempotent; rejecting a record quarantines it and never fails the run.
3. Discarding the data plane and re-pulling yields identical data; definitions,
   runs, and audit survive.
4. The audit ledger contains **only** action metadata — no payload, no field
   values; identifiers are hashed by default.
5. Every credential materialization is redacted from logs, errors, and audit.
6. All sink writes are parameterized; table/column names come only from validated
   config, never from remote data.
7. `make check` (fmt-check, vet, test, build) passes with `libs/go-pipe` in the
   module list.

## Out of scope

Two-way sync, push mode, incremental/CDC, scheduling/webhooks (seam only),
conflict resolution, soft-delete/tombstones, schema auto-discovery (uploaded
schema is authoritative; drift detection deferred), multi-tenant fan-out,
binary/parquet sources, per-record payload hashing in audit.
