# go-util — Swagger/OpenAPI Documentation Plan

> Approach: **Option A — `swaggo/swag`** (comment-driven codegen), mirroring
> `nest-util`'s auto-generated `@nestjs/swagger` docs as closely as Go permits.
>
> Status: **implemented** — milestones 0–6 complete; `make swagger` regenerates
> `app/docs`, `make swagger-check` gates staleness in CI, and `/swagger/index.html`
> serves the UI with the Bearer scheme.

---

## 1. Goal

Give every library auto-generated, interactive Swagger docs — the Go equivalent of
what `nest-util` gets from `@nestjs/swagger` — so a consumer can open
`/swagger/index.html` and exercise the auth, CRUD, and file endpoints.

Accepted scope:

- `go-auth` and `go-file` endpoints are fully annotated **in the library**, so any
  consumer gets them documented for free (via `swag init`).
- `go-crud` endpoints are **generic**, so their concrete schemas depend on the
  consumer's entity/DTO types; their Swagger annotations live **in the consumer**
  (the demo app demonstrates the canonical pattern for `Post`).
- The demo app serves the merged document at `/swagger/*any`.
- `go-error` needs no Swagger (it exposes middleware + error types, no HTTP routes).

---

## 2. How nest-util does it (reference)

`nest-util` uses `@nestjs/swagger`, which is **reflection over decorators at
runtime**:

| nest-util | Purpose |
|---|---|
| `@ApiProperty({ example, description, type })` on DTO fields | request/response schemas |
| `@ApiTags`, `@ApiOperation({ summary })` | grouping + summary |
| `@ApiBody({ type })`, `@ApiResponse({ status, description })` | body + responses |
| `@ApiBearerAuth()` | mark protected endpoints |
| `DocumentBuilder().addBearerAuth()` + `SwaggerModule.createDocument/setup` | build + serve the doc |

Libraries own their endpoints via **controller factories**
(`CreateAuthController(options)`, `CreateNestedCrudController(CreateDto, UpdateDto, Entity)`)
that return controller classes with Swagger decorators baked in, parameterized by
the concrete types the consumer passes in.

### The Go mapping

Go has no decorators and no runtime annotation reflection. `swaggo/swag` is the
closest analogue: it **parses Go source comments at build time** (`swag init`) and
generates a `docs/` package (`swagger.json` + `docs.go`), served by `gin-swagger`.

| nest-util | swaggo/swag |
|---|---|
| `@ApiProperty` | struct `json`/`validate` tags (reflected automatically) |
| `@ApiTags` / `@ApiOperation` | `@Tags` / `@Summary`, `@Description` comments |
| `@ApiBody({ type })` | `@Param payload body SomeDTO true` |
| `@ApiResponse` | `@Success` / `@Failure` |
| `@ApiBearerAuth` | `@Security Bearer` + `@securityDefinitions.apikey Bearer` |
| `SwaggerModule.setup('api/docs')` | `ginSwagger.WrapHandler(swaggerfiles.Handler)` |

Key constraint: swag annotations must sit on a **named function declaration**
(or a named type for the global info) — never on a closure.

---

## 3. Key design decisions

1. **Annotations live in the libraries** for `go-auth` and `go-file`. The current
   `RegisterRoutes` registers closures; we lift each closure into a **named HTTP
   handler method** on `*Service` and annotate it. `RegisterRoutes` keeps its
   signature and simply wires the named methods (public API unchanged).

2. **go-crud stays generic; its Swagger annotations live in the consumer.** swag
   cannot express a generic schema (`@Success 200 {object} E` is impossible — the
   entity type is only concrete at the call site). This mirrors nest-util, where the
   CRUD controller is instantiated with the consumer's concrete DTO/Entity types.
   The demo app carries a canonical annotated "controller" for `Post`; the library
   ships a documented template + the named handler methods consumers wire to.

3. **Libraries add zero new runtime dependencies.** swag comments are just comments;
   only the demo app depends on `gin-swagger`, `swaggerfiles`, and `swag` (the
   generated `docs` package uses `swag`).

4. **Docs are generated into the demo app** (`app/docs/`), committed, and verified
   in CI (regenerate + `git diff --exit-code`). External consumers regenerate their
   own docs with `swag init --parseDependency` (picks up library annotations from
   the module cache).

5. **Security scheme** is one global `@securityDefinitions.apikey Bearer` (header
   `Authorization`). Protected handlers get `@Security Bearer`; public handlers
   (register/login/refresh/OTP/reset/verify) omit it.

---

## 4. Tooling & dependencies

**Build-time tool (installed, not a module dep):**

```bash
go install github.com/swaggo/swag/cmd/swag@latest
```

**Demo app runtime deps (`app/go.mod`):**

