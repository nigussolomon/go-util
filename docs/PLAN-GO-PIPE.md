# go-util — go-pipe Implementation Plan

> Approach: **new module `libs/go-pipe`** — a declarative, read-only data pipe
> (REST / DB / CSV source → transform → disposable GORM sink) with an action-only
> audit ledger. Behavioral spec: [`docs/requirements/go-pipe.md`](./requirements/go-pipe.md).
>
> Status: **IMPLEMENTED** — all phases (0-9) shipped and `make check` green.
>
> Module: `libs/go-pipe` (package `gopipe`). Two-plane invariant enforced: data plane
> (landing tables + quarantine, throwaway) vs control + audit plane (definitions, runs,
> audit ledger, durable). See `docs/requirements/go-pipe.md` for the behavioral spec and
> `libs/go-pipe/example/pipe.example.yaml` for a validated template.

---

## 1. Goal

Ship `go-pipe` as a first-class workspace module that lets a developer:

- upload a `PipeDefinition` (YAML/JSON) describing a remote source, its schema,
  and its mapping to a local model;
- authenticate per the remote system's requirements (mTLS, HMAC, OAuth2
  client-credentials, API key, Bearer, Basic);
- manually run the pipe to land mapped data into an **isolated, disposable** GORM
  database;
- audit **actions only** (never data) into the durable `go-audit` ledger, with
  identifiers hashed by default.

Frozen scope: read-only pull, full-refresh default, manual trigger, no write-back.

---

## 2. The invariant that drives the build

Two persistence planes, separated from the first commit:

- **Data plane (throwaway):** landing tables, identity map, quarantine.
- **Control + audit plane (durable):** definitions, runs, audit ledger.

Every phase below is ordered so this split is enforced early, because retrofitting
it is where this design would go wrong.

---

## 3. Module wiring

| Task | File |
|---|---|
| Scaffold module | `libs/go-pipe/go.mod` (module `github.com/nigussolomon/go-util/libs/go-pipe`) |
| Add to workspace | `go.work` → `use ( ./libs/go-pipe )` |
| Add to build/test loop | `Makefile` → append `./libs/go-pipe` to `MODULES` |
| Package doc | `libs/go-pipe/doc.go` |

`make check` must pass (fmt-check, vet, test, build) at the end of every phase —
each phase lands green.

---

## 4. Package layout (target)

```
libs/go-pipe/
  doc.go                // package docs
  go.mod / go.sum
  options.go            // Options, ControllerOptions, PipePermissions, RouteOptions
  definition.go         // PipeDefinition, Source, Schema, Field, Mapping, FieldMap, Policy
  validate.go           // strict definition validation + version stamping
  types.go              // RawRecord, Batch, ReadRequest, User, Pipe, Run, counts
  errors.go             // go-error keys
  secrets.go            // Secrets interface + env/file backends (Vault/KMS stubs)
  auth.go               // AuthProvider interface
  auth_mtls.go auth_hmac.go auth_oauth2.go auth_apikey.go auth_bearer.go auth_basic.go
  connector.go          // Connector interface + registry/factory
  connector_rest.go connector_db.go connector_csv.go
  transform.go          // field mapping + seed transforms
  coercion.go           // type coercion (decimal vs float, enum, datetime)
  identity.go           // external_id → local_id resolution
  ddl.go                // deterministic landing-table DDL generation
  sink.go               // upsert sink + field-level encryption
  quarantine.go         // quarantine writes
  engine.go             // Engine, Run pipeline, Trigger seam, retry/backoff
  control.go            // durable definitions + runs (ControlDB)
  audit.go              // action-only goaudit.Sink adapter + identifier hashing
  routes.go             // admin API
  example/pipe.example.yaml  // downloadable template
  example/pipe.example_test.go
```

---

## 5. Phases

### Phase 0 — Scaffold & green build

**Objective:** empty module compiles and is wired into the workspace.

- Create `go.mod` (Go 1.26), `doc.go`, and `options.go` with the `Options` struct
  (fields present, not yet consumed).
- Add to `go.work` and `Makefile MODULES`.
- **Exit:** `make check` passes.

### Phase 1 — Definition model & validation

**Objective:** the `PipeDefinition` is a typed, strictly-validated value.

