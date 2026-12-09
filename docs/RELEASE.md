# Releasing go-util

Every library is an independent Go module. During development they reference each
other through **local `replace` directives** in each `go.mod` (e.g.
`replace github.com/nigussolomon/go-util/libs/go-error => ../go-error`). These must be removed
before publishing, because an untagged `v0.0.0` local path cannot be resolved by
`go get` on another machine.

## Publishing order

`go-error` has no internal deps. `go-auth`, `go-crud`, and `go-file` all depend on
`go-error`. `go-file` depends only on `go-error`. Tag in dependency order so each
module's `go.mod` can point at a real, resolvable version of its prerequisites:

1. `go-error`
2. `go-auth`
3. `go-crud`
4. `go-file`

The demo app (`app/`) is not published; it keeps its local `replace` directives and
is intended to run from this workspace.

## Steps per module

```bash
cd libs/go-error

# 1. Remove local replace lines from go.mod
#    (keep everything else; the require entries now point at the next version)
#    Example: delete `replace github.com/nigussolomon/go-<x> => ../go-<x>`

# 2. Tidy so go.mod/go.sum reference published versions of prerequisites
go mod tidy

# 3. Tag and push
VERSION=v1.0.0
git tag ${VERSION}
git push origin ${VERSION}

# 4. Repeat for go-auth, go-crud, go-file (each must require the just-tagged
#    prerequisite versions, e.g. `go get github.com/nigussolomon/go-util/libs/go-error@v1.0.0`)
```

## After tagging

- `go get github.com/nigussolomon/go-util/libs/go-crud@v1.0.0` resolves cleanly because its
  `go.mod` now references published tags, not local paths.
- The `app/` module intentionally keeps local `replace` directives — it is a
  workspace demo, not a published module.

## Versioning note

All modules are declared with `go 1.25` (required by `golang.org/x/net`). Bumping
a prerequisite's version means a consuming module should `go get` the new tag; the
local `replace` directives are only for monorepo development.