```
github.com/swaggo/gin-swagger
github.com/swaggo/files
github.com/swaggo/swag          // used by the generated app/docs package
```

Add via `go get github.com/swaggo/gin-swagger github.com/swaggo/files github.com/swaggo/swag`.

---

## 5. Refactor plan per library

### 5.1 go-auth (`libs/go-auth`)

**Current:** `RegisterRoutes(rg *gin.RouterGroup, s *Service)` builds `rg.POST("/register", middleware, func(c){...})` closures.

**Target:** each closure becomes a named method on `*Service` (unexported, so the
public surface stays the same), annotated with swag comments.

```go
// Before
rg.POST("/register", s.rateLimitMiddleware("register", …), func(c *gin.Context) { … })

// After
func (s *Service) handleRegister(c *gin.Context) { … }

// handleRegister godoc
// @Summary      Register a new user
// @Tags         authentication
// @Accept       json
// @Produce      json
// @Param        payload body RegisterDTO true "Registration payload"
// @Success      201 {object} AuthUser
// @Failure      409 {object} goerror.AppError "Email already exists"
// @Failure      403 {object} goerror.AppError "Registration disabled"
// @Router       /auth/register [post]
```

The DTO (`RegisterDTO`, `LoginDTO`, etc.) is already a struct with `json` tags —
swag reflects it into the request schema automatically (the `@ApiProperty` analogue).

**Handler inventory to lift + annotate:**

| Method | Route | Auth | Request body |
|---|---|---|---|
| `handleRegister` | POST `/auth/register` | public | `RegisterDTO` |
| `handleLogin` | POST `/auth/login` | public | `LoginDTO` |
| `handleRefresh` | POST `/auth/refresh` | public | `RefreshDTO` |
| `handleLogout` | POST `/auth/logout` | Bearer | — |
| `handleMe` | GET `/auth/me` | Bearer | — |
| `handleMePermissions` | GET `/auth/me/permissions` | Bearer | — |
| `handleUpdatePassword` | POST `/auth/update-password` | Bearer | `UpdatePasswordDTO` |
| `handleRequestOTP` | POST `/auth/otp/request` | public | `OTPRequestDTO` |
| `handleOTPLogin` | POST `/auth/otp/login` | public | `OTPLoginDTO` |
| `handleRequestPasswordReset` | POST `/auth/password-reset/request` | public | `PasswordResetRequestDTO` |
| `handleResetPassword` | POST `/auth/password-reset/reset` | public | `PasswordResetDTO` |
| `handleVerify` | POST `/auth/verify` | public | `VerifyDTO` |
| `handleResendVerification` | POST `/auth/verify/resend` | public | `VerifyResendDTO` |
| `handleOnboardingStart` | POST `/auth/onboarding/start` | Bearer + `onboarding.start` | `OnboardingStartDTO` |
| `handleOnboardingComplete` | POST `/auth/onboarding/complete` | Bearer + `onboarding.complete` | `OnboardingCompleteDTO` |
| `handleOnboardingUser` | POST `/auth/onboarding/user` | onboarding JWT | `OnboardingCreateUserDTO` |
| `handlePermissions` | GET `/auth/permissions` | Bearer + `admin.access` | — |
| `handleListRoles` | GET `/auth/roles` | Bearer + `admin.access` | — |
| `handleCreateRole` | POST `/auth/roles` | Bearer + `admin.access` | `CreateRoleDTO` |
| `handleRolePermissions` (PUT/DELETE) | POST/DELETE `/auth/roles/:roleId/permissions` | Bearer + `admin.access` | `RolePermissionsDTO` |
| `handleListUsers` | GET `/auth/users` | Bearer + admin | — |
| `handleCreateUser` | POST `/auth/users` | Bearer + admin | user DTO |
| `handleGetUser` | GET `/auth/users/:userId` | Bearer + admin | — |
| `handleUpdateUser` | PATCH `/auth/users/:userId` | Bearer + admin | user DTO |
| `handleDeleteUser` | DELETE `/auth/users/:userId` | Bearer + admin | — |
| `handleActivateUser` | POST `/auth/users/:userId/activate` | Bearer + admin | — |
| `handleDeactivateUser` | POST `/auth/users/:userId/deactivate` | Bearer + admin | — |
| `handleAssignUserRole` | POST `/auth/users/:userId/roles/:roleId` | Bearer + admin | — |
| `handleRemoveUserRole` | DELETE `/auth/users/:userId/roles/:roleId` | Bearer + admin | — |
| `handleListUserRoles` | GET `/auth/users/:userId/roles` | Bearer + admin | — |
| `handleListAPIKeys` | GET `/auth/api-keys` | Bearer + admin | — |
| `handleCreateAPIKey` | POST `/auth/api-keys` | Bearer + admin | `CreateAPIKeyDTO` |
| `handleDeleteAPIKey` | DELETE `/auth/api-keys/:keyId` | Bearer + admin | — |
| `handleAssignAPIKeyRole` | POST `/auth/api-keys/:keyId/roles/:roleId` | Bearer + admin | — |
| `handleRemoveAPIKeyRole` | DELETE `/auth/api-keys/:keyId/roles/:roleId` | Bearer + admin | — |