- `definition.go`: `PipeDefinition`, `Source`, `AuthConfig`, `ConnectionConfig`
  (rest/db/csv variants), `PullConfig`, `Schema`, `Field`, `Mapping`, `FieldMap`,
  `SinkTarget`, `IdentityConfig`, `Policy`, `EncryptionPolicy`, `AuditPolicy`,
  `RetryPolicy`.
- `validate.go`: unknown-key rejection (YAML strict decode), type/required/key
  validation, enum value checks, `version: 1` gate, and version-stamping.
- `errors.go`: register go-error keys (`PipeConfigInvalid`, `PipeNotFound`, …).
- `coercion.go` (seed): string/int/decimal/float/bool/date/datetime/time/uuid/
  enum/json/binary with strict rules (decimal is never float).
- **Tests:** table-driven validation cases (each invalid shape → `PipeConfigInvalid`);
  coercion round-trips; decimal precision/scale.
- **Exit:** a definition file can be parsed and either validated or rejected with a
  precise keyed error.

### Phase 2 — Connectors (read-only)

**Objective:** three sources stream batches through one interface.

- `connector.go`: `Connector` interface + `NewConnector(def, deps)` factory.
- `connector_rest.go`: httptest-driven; `offset|cursor|page|none` pagination,
  static headers/query params, `pageSize`, streaming decode (no full-buffer).
- `connector_db.go`: `database/sql`; parameterized `query` or `table` read; driver
  registered by the consumer; rows streamed.
- `connector_csv.go`: S3 object (via go-file) or local path (dev only); `delimiter`,
  `hasHeader`, `encoding`; `encoding/csv` streaming; size cap.
- **Tests:** fake servers/DBs/files per connector; pagination styles; oversized
  and malformed input.
- **Exit:** each connector passes `TestConnection` and streams correct batches.

### Phase 3 — Auth providers

**Objective:** banking/gov-common auth, fully redacted.

- `secrets.go`: `Secrets` interface + env and file backends; in-memory cache;
  redaction helper (no credential in logs/errors).
- `auth.go`: `AuthProvider` interface + factory keyed by `auth.type`.
- Implement `mtls` (client cert/key/CA via `crypto/tls`), `hmac` (timestamp+nonce
  replay protection, signed canonical request), `oauth2-client-credentials`
  (`golang.org/x/oauth2`, cached token, refresh-before-expiry), `apikey`, `bearer`,
  `basic` (TLS-only).
- **Tests:** each provider attaches the expected credentials; refresh path; assert
  secrets never appear in error strings/log output.
- **Exit:** connectors can authenticate; no credential leaks.

### Phase 4 — Mapping & transform engine

**Objective:** raw records become validated, mapped rows.

- `transform.go`: seed transforms (`identity`, `trim`, `upper`, `lower`,
  `default`, `coalesce`, `enum-map`, `coerce`, `multiply`, `hash`).
- Wire `schema.fields` validation → `mapping.fields` transform → output row.
- `strictUnknownFields` enforcement.
- **Tests:** every transform; strict-unknown rejection; nested/enum/coercion paths.
- **Exit:** a raw record maps correctly or is rejected with a precise reason.

### Phase 5 — Sink, DDL, identity, quarantine

**Objective:** deterministic landing + idempotent upsert in the throwaway DB.

- `ddl.go`: generate `CREATE TABLE` (column types from field types, unique index
  on identity column) — deterministic and versioned, no hand-written DDL.
- `identity.go`: external→local resolution via `pipe_identity_map`.
- `sink.go`: upsert keyed by identity; parameterized writes; **no dynamic SQL**
  (table/column names validated against an allowlist).
- `quarantine.go`: persist rejected records + reason (throwaway).
- Field-level encryption (AES-GCM) for `policy.encryption.fields`.
- **Tests:** DDL determinism; upsert idempotency; encryption round-trip; quarantine
  writes.
- **Exit:** mapped rows land idempotently; rejections are quarantined, not lost.

### Phase 6 — Engine & run lifecycle

**Objective:** the manual run pipeline.

- `engine.go`: `Engine`, `New`, `Register/List/Enable/Disable/Run/GetRun`.
- `Trigger` seam + `ManualTrigger` only.
- Run pipeline: resolve secrets → build connector → `TestConnection` → `Read`
  loop → validate → transform → upsert/quarantine → audit → finalize counts.
