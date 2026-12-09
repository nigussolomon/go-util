# Agent rules for go-util-demo

Read `skill.md` in this directory for the full contract.

- Services are constructed in `internal/app/registry.go` — never in `app.go`.
- Routes live in `internal/routes/<group>.go` — never in a controller.
- One folder per controller under `internal/app/modules/<name>/`: service and
  controller in separate files.
- Library option builders live in `internal/app/util-config/`.
- `internal/app/modules/*` must not import `internal/routes` or `internal/app`.
- Swagger annotations stay in the controller file.
- Regenerate, don't hand-edit: `go.sum` and `docs/docs.go` are tool output.
- When adding a module: service → controller → registry field → route file.
