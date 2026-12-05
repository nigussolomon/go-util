# Local database stack

PostgreSQL 16 and MinIO (S3-compatible), plus a one-shot `createbuckets` job
that creates the bucket named by `S3_BUCKET` (default `go-util`).

```bash
# from anywhere in the repo
make db-up        # docker compose -f db/docker-compose.yml up -d
make db-logs
make db-down      # containers stop; volumes are preserved
```

| Service | Port | Notes |
|---|---|---|
| PostgreSQL | `5432` | DB/user/password from `.env` (see root `.env.example`) |
| MinIO API | `9000` | S3 endpoint used by `go-file` |
| MinIO console | `9001` | Web UI (root user/password from `.env`) |

`db/migrations/` and `db/seed/` hold reference SQL and seed data, added as
features are implemented (Phase 1+).