- `control.go`: persist definitions and run metadata in `ControlDB`.
- Retry/backoff (exponential) per `policy.retry`.
- **Tests:** idempotent re-run; partial failure continues; retry/backoff; run
  record counts.
- **Exit:** `Engine.Run` executes a full pull end-to-end and records counts.

### Phase 7 — Audit integration

**Objective:** action-only, hashed-identifier audit into the durable ledger.

- `audit.go`: adapter that writes `goaudit.Record` directly (never the
  request-capture middleware), `Details.Before/After` always nil.
- Actions: `pipe.run.started/completed/failed`, `record.written/skipped/rejected/
  failed`, `pipe.created/updated/enabled/disabled`.
- Identifier hashing (HMAC) on by default; plaintext opt-in.
- Run-level always; record-level per `policy.audit.recordLevelSuccess`; batch via
  `AsyncSink`+`BatchSink`.
- **Tests:** records contain only action metadata (assert no before/after, no
  field values); hashing default; batching.
- **Exit:** a run produces a verifiable, data-free audit trail.

### Phase 8 — Admin API & RBAC

**Objective:** the management surface, gated by go-auth.

- `routes.go`: `RegisterRoutes` wiring `list/upload/enable/disable/run/get-run/
  read-audit` with per-endpoint `Authorizer.Require(permission)`.
- **Tests:** permission gate (deny without permission); upload validates before
  registering.
- **Exit:** pipes are manageable over HTTP with RBAC.

### Phase 9 — Example template, docs, hardening

**Objective:** the on-ramp and the security pass.

- `example/pipe.example.yaml`: fully populated template (REST + DB + CSV variants
  documented) + a field-reference table in the README.
- A test that loads the example and validates it (keeps template honest).
- Security checklist walk-through (SSRF allowlist, parameterization, redaction,
  encryption, least-privilege) — see §7.
- **Exit:** `make check` green; example validates; security checklist signed off.

---

## 6. Definition of done

All acceptance criteria in
[`docs/requirements/go-pipe.md`](./requirements/go-pipe.md#acceptance-criteria) pass:

1. REST/DB/CSV definition → validate → enable → manual run → mapped rows in the
   throwaway store.
2. Idempotent re-run; a rejection quarantines without failing the run.
3. Discard data plane → re-pull yields identical data; definitions/runs/audit survive.
4. Audit ledger holds only action metadata; identifiers hashed by default.
5. No credential materialization in logs/errors/audit.
6. Parameterized sink writes; config-only table/column names.
7. `make check` green with `libs/go-pipe` in `MODULES`.

---

## 7. Security checklist (run at Phase 9, re-run before release)

- [ ] Secrets are refs only; resolved in memory; redacted in logs/errors/audit.
- [ ] TLS 1.2+; mTLS configured where required; no insecure skip-verify outside dev.
- [ ] Signed requests carry timestamp+nonce (replay protection).
- [ ] Egress allowlist prevents SSRF to arbitrary hosts.
- [ ] Sink writes parameterized; table/column names from validated config only.
- [ ] Field-level encryption (AES-GCM) for marked columns.
- [ ] Least privilege: pipe DB user has no access to other modules' stores.
- [ ] Uploaded CSV treated as untrusted (size cap, encoding/delimiter validation,
      streaming parse, no path traversal).
- [ ] Config validated + versioned; `strictUnknownFields` on by default.

---

## 8. Risks & open questions

1. **DB drivers for `database/sql`** — go-pipe must not force a driver; consumers
   register drivers, and the module imports only `database/sql`. Confirm the
   first target driver (Postgres assumed).
2. **Vault/KMS `Secrets` backend** — env/file backends ship in v1; Vault/KMS are
   interface plugs, not implemented. Confirm they can wait.
3. **Landing-table DDL vs. consumer ownership** — tables are generated into the
   throwaway DB only; no cross-module migration sharing. This is intentional.
4. **Volume** — full-refresh + streaming is the v1 posture; if a single source
   exceeds comfortable batch memory, `pageSize` is the knob. No parallel pulls in v1.

---

## 9. Out of scope (deferred, listed to avoid creep)

Two-way sync, push mode, incremental/CDC, scheduling/webhooks (seam only),
conflict resolution, soft-delete/tombstones, schema auto-discovery, multi-tenant
fan-out, binary/parquet sources, per-record payload hashing in audit.
