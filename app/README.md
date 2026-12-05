# go-util demo API

A runnable Gin app wiring all four libraries together.

## Run

```bash
# from the repo root
make db-up                         # PostgreSQL 16 + MinIO (bucket auto-created)
cd app
DATABASE_DSN='host=localhost user=postgres password=postgres dbname=go_util port=5432 sslmode=disable' \
S3_ENDPOINT='http://localhost:9000' go run .
```

Pass `DATABASE_DSN=:memory:` to run without Docker (file uploads still need MinIO
or another S3 endpoint). The demo seeds an admin user (`admin@example.com` /
`password123`) with an `admin` role, plus a `user` role assigned on registration.

## Endpoint map

| Base | Package | Endpoints |
|---|---|---|
| `/api/auth` | go-auth | register, login, refresh, logout, `/me`, update-password, OTP, password-reset, roles, users, api-keys, permissions |
| `/api/posts` | go-crud | CRUD, `/mine`, `/auditlogs`, `/:id/status`, `/:id/approval/*` |
| `/api/files` | go-file | upload-url, confirm, list, mine, download, metadata, delete |
| `/api/health` | app | health check |

## Try it

```bash
# Login as seeded admin
TOKEN=$(curl -s -X POST localhost:3000/api/auth/login \
  -H 'Content-Type: application/json' \
  -d '{"email":"admin@example.com","password":"password123"}' | jq -r .data.accessToken)

# Create a post (ownership auto-assigned from JWT)
curl -X POST localhost:3000/api/posts \
  -H "Authorization: Bearer $TOKEN" -H 'Content-Type: application/json' \
  -d '{"title":"Hello","content":"World"}'

# List only my posts
curl localhost:3000/api/posts/mine -H "Authorization: Bearer $TOKEN"

# Request a file upload URL, then PUT to the returned uploadUrl, then confirm
curl -X POST localhost:3000/api/files/upload-url \
  -H "Authorization: Bearer $TOKEN" -H 'Content-Type: application/json' \
  -d '{"fileName":"photo.jpg","mimeType":"image/jpeg"}'
```

OTP codes and password-reset tokens are logged to stdout instead of being emailed.
