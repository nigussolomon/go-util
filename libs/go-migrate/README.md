# go-migrate

Versioned, namespaced schema steps for go-util libraries and their consuming
applications.

## Why

GORM `AutoMigrate` is convenient for development and additive changes, but it is
not an appropriate production schema authority: it has no version history, no
rollback, and can perform destructive DDL implicitly when a struct field is
removed. `go-migrate` makes schema changes explicit, recorded, and checked.

## API

```go
steps := []migrate.Step{
    {
        Version:     1,
        Name:        "baseline",
        Fingerprint: "v0.1.19",
        Up: func(db *gorm.DB) error {
            return migrate.Baseline(db, &botRecord{}, &updateRecord{})
        },
    },
}

err := migrate.Run(ctx, db, "go-bot", steps)
```

- `Run` applies unrecorded steps in ascending version order inside one
  transaction, guarded by a Postgres advisory lock.
- Each namespace has its own version sequence in the shared `schema_migrations`
  table, so libraries and the application cannot collide.
- A change to an already-applied step's fingerprint fails closed unless the
  prior fingerprint is explicitly listed in `AcceptedFingerprints` for that
  same version and name (in which case `Up` is not rerun and the existing
  `schema_migrations` row is left untouched).
- `Baseline` creates missing tables from models without altering existing ones,
  which makes it safe to adopt on databases that predate versioned migrations.
- `Applied` returns the recorded steps for an operational view.

## Policy

- `AutoMigrate` may be used in development for convenience.
- Production uses `Run` exclusively; recorded versions are the schema authority.
- Never change `Fingerprint` on a published step during routine library or
  generator releases. Destructive or data changes require a new version, never
  an edit to an existing step.

## Consumer application layout & rules

Keep `internal/config/migrations.go` as a thin registry (holding `Version: 1`
baseline) and place each subsequent migration (`Version >= 2`) in its own file
under `internal/migrations/`:

```text
internal/
  config/
    migrations.go          # v1 baseline + appends migrations.Steps()
  migrations/
    steps.go               # explicit ordered slice: func Steps() []migrate.Step
    0002_add_orders.go     # one file per migration step
    0003_add_status_idx.go
```

Strict rules for consumer migrations:

1. **Explicit registration only:** Expose `func Steps() []migrate.Step` in
   `steps.go`; never use `init()` auto-registration.
2. **Immutable, release-independent fingerprints:** Use descriptive fingerprints
   (e.g. `"2026-12-21-add-orders-v1"`) and never edit an applied step.
3. **New generated modules require a v2+ step:** `baselineGeneratedModules(db)`
   runs only in v1, so existing production databases need a new step calling
   `migrate.Baseline(db, &model.<NewModel>{})`.
4. **Freeze structs or use explicit SQL in v2+ steps:** Avoid referencing live
   mutable structs in `internal/model/` so historical steps remain reproducible.
5. **Transaction-safe and dialect-safe `Up`:** `Run` executes pending steps in
   one transaction. Prefer `db.Migrator()` or branch on `db.Dialector.Name()`,
   and avoid non-transactional Postgres DDL (`CREATE INDEX CONCURRENTLY`) inside
   `Run`.
6. **Test both fresh DBs and upgrade paths:** Update `migrations_test.go` to
   verify both clean initialization and upgrading from an already-applied prior
   version.

Install with:

```bash
go get github.com/nigussolomon/go-util/libs/go-migrate
```
