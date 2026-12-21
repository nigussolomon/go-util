# Releasing go-util

Every library is an independent Go module. During development they reference each
other through **local `replace` directives** in each `go.mod` (e.g.
`replace github.com/nigussolomon/go-util/libs/go-error => ../go-error`). These must be removed
before publishing, because an untagged `v0.0.0` local path cannot be resolved by
`go get` on another machine.

## Publishing order

Tag in dependency order so each module's `go.mod` can point at a real, resolvable
version of its prerequisites:

1. `libs/go-migrate` (no internal deps)
2. `libs/go-error` (no internal deps)
3. `libs/go-audit` (no internal deps)
4. `libs/go-auth` (depends on `go-error`, `go-audit`, `go-migrate`)
5. `libs/go-crud` (depends on `go-error`, `go-audit`, `go-migrate`)
6. `libs/go-file` (depends on `go-error`, `go-migrate`)
7. `libs/go-notify` (depends on `go-error`, `go-migrate`)
8. `libs/go-pipe` (depends on `go-error`, `go-audit`, `go-migrate`)
9. `libs/go-bot` (depends on `go-error`, `go-audit`, `go-migrate`)
10. `cmd/go-util-gen` (generator wrapper & embedded templates referencing released library versions)

The demo app (`app/`) is not published; it keeps its local `replace` directives and
is intended to run from this workspace.

## Steps per module

```bash
cd libs/<module>

# 1. Remove local replace lines from go.mod
#    (keep everything else; update internal require entries to the new tag)

# 2. Tidy so go.mod/go.sum reference published versions of prerequisites
go mod tidy

# 3. Tag and push (module-scoped tag matching Go module subpath rules)
VERSION=v0.1.22
git tag libs/<module>/${VERSION}
git push origin libs/<module>/${VERSION}
```

For the generator after all library tags are pushed:

```bash
# Ensure default libsVersion in cmd/go-util-gen matches ${VERSION}
GEN_VERSION=v0.1.55
git tag cmd/go-util-gen/${GEN_VERSION}
git push origin cmd/go-util-gen/${GEN_VERSION}
```

## After tagging

- `go get github.com/nigussolomon/go-util/libs/go-crud@v0.1.22` resolves cleanly
  because its `go.mod` references published tags, not local paths.
- Standalone projects created with `go-util-gen new` (without `--local-libs-dir`)
  resolve the newly tagged library APIs directly.
- The `app/` module intentionally keeps local `replace` directives — it is a
  workspace demo, not a published module.

## Migration fingerprint stability

Never bump a published migration step's `Fingerprint` (in `libs/*/migrations.go`
or `cmd/go-util-gen/templates/internal/config/migrations.go.tmpl`) during a
routine library or generator release. `go-migrate` checks recorded checksums in
`schema_migrations` and fails closed on drift.

- Keep existing `Version: 1` (`"baseline"`) fingerprints immutable across
  releases.
- Preserve any `AcceptedFingerprints` entries needed for already-published
  checksums (for example, `"v0.1.19"` and `"v0.1.20"` alongside `"v0.1.21"`).
- Publish schema changes as a new `Step` version (`Version: 2`, etc.) rather
  than mutating an applied step.

## Versioning note

All modules are declared with `go 1.25` or newer (required by `golang.org/x/net`).
Bumping a prerequisite's version means a consuming module should `go get` the new
tag; the local `replace` directives are only for monorepo development.
