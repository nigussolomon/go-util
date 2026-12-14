# Migration guide: nest-util → go-util

`go-util` is the Go/Gin/GORM port of [`nest-util`](https://github.com/nigussolomon/nest-util)
(NestJS). The feature surface and configuration philosophy are preserved; the
expression is idiomatic Go.

## Package map

| nest-util | go-util module | Notes |
|---|---|---|
| `@nest-util/nest-error` | `github.com/nigussolomon/go-util/libs/go-error` | `ErrorKey`, `AppError`, `LocalizedErrorHandler`, `I18n` |
| `@nest-util/nest-auth` | `github.com/nigussolomon/go-util/libs/go-auth` | `Service`, `RegisterRoutes`, JWT/RBAC/OTP/reset/onboarding/api-keys |
| `@nest-util/nest-crud` | `github.com/nigussolomon/go-util/libs/go-crud` | `New[E,C,U]`, `RegisterRoutes`, ownership, status/approval, audit, cursor |
| `@nest-util/nest-file` | `github.com/nigussolomon/go-util/libs/go-file` | `Service`, `S3Service`, `RegisterRoutes` |
| `@nest-util/nest-notify` | `github.com/nigussolomon/go-util/libs/go-notify` | `Service`, `RegisterRoutes`, FCM/SMTP, history, WebSocket |
| `@nest-util/nest-payment` | — | **Out of scope** for first release |

## Mental model differences

- **Dependency injection → explicit wiring.** Nest modules are auto-wired; in Go you
  construct each `*Service` and pass it to `RegisterRoutes`. `go-auth`'s `Service`
  satisfies the `Authorizer` interface used by `go-crud` and `go-file`, so RBAC
  falls out naturally.
- **Decorators → options structs.** `@Crud()` decorators become `gocrud.Options[E]`;
  `@AuthUser()` becomes a value read from `gin.Context` under `"goauth.user"` (by
  reflection — `go-crud`/`go-file` never import `go-auth`).
- **Entities → generics.** `gocrud.New[Post, CreatePostDTO, UpdatePostDTO]` replaces
  the generic CRUD service. The consumer `User` struct must include sensitive columns
  with `json:"-"` (password/refresh/OTP/reset/verification) to avoid leaks — the
  Go equivalent of `select:false`.
- **Async hooks → hook functions.** `BeforeCreate`/`AfterCreate` become
  `Hooks.BeforeCreate`/`AfterCreate` with a `*HookContext` and an optional `tx`
  for transactional hooks.
- **Validation → `go-playground/validator/v10`.** DTO `validate` tags work unchanged.
- **Localized errors → `go-error`.** Every library returns `goerror.Keyed(...)`
  errors; a single `LocalizedErrorHandler` middleware renders consistent bodies and
  honors `Accept-Language` (with `x-lang` override).

## Swagger / OpenAPI

`nest-util` gets interactive docs from `@nestjs/swagger` (runtime reflection over
decorators). The Go analogue is [`swaggo/swag`](https://github.com/swaggo/swag),
which parses source comments at build time. Differences from the NestJS flow:

- **`@ApiProperty` → struct `json`/`validate` tags.** swag reflects them automatically.
- **`@ApiTags` / `@ApiOperation` → `@Tags` / `@Summary` comments** on a named handler.
- **`@ApiBearerAuth()` → `@Security Bearer`** plus a global
  `@securityDefinitions.apikey Bearer` (header `Authorization`).
- **Generic controllers → consumer-side annotations.** `go-crud` is generic, so its
  Swagger annotations can't live in the library. Instead, wire its standalone
  `HandleXxx` methods through a small, annotated controller (copy
  `app/internal/api/post_controller.go`). `go-auth`/`go-file` already ship their
  annotations in-library.
- **Serving.** `ginSwagger.WrapHandler(swaggerFiles.Handler)` at `/swagger/*any`;
  run `make swagger` to regenerate `app/docs`.

## Minimal port

```go
r := gin.New()
r.Use(goerror.LocalizedErrorHandler(goerror.Options{DefaultLang: "en"}))

auth := goauth.New(goauth.Options{ /* … */ })
goauth.RegisterRoutes(r.Group("/auth"), auth)

posts := gocrud.New[Post, CreatePostDTO, UpdatePostDTO](db, gocrud.Options[Post]{
    UserOwnershipField: "authorId", EnforceOwnership: true,
})
gocrud.RegisterRoutes(r, posts, gocrud.RouteOptions{
    Path: "posts", Middleware: []gin.HandlerFunc{auth.JWTMiddleware()},
    EnableFindMine: true, Authorizer: auth,
    Permissions: gocrud.Permissions{ /* … */ },
})
```

See [`app/`](../app) for a complete, runnable port wiring all four libraries.
