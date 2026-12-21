# go-pipe — Multi-source, namespace-per-pipe, and join-safe anonymization

Status: **implemented** (Phases 0–6, 8; Phase 7 remains deferred)

This document is the consolidated plan for extending go-pipe from "one source →
one flattened table" to "a pipe owns an isolated namespace containing multiple
related tables, ingested from many sources, with referentially-safe
anonymization and relation-aware filtering."

## Purpose

- Ingest data from **multiple sources** (REST endpoints, DB tables/queries, CSV
  files) into **one pipe**, stored **normalized** (no flattening) in an isolated
  per-pipe namespace.
- Preserve **referential links** across tables through preprocessing —
  especially under anonymization.
- Keep every existing invariant: read-only pull only, disposable data plane,
  durable control/audit plane, strict validation, credentials-as-refs.

## Non-goals (this pass)

- No write-back, push, sync, incremental load, or scheduling (unchanged from v1).
- No ingest-time join/flattening. Joins happen at **read time** via SQL.
- No cross-pipe queries (isolated by default; opt-in is future work).
- `follow` streams (dependent endpoints) and `stitch-by-key` are **documented but
  deferred** (see Phase 7).

---

## Concepts (canonical terminology)

| Term | Definition |
|---|---|
| **Pipe** | One logical dataset/domain. Owns a **namespace** and N **streams**. |
| **Stream** | One ingress point (REST endpoint / DB table or query / CSV file(s)) landing into **one table** in the pipe's namespace. |
| **Namespace** | The pipe's isolated storage container: a Postgres **schema** or a SQLite **attached DB file**, selected by the driver. |
| **Pseudonym domain** | A named set of columns (across streams) sharing one deterministic key, so the same value anonymizes to the same output everywhere. |
| **FK graph** | Declared `references` relationships used for orphan handling and read-time joins. |

## Decisions locked in

1. **Namespace per pipe** (not a literal `CREATE DATABASE` per pipe). The driver
   abstracts schema-vs-file.
2. **Pipe = list of streams.** Independent streams pull **in parallel**.
3. **No flattening, no ingest-time join.** Joins are read-time SQL in the data
   explorer.
4. A pipe may **mix source types** (REST + DB + CSV).
5. Anonymization is **deterministic and join-safe**: only injective strategies on
   keys, one shared key per pseudonym domain.
6. Parent-filter orphan behavior defaults to **tolerate**; `flag` and `cascade`
   are opt-ins.
7. Cross-pipe queries are **isolated** by default.
8. `follow` streams and `stitch-by-key` are **deferred**.

---

## Phase 0 — Namespace abstraction (data plane)

Make the data plane namespace-aware without changing any pipe behavior yet.

- Add a `Namespace` concept: `create(id)`, `drop(id)`, `list()`, and table
  operations that resolve within a namespace.
- Driver realization:
  - **SQLite**: one file per pipe, `ATTACH`ed into the engine. Deleting the file
    drops the pipe's data plane. The demo/test harness becomes file-backed
    instead of a single `:memory:` database.
  - **Postgres**: `CREATE SCHEMA pipe_<id>`.
- Per-pipe namespace tables are runtime data-plane artifacts. Production schema
  provisioning belongs in `go-migrate`/`go-pipe` baselines; namespace-specific
  landing tables must be created only by validated pipe configuration.
- `drop(namespace)` is the full-refresh seam (drop all tables atomically).

**Verify**

- Two namespaces with the same table name do not collide.
- `drop` removes only the target pipe's tables.
- Migration only touches the target namespace.

---

## Phase 1 — Definition model: pipe = list of streams

Extend `PipeDefinition` from a single `source` to `streams`, backward-compatibly.

```yaml
version: 1
name: orders-domain
streams:
  - name: profile
    source:
      type: rest
      auth: { type: apikey, ref: secret:API_KEY, header: X-API-Key }
      connection: { baseUrl: https://api.example.com }
      pull: { resource: /profiles, pagination: offset, pageSize: 200 }
    schema:
      fields:
        - { name: id, type: string, key: natural }
        - { name: full_name, type: string }
    mapping:
      target: { table: profile }
      identity: { remote: id, local: id }
      fields:
        - { remote: id, local: id, type: string }
        - { remote: full_name, local: name, type: string }

  - name: order
    source: { type: rest, pull: { resource: /orders, pagination: cursor } }
    schema: { fields: [ {name: id, type: string, key: natural}, {name: profile_id, type: string} ] }
    mapping:
      target: { table: order }
      identity: { remote: id, local: id }
      fields:
        - { remote: id, local: id, type: string }
        - { remote: profile_id, local: profile_id, type: string }
      references: [ { table: profile, key: profile_id } ]

  - name: order_item
    source: { type: csv, connection: { files: [/data/items.csv], mode: union } }
    schema: { fields: [ {name: id, type: string, key: natural}, {name: order_id, type: string} ] }
    mapping:
      target: { table: order_item }
      identity: { remote: id, local: id }
      fields:
        - { remote: id, local: id, type: string }
        - { remote: order_id, local: order_id, type: string }
      references: [ { table: order, key: order_id } ]
```

- `StreamDef` = `name` + `source` + `schema` + `mapping` (including `references`)
  + optional `pipeline`.
- Per-stream identity — each table carries its own natural/composite key.
- Validation: unique stream names; unique target table names; `version: 1`;
  unknown-key rejection; every `references.table` points at a declared table.
- Legacy single-`source` definitions remain valid → implicitly one stream.

**Verify**

- Parse and round-trip a multi-stream definition.
- A legacy single-source definition still parses.
- Duplicate stream/table names are rejected.
- `references` to an undeclared table are rejected.

