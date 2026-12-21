# Demo app — Requirements

## Purpose

A runnable reference that proves the libraries work together and gives developers
a copy-paste starting point: the `go-util` demo API (`app/`) exercising **every**
feature of `go-error`, `go-auth`, `go-crud`, and `go-file`, with a matching `db/`
compose stack (PostgreSQL + MinIO) and seed data.

Direct analogue of `nest-util`'s `apps/demo-api`.

## Layout

```
app/
├── go.mod
├── main.go
├── internal/
│   ├── app/          # router assembly, global middleware (error handler, response)
│   ├── auth/         # goauth wiring + permission registry
│   ├── user/         # User entity + go-crud resource
│   ├── post/         # Post entity (ownership + status + approval + audit)
│   ├── comment/      # Comment entity (ownership)
│   └── file/         # gofile wiring
└── README.md
```

## Feature coverage (must exercise)

| Area | Via |
|---|---|
| Error handling | `LocalizedErrorHandler` global middleware |
| Response wrapping | `ResponseMiddleware` global |
| Auth core | register/login/refresh/logout/me/update-password |
| OTP | `POST /auth/otp/request` + `/login` (logged code) |
| Password reset | request/reset (logged token) |
| Verification | optional demo toggle |
| Onboarding | optional demo toggle |
| RBAC | `Post` guarded by `JwtAuthMiddleware` + `PermissionsMiddleware` |
| API keys | `POST /auth/api-keys` + `x-api-key` access |
| User management | `GET/POST/PATCH/DELETE /auth/users` |
| CRUD | `Post` resource: filters, pagination, cursor, hooks |
| Ownership | `Post` `/mine` + `EnforceOwnership` (`author_id`) |
| Status pipeline | `Post` draft→pending→approved→published + `OnTransition` log |
| Approval pipeline | `Post` submit/approve/reject/request-modification/resubmit |
| Audit | `AuditService` writes + `/auditlogs` |
| Files | upload-url → confirm → download → list/mine/get/delete |

The `user/` and `post/` resources demonstrate the canonical `User` and `Post`
structs — including the full auth columns with `json:"-"` on password/token/OTP/
verification columns — so developers copy the exact `gorm`/`json` tags.

## `db/`

- `db/docker-compose.yml` — `postgres:16` and `minio` (with healthchecks).
- Database schema authority is `go-migrate` plus library/app versioned baselines.
  Development may use GORM `AutoMigrate` as an additive convenience, while
  production calls versioned `Migrate` functions and records one namespaced
  baseline per library and app.
- `db/seed/` — seed roles (`admin`, `user`), a super-admin user, and sample posts.

## Requirements

- `docker compose -f db/docker-compose.yml up` then `go run ./app` starts a
  working API at `:3000` (or `PORT`), Swagger at `/api/docs` (optional).
- `.env.example` documents every secret (JWT, refresh, S3, DB).
- The app passes `go vet` and `go test ./...`.
- `README.md` includes curl examples for the headline flows (register → login →
  create post → list mine → upload file).

## Acceptance criteria

- A fresh `git clone` + `docker compose up` + `go run ./app` reaches the full demo
  without code changes.
