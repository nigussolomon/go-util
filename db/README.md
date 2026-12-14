# Local database stack

PostgreSQL 16 and RustFS (S3-compatible), plus a one-shot `createbuckets` job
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
| S3 API (RustFS) | `9000` | S3 endpoint used by `go-file` |
| S3 console (RustFS) | `9001` | Web UI (root user/password from `.env`) |

The demo app applies its development schema and seed data on startup. This
directory is the standalone PostgreSQL/RustFS stack used by the root
`make db-up` target; the app-local compose file also includes the OTLP
Collector and Prometheus services.