> Exact `@Success` object types (e.g. `Tokens`, `AuthUser`, role/user DTOs) and
> route-group prefixes are confirmed during implementation from the current
> `routes.go`.

### 5.2 go-file (`libs/go-file`)

**Current:** `RegisterRoutes(rg *gin.RouterGroup, s *Service)` builds closures; the
service layer already has named methods (`RequestUpload`, `ConfirmUpload`,
`GetDownloadURL`, `GetFile`, `DeleteFile`, `FindAll`, `FindMine`, `UpdateFile`).

**Target:** lift closures into named handler methods and annotate.

| Method | Route | Auth | Body/params |
|---|---|---|---|
| `handleRequestUpload` | POST `/files/upload-url` | Bearer | `RequestUploadDTO` |
| `handleConfirmUpload` | POST `/files/confirm` | Bearer | `ConfirmUploadDTO` |
| `handleListFiles` | GET `/files` | Bearer | query |
| `handleListMyFiles` | GET `/files/mine` | Bearer | query |
| `handleDownloadURL` | GET `/files/:id/download` | Bearer | path `id` |
| `handleGetFile` | GET `/files/:id` | Bearer | path `id` |
| `handleUpdateFile` | PATCH `/files/:id` | Bearer | `UpdateFileDTO` |
| `handleDeleteFile` | DELETE `/files/:id` | Bearer | path `id` |

### 5.3 go-crud (`libs/go-crud`) — generic, consumer-side annotations

**Current:** `RegisterRoutes[E, C, U](rg, service, opts)` — a generic function that
wires closures for FindAll/FindMine/FindOne/Create/Update/Remove/audit/status/
approval.

**Decision:** swag cannot reference the generic `E`/`C`/`U`, so the annotations for
CRUD endpoints cannot live in the library. Instead:

1. The library **optionally exposes named HTTP handler methods** on
   `*Service[E, C, U]` (e.g. `HandleCreate`, `HandleFindAll`, `HandleFindMine`,
   `HandleFindOne`, `HandleUpdate`, `HandleRemove`, `HandleChangeStatus`, approval
   handlers) so consumers can wire routes themselves if they want hand-tuned docs.
   `RegisterRoutes` remains the default one-call wiring path.

2. The **demo app** carries a canonical annotated controller file
   (`app/internal/api/post_controller_annotations.go` or similar) with concrete
   `Post`/`CreatePostDTO`/`UpdatePostDTO` types, e.g.:

```go
// CreatePost godoc
// @Summary      Create a post
// @Tags         posts
// @Accept       json
// @Produce      json
// @Security     Bearer
// @Param        payload body model.CreatePostDTO true "Post"
// @Success      201 {object} model.Post
// @Failure      400 {object} goerror.AppError
// @Router       /posts [post]
```

3. `docs/requirements/go-crud.md` (and the migration guide) document this template
   so any consumer can copy it for their own entities.

**CRUD endpoint inventory (to annotate in the demo app):**

| Route | Method | Summary |
|---|---|---|
| `/posts` | GET | list posts (filters, pagination, cursor) |
| `/posts` | POST | create post |
| `/posts/mine` | GET | list current user's posts |
| `/posts/auditlogs` | GET | audit log |
| `/posts/:id` | GET | get one |
| `/posts/:id` | PATCH | update |
| `/posts/:id` | DELETE | delete |
| `/posts/:id/status` | POST | change status (status pipeline) |
| `/posts/:id/approval` | GET | approval state |
| `/posts/:id/approval/submit` | POST | submit for approval |
| `/posts/:id/approval/approve` | POST | approve |
| `/posts/:id/approval/reject` | POST | reject |
| `/posts/:id/approval/request-modification` | POST | request changes |
| `/posts/:id/approval/resubmit` | POST | resubmit |

---

## 6. Global API info & security scheme

One file, `app/main.go` (or a dedicated `app/docs.go`), carries the global
annotations:

```go
// @title           go-util Demo API
// @version         1.0
// @description     Demo API wiring go-error, go-auth, go-crud, and go-file.
// @BasePath        /api
// @host            localhost:3000
// @schemes         http https
// @securityDefinitions.apikey Bearer
// @in              header
// @name            Authorization
// @tag.name        authentication
// @tag.name        posts
// @tag.name        files
```

