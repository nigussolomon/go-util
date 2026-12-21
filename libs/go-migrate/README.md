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

Install with:

```bash
go get github.com/nigussolomon/go-util/libs/go-migrate
```