---

## Phase 2 — Engine: parallel independent streams

- Each stream runs its own pull → coerce → pipeline → land into its own table
  (bounded concurrency).
- Per-stream auth: inherit from pipe-level auth, allow per-stream override.
  Per-stream pagination stays independent.
- Run stats aggregate across streams. A failing stream marks the run **partial**
  (or **failed** if nothing landed); the error is recorded per stream. Reuse the
  existing `Batch.Err` propagation semantics.
- Landing DDL and the identity map become per-stream (identity map stays keyed by
  `pipe_id` + stream).

**Verify**

- A multi-endpoint REST fixture lands `profile`, `order`, `order_item`
  correctly.
- A deliberately failing stream marks the run partial while the other streams
  land.
- Counts are available per stream and aggregated.

---

## Phase 3 — CSV union vs split

- CSV stream `connection.files` accepts a list/glob plus `mode: union | split`.
  - `union`: one schema; all files append into **one** table (the common
    multi-file case).
  - `split`: each file is its own table (auto-expands into streams).
- Shared header detection for `union`; per-file schema for `split`.

**Verify**

- Two `union` files → one table with combined rows.
- Two `split` files → two tables.

---

## Phase 4 — Pseudonym domains (join-safe anonymization)

```yaml
policy:
  pseudonym:
    - name: profile_id
      keyRef: secret:ANON_KEY
      fields:
        - profile.id
        - order.profile_id
        - order_item.profile_id
        - invoice.profile_id
```

- A domain binds one `keyRef` to a set of `stream.field` columns. The engine
  resolves the key **once per run** and applies the existing deterministic HMAC
  hash consistently across all tables.
- **Guardrails (validation):**
  - Columns referenced by `references` (FKs) may only use deterministic,
    injective strategies (`hash`/`tokenize`). `generalize`/`suppress`/`mask` on
    a join key → error.
  - Every field in a domain must share the same key (mismatch → error).
  - Type-preserving: coercion keeps the FK type stable on both sides.
- Attribute columns (names, balances, timestamps) may use any strategy.

**Verify**

- Unit tests for each guardrail.
- e2e: `profile` + `order` sharing `profile_id`; pseudonymize the domain; assert
  SQL join counts are identical before/after, and raw IDs never appear in landed
  tables.

---

## Phase 5 — Relation-aware filter/dedupe (orphan handling)

- Parent-table `filter`/`dedupe` can orphan children. Add
  `orphans: tolerate | flag | cascade` (default `tolerate`).
  - `flag`: orphaned child rows go to quarantine with reason
    `orphaned_reference`.
  - `cascade`: child rows are also filtered (requires the declared FK graph).
- Validation: `flag`/`cascade` require the `references` graph to be declared.

**Verify**

- Filter a profile; assert child rows behave per mode.
- `flag` writes quarantine rows.
- `cascade` removes matching children.

---

## Phase 6 — Namespace-aware data explorer

- Table listing scoped per pipe/namespace (namespace-qualified names).
- SQL console: joins across a pipe's tables; set the default namespace
  (`search_path` / `ATTACH`) so unqualified names resolve to the current pipe.
- Read-only guard unchanged (SELECT-only, no multi-statement, no writes).
- Cross-pipe: default isolated.

**Verify**

- UI lists per-pipe tables.
- A SQL join across `order` + `profile` returns joined rows.
- Write attempts are still rejected.

---

## Phase 7 — Deferred (documented, not built now)

- **`follow` streams** — dependent endpoints keyed by parent rows (e.g.
  `/profiles/{id}/orders`), with batching and rate-limit/backoff.
- **`stitch-by-key`** — merge same-entity columns split across sources into one
  table.

---

## Phase 8 — UI + docs + e2e

- Wizard: manage the stream list (add/remove), per-stream source/schema/mapping,
  CSV `mode`, pseudonym domain editor, and orphan-mode selector.
- Spec updates in `docs/requirements/go-pipe.md`; acceptance criteria and
  out-of-scope.
- Full e2e covering the profile/order/order_item/invoice fixture end to end.

---

## File map (implementation targets)

| Area | Files |
|---|---|
| Data plane / namespace | `dataexplorer.go`, new `namespace.go`, `sink.go`, `ddl.go` |
| Definition model | `definition.go`, `validate.go`, `fieldref.go` |
| Engine run loop | `engine.go`, `identity.go`, run stats |
| Connectors | `connector_rest.go`, `connector_db.go`, `connector_csv.go` (files/mode) |
| Pseudonym domains | `stages.go` (anonymize), `pipeline.go`, `secretresolve.go`, `validate.go` |
| Orphan handling | `pipeline.go` (filter/dedupe), `sink.go` (quarantine) |
| Admin API | `routes.go`, `options.go` (permissions) |
| UI | `ui/src/components/DefinitionWizard.tsx`, data explorer, `definitions/model.ts`, `api/client.ts` |

---

## Acceptance criteria

1. A single pipe ingests REST (multi-endpoint), DB, and CSV (union + split)
   sources into multiple normalized tables in one namespace.
2. Independent streams run in parallel; per-stream failure yields a correct
   aggregate run status.
3. Pseudonymizing a shared key across tables preserves join results; raw values
   never land.
4. Invalid anonymization on a join key is rejected at validation time.
5. Parent filtering has explicit orphan semantics (`tolerate`/`flag`/`cascade`).
6. The data explorer lists and joins within a pipe's namespace, read-only.
7. Legacy single-source definitions still validate and run unchanged.

## Out of scope

- Write-back, push, sync, incremental load, scheduling.
- Cross-pipe queries (isolated by default).
- `follow` streams and `stitch-by-key` (deferred).