Then serve it in `app.go`:

```go
import (
    _ "github.com/nigussolomon/go-util-demo/docs" // generated
    swaggerFiles "github.com/swaggo/files"
    ginSwagger "github.com/swaggo/gin-swagger"
)

router.GET("/swagger/*any", ginSwagger.WrapHandler(swaggerFiles.Handler))
```

---

## 7. Generation & serving

Generate from the demo app (monorepo, using the local `replace` paths):

```bash
cd app
swag init -g main.go -o ./docs \
  -d ./ \
  -d ../libs/go-auth \
  -d ../libs/go-crud \
  -d ../libs/go-file \
  -d ../libs/go-error \
  --parseInternal
```

This produces `app/docs/docs.go`, `app/docs/swagger.json`, `app/docs/swagger.yaml`.

**External consumers** (after publish) generate their own docs and pick up library
annotations from the module cache:

```bash
swag init -g main.go --parseDependency --parseInternal
```

**Makefile target** (repo root):

```make
swagger:
	cd app && swag init -g main.go -o ./docs -d ./ \
	  -d ../libs/go-auth -d ../libs/go-crud -d ../libs/go-file -d ../libs/go-error \
	  --parseInternal
```

And a CI check that the committed docs are current:

```make
swagger-check: swagger
	@git diff --exit-code -- app/docs || (echo "swagger docs are stale — run 'make swagger'"; exit 1)
```

---

## 8. Testing & verification

1. `make check` stays green (libraries add no deps; only the demo app changes).
2. New unit test(s) in the demo app assert:
   - `GET /swagger/doc.json` returns 200 and a parseable OpenAPI JSON containing
     `paths["/auth/login"].post` and `paths["/posts"].get`.
   - `GET /swagger/index.html` returns the Swagger UI shell.
3. Manual: `make db-up && make swagger && cd app && go run .`, open
   `http://localhost:3000/swagger/index.html`, authorize with the seeded admin
   login, and exercise login → create post → upload flow.

---

## 9. Milestones

| # | Work | Depends on | Exit criteria |
|---|---|---|---|
| 0 | Add swag tool + demo app deps (`gin-swagger`, `files`, `swag`) | — | `go mod tidy` clean; `swag` on PATH |
| 1 | go-auth: lift closures → named handlers + annotate | 0 | `make check` green; `swag init` emits all auth paths |
| 2 | go-file: lift closures → named handlers + annotate | 0 | file paths emitted |
| 3 | go-crud: optional named handlers + doc template in demo app | 0 | CRUD paths emitted for `Post` |
| 4 | Global info + security scheme + `/swagger/*any` serving | 1–3 | `/swagger/doc.json` 200 |
| 5 | Makefile `swagger`/`swagger-check` + CI | 4 | stale-doc check fails on drift |
| 6 | Demo app tests + docs (`docs/requirements/*`, `MIGRATION-GUIDE.md`, `README.md`) | 4 | tests green; guides updated |

---

## 10. Risks & open questions

1. **swag + generics** — swag has historically been spotty around generic
   functions. We sidestep this for go-crud by keeping annotations consumer-side
   (non-generic). The go-crud library itself gains no swag comments, so this is
   low-risk. *Mitigation:* if swag chokes on `-d ../libs/go-crud` even without
   annotations, drop that `-d` from the generation command.

2. **Unexported handler methods and `--parseDependency`** — swag scans source, not
   exported symbols, so unexported methods are annotated fine when using `-d` over
   the monorepo. External `--parseDependency` behavior should be smoke-tested
   post-publish. *Mitigation:* document both invocation styles; if needed, make
   handler methods exported.

3. **Response envelope** — `go-crud`/`go-file` wrap responses as
   `{ message, data, meta, status }`, but handlers return the raw DTO/entity.
   swag `@Success {object}` should reference the **data** type (e.g. `model.Post`),
   not the envelope, to keep docs useful; note the envelope in `@Description`.

4. **Go version** — swag requires the toolchain to parse the source; go.work already
   pins 1.25, which is compatible with current swag releases.

5. **Docs drift** — committed `app/docs` can go stale; mitigated by `swagger-check`
   in CI.

---

## 11. Acceptance criteria

- `make swagger` regenerates `app/docs` deterministically.
- `make check` (fmt/vet/test/build) passes across all five modules.
- `GET /swagger/doc.json` returns a valid OpenAPI 2.0 document whose `paths` cover
  all go-auth, go-file, and demo-app CRUD (`/posts`) endpoints.
- `/swagger/index.html` renders the Swagger UI with the Bearer security scheme.
- No new runtime dependencies are added to `go-error`, `go-auth`, `go-crud`, or
  `go-file`.
