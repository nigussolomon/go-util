# go-util — E2E Verification Gate Plan (implementation handoff)

> **Chosen outcome:** a single, **black-box** end-to-end suite that runs the real
> demo binary against real **PostgreSQL + MinIO**, asserts every feature the four
> libraries claim, and is enforced by a **fail-closed coverage manifest**. This is
> the verification gate: it fails CI when any claimed feature is untested, any
> route/documentation path is uncovered, or any secret leaks in a response.

This document is a complete handoff for the implementing agent. Implement it as
written. The "Non-negotiable constraints" section (§10) is binding.

---

## 1. Goal

Prove, from outside the process boundary, that **everything the libraries claim**
is wired and working in the demo app, and make that proof an automatic, failing CI
gate — not a manual checklist.

Pass = fresh environment (`make db-up` + `make e2e`) runs the full suite green,
coverage manifest 100% satisfied, zero secret leakage, swagger parity clean.

---

## 2. Decision (and why this is the best outcome)

| Decision | Choice | Rejected alternative & why |
|---|---|---|
| Harness | **Black-box subprocess** over the real `app` binary | In-process `httptest` — cannot prove the real `config.Load()` path, real env wiring, or the presigned **S3/MinIO** flow (go-file's core claim) |
| Backing services | **PostgreSQL + MinIO** (`db/docker-compose.yml`) | SQLite + mock S3 — loses the `23505 → 422` duplicate-key mapping and real presigned upload/download |
| Runner language | **Go test package** (`e2e/`, stdlib only) | Shell — no structured HTTP/JSON assertions, fragile ordering |
| Feature coverage | Enable **Verification + Onboarding** in the demo | Env-toggled-off features — leaves two claimed feature areas unverifiable, defeating the gate |
| Rate limit / lockout in bulk run | **Env-gated bypass** (default OFF), dedicated abuse suite verifies limits | Unconditionally disabling limits — would weaken a security default |
| Enforcement | **Fail-closed coverage manifest** | Hand-maintained test list — silent drift |

---

## 3. File layout to create

```
e2e/
├── go.mod                  # module github.com/nigussolomon/go-util/e2e (go 1.25, ZERO deps — stdlib only)
├── manifest.yaml           # the fail-closed claim→route→scenario manifest (§6)
├── main_test.go            # TestMain: env prep, build demo, start subprocess, teardown
├── harness.go              # http client, auth helper, stderr code capture, readiness polls
├── suites/
│   ├── errors_test.go
│   ├── auth_test.go        # core auth + OTP + reset
│   ├── rbac_test.go        # roles, users, api-keys, permissions
│   ├── crud_test.go        # posts: filters/pagination/cursor/ownership/status/approval/audit
│   ├── files_test.go       # presigned upload/download against MinIO
│   ├── abuse_test.go       # rate limit + lockout (separate process, limits ON)
│   └── swagger_test.go     # doc.json + index.html + parity
└── sweep_test.go           # secret-leakage sweep over every captured response
```

`make check` must keep its exact `MODULES` list (do **not** add `./e2e` to it). The
e2e module runs only under `make e2e`.

Add `e2e/` to `go.work` with `go work use ./e2e` if a `go.work` is present, so the
module is valid in the workspace, but never let `make check`/`make build` target it.

---

## 4. Enabling changes — demo app only (libraries MUST NOT change)

Make these changes to `app/` only. Any of the four libraries is a black box under
test; do not edit them to make a test pass.

1. **Enable Verification and Onboarding** in `app/internal/app/app.go`:
   ```go
   Verification: &goauth.VerificationOptions{DeliverCode: logOTP},
   Onboarding:    &goauth.OnboardingOptions{DeliverCode: logOTP},
   ```
   `applyDefaults` turns these on (they are currently `nil`). This makes the demo
   exercise every feature. Consequence to handle:
   - New registrations are now `is_verified=false`; login before verify returns
     `401 AUTH_UNVERIFIED`. Update any existing demo test/README that assumed
     register → login succeeds immediately.
   - The seeded admin already has `IsVerified:true`, so admin flows are unaffected.

2. **Rate-limit / lockout bypass seam** (the *only* behavior toggle allowed):
   - Add `DisableRateLimit bool` to `internal/config/config.go`, set from
     `os.Getenv("E2E_DISABLE_RATE_LIMIT") == "true"` (default **false**).
   - When true, pass `RateLimit: nil` and `LoginAttempts: nil` to `goauth.New`
     (i.e., feature off). **Default behavior must be unchanged** — rate limiting and
     lockout stay ON when the env var is absent.

3. **Code-capture file (recommended, for robust OTP/reset/verification/onboarding):**
   - Add optional `E2E_CODE_CAPTURE_FILE`. When set, `logOTP`/`logReset` append
     `identifier<TAB>code` lines to that file **in addition to** the existing
     `log.Printf`. Do not remove or alter the existing log line (format:
     `[demo] OTP for X: CODE (expires …)` and `[demo] reset token for X: CODE`).

4. Re-run `make check` and `make swagger` (the generated doc already contains the
   `/auth/verify*` and `/auth/onboarding/*` paths), and confirm `make swagger-check`
   stays green.

---

## 5. Harness specifics

- `TestMain` flow (in order):
  1. Read env: `DB_DSN` (or default Postgres DSN), `S3_ENDPOINT=http://localhost:9000`.
  2. Assert Postgres + MinIO reachable (poll health; fail, never skip, on timeout).
  3. Drop/recreate schema (fresh DB per run — no leftover state).
  4. `go build -o /tmp/go-util-demo ./app` (build from repo root; fail on error).
  5. Start the binary with env: `PORT=<free port>`, `DATABASE_DSN=<fresh dsn>`,
     `S3_ENDPOINT=http://localhost:9000`, `S3_REGION`, `S3_BUCKET`, credentials,
     `E2E_DISABLE_RATE_LIMIT=true`, `E2E_CODE_CAPTURE_FILE=/tmp/go-util-e2e-codes`.
  6. Wait for `/api/health` (poll, timeout).
  7. Run suites in §8 order.
  8. Run coverage + secret sweep (§9).
  9. Stop process, teardown.
- `harness.go` helpers:
  - `request(method, path, body, token) (status, body)` — JSON client.
  - `login(email, pw) token` / `adminToken()` — seed `admin@example.com`/`password123`.
  - `captureCode(identifier)` — read the capture file (or tail stderr) for the
    latest `identifier<TAB>code` line; poll with timeout; fail if never appears.
  - `uniqueEmail()` — timestamp/uuid-suffixed, so register/login never collide.
- Readiness/async checks use polling with timeouts. **No `time.Sleep`-based
  assumptions** where a poll is possible.
- If the subprocess exits non-zero mid-run, the suite **fails** (never skips).

---

## 6. Coverage manifest (`e2e/manifest.yaml`) — the fail-closed source of truth

Schema:

```yaml
version: 1
scenarios:
  - id: A1_register_valid           # unique, stable id
    claims: [go-auth.register]       # what the libraries claim
    route: POST /api/auth/register
    requires: []                     # e.g. ["admin"] or ["code:<identifier>"]
    expect:
      status: 201                    # exact, or a list of allowed statuses
      body:                          # at least one structural assertion required
        has: [data.accessToken, data.refreshToken]
        missing: [password, refresh_token, access_token]
    notes: "reason for any nuance"
  - id: X9_conditional_route
    route: POST /api/auth/onboarding/start
    # routes that only exist when a feature toggle is ON are listed with
    # `conditional: true` and covered by the toggle-ON variant run.
    conditional: true
```

**Enforcement rules (the gate fails if violated):**

1. Every `scenarios[*].id` must be produced by a passing test. The runner maps test
   results to manifest ids; an id with no passing result = **FAIL**.
2. Every route actually registered in gin (captured from the boot log) must appear
   in the manifest, or in a short `ignored:` list where **each entry has a written,
   verified reason** (e.g. "conditional: feature disabled"). Blanket
   `ignore: true` with no reason is **not allowed**.
3. Every `paths` key in `/swagger/doc.json` must appear in the manifest (or the
   same justified `ignored:` list). This pins docs ↔ implementation ↔ tests.
4. `expect.status` and `expect.body.has/missing` are exact. A test that only checks
   "status == 2xx" does not satisfy `body` requirements.
5. The manifest is committed. It may be extended only to add scenarios; **never to
   delete a claim or loosen an assertion** without an explicit PR comment.

---

## 7. Test matrix (implement all of these)

Legend: statuses are per the requirements docs; where a code could legitimately
vary, the allowed set is listed and the exact observed value is pinned in the
manifest during implementation. `code` = the `go-error` `ErrorKey`.

### 7.1 go-error (assert on every failure path)
| id | Scenario | Assert |
|---|---|---|
| E1 | `POST /api/auth/register` bad email | 400; body `{status:"error", code, message, statusCode:400, details:null, timestamp, path}` |
| E2 | `GET /api/posts/999999` | 404; `code ∈ {CRUD_ENTITY_NOT_FOUND, NOT_FOUND}` |
| E3 | `GET /api/auth/me` no token | 401; `code=AUTH_UNAUTHORIZED` |
| E4 | non-admin `GET /api/auth/users` | 403; `code=AUTH_PERMISSION_DENIED` |
| E5 | any error response | body contains no SQL, no stack trace, no raw input |
| E6 | register duplicate email | 409/422; stable `code`; no raw DB text |
| E7 | any error (default run) | `details == null` |
| E8 | same error, `DEBUG=true` variant run | `details != null` |

### 7.2 go-auth core (note: Verification is now ON)
| id | Scenario | Assert |
|---|---|---|
| A1 | register valid | 201; `has [data.accessToken, data.refreshToken]` (or the exact register contract pinned from `auth.go`) |
| A2 | register bad email | 400 `VALIDATION_FAILED` |
| A3 | register `<8` password | 400 |
| A4 | register duplicate | 409/422, no leak |
| A5 | login admin | 200 tokens |
| A6 | login wrong password | 401 `AUTH_INVALID_CREDENTIALS` |
| A7 | login unknown email | 401, **body identical** to A6 (modulo timestamp/path) |
| A8 | refresh valid → replay | 200 new pair; **replay old refresh → 401** |
| A9 | logout (Bearer) | 200; old access token → 401 |
| A10 | `GET /api/auth/me` | 200; `has [email]`; `missing [password, refresh_token, access_token]` |
| A11 | `GET /api/auth/me` no token | 401 |
| A12 | `GET /api/auth/me/permissions` | 200; array ⊇ `{posts.read, files.read, profile.edit}` (user role) |
| A13 | update-password wrong current → correct | wrong → 4xx; correct → 200; old pw fails, new succeeds |
| A14 | register → verify → login | register 201; login before verify 401 `AUTH_UNVERIFIED`; `POST /api/auth/verify` with `captureCode(email)` → 200; login after → 200 |

### 7.3 go-auth OTP / reset / verification
| id | Scenario | Assert |
|---|---|---|
| O1 | `POST /api/auth/otp/request` | 200; `captureCode` returns a code |
| O2 | otp/login wrong code | 400 `AUTH_OTP_INVALID` |
| O3 | otp/login correct code | 200 tokens; **reuse → 400** |
| R1 | password-reset request (existing **and** unknown email) | both 200, identical shape (anti-enumeration) |
| R2 | reset with `captureCode` token | 200; old pw fails, new works; prior sessions 401 |
| V1 | verify wrong code | 400; verify correct → 200 (see A14) |

### 7.4 go-auth RBAC / roles / users / API keys (admin + negative)
| id | Scenario | Assert |
|---|---|---|
| P1 | `GET /api/auth/permissions` (admin) | 200 list |
| P2 | super-admin bypass | admin accesses every admin-only route → 200 |
| U1 | list users (admin) | 200 paginated |
| U2 | create user (admin) | 201; login works |
| U3 | get user | 200 sanitized |
| U4 | patch user | 200; password never in body |
| U5 | activate/deactivate | 200; deactivated login → 401 |
| U6 | delete user | 200; login → 401/404 |
| U7 | assign/remove/list user roles | 200 |
| U8 | non-admin → `/auth/users` | 403 `AUTH_PERMISSION_DENIED` |
| R1 | create role (admin) | 201 |
| R2 | assign/remove role permissions | 200 |
| R3 | **custom restricted role**: admin creates role w/o `posts.create`, assigns to a user | that user `POST /api/posts` → 403 |
| K1 | create API key (admin) | 201; `key` prefix `nuk_live_`; not shown again in list |
| K2 | request with `x-api-key` | 200 |
| K3 | revoke key | 200; `x-api-key` → 401 |
| K4 | assign/remove role to key | 200 |

### 7.5 go-crud (posts)
| id | Scenario | Assert |
|---|---|---|
| C1 | list + pagination | 200; `meta {page,limit,total,totalPages}` |
| C2 | filter `?filter[title_cont]=` | 200 filtered subset |
| C3 | sort `?orderBy=title&orderDirection=asc` | 200 ordered |
| C4 | cursor `?cursor=` | 200; `meta {hasNext, nextCursor}` |
| C5 | create (Bearer) | 201; `authorId == caller` |
| C6 | create missing title | 400 `VALIDATION_FAILED` |
| C7 | findOne | 200; missing → 404 `CRUD_ENTITY_NOT_FOUND` |
| C8 | mine | 200; only caller's rows |
| C9 | update (PATCH) | 200; partial patch honored |
| C10 | delete | 200; findOne → 404 |
| C11 | ownership: user B on user A's post | 404 (no existence leak) |
| C12 | status: draft→pending | 200; invalid edge → 400 `CRUD_STATUS_INVALID_TRANSITION` |
| C13 | approval submit/approve | 200; state transitions |
| C14 | approval reject | 200 rejected |
| C15 | request-modification | 200; modifications captured |
| C16 | resubmit (+ resubmit-check) | 200; unsolicited → 400 `CRUD_APPROVAL_RESUBMIT_NOT_SATISFIED` |
| C17 | audit logs | 200; entries for create/update/delete |
| C18 | bypass: admin reads other's post | 200 |

### 7.6 go-file (real MinIO)
| id | Scenario | Assert |
|---|---|---|
| F1 | `POST /api/files/upload-url` | 200 `{uploadUrl, key, fileId}` |
| F2 | disallowed mime | 400 `FILE_INVALID_MIME` |
| F3 | `PUT <uploadUrl>` to MinIO | 2xx |
| F4 | `POST /api/files/confirm` | 200 `File` (size/key) |
| F5 | list + mine | 200; `/mine` owner-scoped |
| F6 | download URL + `GET` it | 200 presigned; object returns 200 bytes |
| F7 | get | 200 metadata |
| F8 | update | 200; description/tags persisted |
| F9 | delete | 200; get → 404; object gone from MinIO |
| F10 | ownership: user B deletes A's file | 403/404 |

### 7.7 Swagger
| id | Scenario | Assert |
|---|---|---|
| S1 | `GET /swagger/doc.json` | 200; valid OpenAPI 2.0 |
| S2 | `GET /swagger/index.html` | 200 |
| S3 | parity | doc paths ↔ gin routes ↔ manifest all covered (fail-closed) |

### 7.8 Abuse suite (separate process, limits ON — do not use the bypass env)
| id | Scenario | Assert |
|---|---|---|
| L1 | exceed login rate limit (same IP) | 429/401 (generic) |
| L2 | exceed OTP request rate limit | 429/400 |
| L3 | login lockout after `MaxAttempts` failures | locked → 401 (generic), even with correct password |
| L4 | register rate limit | 429/400 |

### 7.9 Secret sweep (mandatory final pass)
- Scan **every** response captured during the run for: any returned `refreshToken`,
  the literal seeded password `password123`, any OTP/reset/verification code, any
  raw API key — except the single `POST /api/auth/api-keys` create response (which
  must return the raw key once). **Any other hit = FAIL.**

---

## 8. Execution order

`auth core → OTP/reset/verify → RBAC/roles/users/api-keys → CRUD → files →
swagger/parity → secret sweep`. Abuse suite runs last in its own process.

State isolation: unique emails everywhere; fresh DB per run; per-run bucket prefix
for MinIO; delete created fixtures where cheap.

---

## 9. Gate wiring

- `Makefile`: add `.PHONY: e2e` target that runs `make db-up`, then `go test ./e2e/...`.
- `.github/workflows/ci.yml`: add a `e2e` job that runs **after** `verify`, using
  the `postgres` + `minio` services, `make db-up`, `make e2e`.
- `make check` remains unchanged (e2e is not in `MODULES`).

---

## 10. Non-negotiable constraints (binding on the implementing agent)

1. **Do not modify the four libraries** (`go-error`, `go-auth`, `go-crud`,
   `go-file`) to make a test pass. They are the system under test. If the e2e
   reveals a real library bug, fix it **in the library** with a dedicated unit test
   and a clear commit message — never work around it in the e2e.
2. **Do not weaken any security default.** Rate limiting, login lockout, and
   verification must stay ON by default. The only allowed toggle is the
   `E2E_DISABLE_RATE_LIMIT` env (default off), used solely by the bulk suite; the
   abuse suite verifies the defaults are real.
3. **No `t.Skip` / `SkipNow` in CI.** A scenario may be skipped only for a
   documented, env-dependent reason and must still be *reported* and counted, so
   coverage cannot silently drop. Skipping to get green is not permitted.
4. **No blanket ignore in the manifest.** Every uncovered route/doc path needs a
   written, verified reason. Removing a claim or loosening an assertion requires an
   explicit PR comment.
5. **Every test asserts status + at least one structural body check.** "Status 200"
   alone does not satisfy the gate.
6. **Fail on process crash.** A subprocess that exits non-zero fails the run; it is
   never treated as "feature not enabled".
7. **Fresh environment.** The run must start from a dropped/recreated schema and a
   clean MinIO prefix; it must not depend on prior state.
8. **Determinism.** Use readiness polling (timeouts) instead of fixed sleeps;
   unique identifiers everywhere; no reliance on wall-clock timing.
9. **Swagger must stay in sync.** After enabling Verification/Onboarding, run
   `make swagger` and `make swagger-check`; the committed doc and the manifest must
   agree with the live routes.
10. **Existing gates must stay green.** `make check` (fmt/vet/test/build) and
    `make swagger-check` must pass. The e2e is additive, not a replacement.
11. **Secret sweep is mandatory and runs last** (§7.9). It may not be disabled or
    "sampled" — it scans all captured bodies.

---

## 11. Definition of done

- `make db-up && make e2e` passes on a clean checkout.
- Every §7 scenario has a passing test; every manifest id resolves to a result.
- Parity check green (gin routes ↔ doc.json ↔ manifest).
- Secret sweep green.
- `make check` and `make swagger-check` still green.
- CI `e2e` job is wired and required on PRs.
