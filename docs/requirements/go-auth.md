# go-auth — Requirements

## Purpose

A Gin authentication package that, when installed and configured with a single
`Options` struct, provides: registration, login, JWT + refresh-token rotation,
logout, current-user, password change, **OTP login**, **password reset**, account
**verification**, assisted **onboarding**, **RBAC** (roles/permissions), **user
management**, and **API keys** — plus rate limiting and per-account lockout.

Direct port of `@nest-util/nest-auth`.

## Dependencies

- `github.com/gin-gonic/gin`
- `gorm.io/gorm`
- `github.com/golang-jwt/jwt/v5`
- `golang.org/x/crypto/bcrypt`
- `github.com/go-playground/validator/v10` (DTO validation)
- `github.com/nigussolomon/go-util/libs/go-error` (**required**)
- rate limiter: `github.com/ulule/limiter/v3` (or an internal sliding window)

## Configuration surface

Top-level `Options` (mirrors `AuthModuleOptions`):

| Option | Type | Default | Required | Description |
|---|---|---|---|---|
| `DB` | `*gorm.DB` | — | Yes | GORM handle |
| `UserEntity` | `any` (a GORM struct, e.g. `User{}`) | — | Yes | Consumer user model |
| `IdentifierField` | `string` | `"email"` | Yes* | Login identifier column |
| `IdentifierFields` | `[]string` | `nil` | No | Multi-identifier login (e.g. `email`, `phone`); takes precedence |
| `PasskeyField` | `string` | `"password"` | Yes* | Password column |
| `JWTSecret` | `string` | — | Yes | Access-token signing secret |
| `ExpiresIn` | `time.Duration` | `1h` | No | Access token TTL |
| `RefreshTokenSecret` | `string` | `= JWTSecret` | No | Refresh-token secret |
| `RefreshTokenExpiresIn` | `time.Duration` | `7d` | No | Refresh token TTL |
| `RefreshTokenField` | `string` | `"refresh_token"` | No | Column for hashed refresh nonce |
| `AccessTokenField` | `string` | `"access_token"` | No | Column for hashed access nonce |
| `RefreshTokenHeaderName` | `string` | `"x-refresh-token"` | No | Header for refresh token |
| `DisabledRoutes` | `[]string` | `nil` | No | Route keys to disable (`register`, `otp/request`, …) |
| `LoginDTO` / `RegisterDTO` / `RefreshDTO` | `any` (structs) | built-ins | No | Custom DTO structs (validator tags) |
| `MeFields` | `[]string` | `nil` | No | Extra safe fields returned by `GET /me` |
| `Relations` | `[]string` | `nil` | No | GORM `Preload` relations during JWT validation |
| `RBAC` | `RBACOptions` | `nil` | No | Role/permission resolution config |
| `PermissionRegistry` | `PermissionRegistry` | `nil` | No | Declared permission catalog |
| `OTP` | `OTPOptions` | `nil` | No | OTP login |
| `PasswordReset` | `PasswordResetOptions` | `nil` | No | Token-based password reset |
| `RateLimit` | `RateLimitOptions` | `nil` | No | IP rate limits |
| `LoginAttempts` | `LoginAttemptOptions` | `nil` | No | Per-account lockout |
| `APIKey` | `APIKeyOptions` | `nil` | No | API-key auth + admin endpoints |
| `UserManagement` | `UserManagementOptions` | `nil` | No | Admin user CRUD |
| `Session` | `SessionOptions` | `nil` | No | Multi-session policy (default single-session) |
| `Verification` | `VerificationOptions` | `nil` | No | Post-register account verification |
| `Onboarding` | `OnboardingOptions` | `nil` | No | Agent-assisted onboarding |
| `RegisterHooks` | `RegisterHooks` | `nil` | No | Before/after register hooks |

### `OTPOptions`

| Option | Type | Default | Description |
|---|---|---|---|
| `Enabled` | `bool` | `false` | Enable OTP login |
| `CodeLength` | `int` | `6` | Code length (4–10) |
| `TTLSeconds` | `int` | `300` | Code validity |
| `CooldownSeconds` | `int` | `60` | Min time between requests |
| `MaxAttempts` | `int` | `5` | Failed attempts before lockout |
| `LockSeconds` | `int` | `300` | Lockout duration |
| `Channel` | `string` | `"email"` | Delivery channel |
| `CodeField` | `string` | `"otp_code_hash"` | Hashed-code column |
| `ExpiresAtField` | `string` | `"otp_code_expires_at"` | Expiry column |
| `AttemptsField` | `string` | `"otp_request_attempts"` | Attempt counter column |
| `LastSentAtField` | `string` | `"otp_last_sent_at"` | Cooldown column |
| `LockUntilField` | `string` | `"otp_locked_until"` | Lockout column |
| `InputCodeField` | `string` | `"otp_code"` | Request-body field for the code |
| `BuildDeliveryContext` | `func(DeliveryCtx) map[string]any` | `nil` | Extra context for delivery |
| `DeliverCode` | `func(OTPDelivery)` | — | **Required when enabled** — send the code |

### `PasswordResetOptions`

| Option | Type | Default | Description |
|---|---|---|---|
| `Enabled` | `bool` | `false` | Enable password reset |
| `TokenLength` | `int` | `64` | Reset token length |
| `TokenTTLSeconds` | `int` | `3600` | Token validity |
| `TokenField` | `string` | `"password_reset_token_hash"` | Hashed-token column |
| `ExpiresAtField` | `string` | `"password_reset_token_expires_at"` | Expiry column |
| `CooldownSeconds` | `int` | `60` | Min time between requests |
| `MaxAttempts` | `int` | `5` | Failed attempts before lockout |
| `LockSeconds` | `int` | `300` | Lockout duration |
| `AttemptsField` | `string` | `"password_reset_attempts"` | Attempt counter column |
| `LockUntilField` | `string` | `"password_reset_locked_until"` | Lockout column |
| `LastRequestAtField` | `string` | `"password_reset_last_requested_at"` | Last request column |
| `BuildResetContext` | `func(DeliveryCtx) map[string]any` | `nil` | Extra context |
| `DeliverToken` | `func(TokenDelivery)` | — | **Required when enabled** — send the token |

### `RateLimitOptions` (IP rate limiting)

| Option | Type | Default |
|---|---|---|
| `Enabled` | `bool` | `true` |
| `Global` | `{TTLSeconds, Limit}` | `{60, 30}` |
| `Login` | `{TTLSeconds, Limit}` | `{60, 10}` |
| `Register` | `{TTLSeconds, Limit}` | `{3600, 5}` |
| `OTPRequest` | `{TTLSeconds, Limit}` | `{60, 3}` |
| `OTPLogin` | `{TTLSeconds, Limit}` | `{60, 5}` |
| `PasswordResetRequest` | `{TTLSeconds, Limit}` | `{60, 3}` |
| `PasswordResetReset` | `{TTLSeconds, Limit}` | `{3600, 10}` |
| `KeyGenerator` | `func(*gin.Context) string` | client IP |
| `Store` | `RateLimitStore` | `nil` (bounded in-memory per process) |
| `OnStoreError` | `StoreErrorPolicy` | `StoreErrorOpen` |
| `Observer` | `RateLimitObserver` | `nil` |
| `PrincipalLimits` | `map[string]RateLimit` | `nil` |

When a limit is exceeded, the route returns the **same generic 401** as failed
login (anti-enumeration). The default store is bounded and per process, so
multi-replica deployments should assign a shared store. `GORMRateLimitStore`
uses the application database and requires `MigrateRateLimit`; keys are hashed
before storage and logs. `CleanupExpiredRateLimits` reclaims expired counters
in bounded batches. `OnStoreError: StoreErrorClosed` denies with the generic
401 instead of failing open when a configured store is unavailable. Per-principal
limits are configured via `RateLimitOptions.PrincipalLimits`.

### `LoginAttemptOptions` (per-account lockout)

| Option | Type | Default | Description |
|---|---|---|---|
| `Enabled` | `bool` | `true` when present | DB-backed lockout |
| `MaxAttempts` | `int` | `5` | Failures before lock |
| `LockSeconds` | `int` | `300` | Lock duration |
| `AttemptsField` | `string` | `"login_attempts"` | Attempt counter column |
| `LockUntilField` | `string` | `"login_locked_until"` | Lockout column |

### `APIKeyOptions`

| Option | Type | Default | Description |
|---|---|---|---|
| `Enabled` | `bool` | `false` | Enable API keys |
| `HeaderName` | `string` | `"x-api-key"` | Key header |
| `KeyPrefix` | `string` | `"nuk_live_"` | Raw-key prefix |

> API keys are high-entropy: the raw key is SHA-256 hashed and stored under the
> uniquely-indexed `key_hash` column, so authentication is an O(1) lookup. bcrypt is
> reserved for low-entropy secrets (passwords, OTP, reset tokens).

### `UserManagementOptions`

| Option | Type | Default | Description |
|---|---|---|---|
| `Enabled` | `bool` | `true` when present | Admin user CRUD |
| `Permission` | `string` | `"admin.access"` | Guard for all routes |
| `ActiveField` | `string` | `"is_active"` | Active/inactive column |
| `ListFields` | `[]string` | `nil` | Columns returned in list/get |
| `CreateFields` | `[]string` | `nil` | Keys allowed on create |
| `UpdateFields` | `[]string` | `nil` | Keys allowed on update |
| `ProfilePermission` | `string` | `"profile.edit"` | Guard for `PATCH /auth/me` |
| `ProfileFields` | `[]string` | `nil` | Keys editable on `PATCH /auth/me` |
| `Relations` | `[]string` | `nil` | Preload relations |
| `AllowPassword` | `bool` | `true` | Accept password on create |
| `MaxLimit` | `int` | `100` | Max page size |

### `VerificationOptions`

| Option | Type | Default | Description |
|---|---|---|---|
| `Enabled` | `bool` | `false` | Enable post-register verification |
| `CodeLength` | `int` | `6` | Code length |
| `TTLSeconds` | `int` | `600` | Code validity |
| `CooldownSeconds` | `int` | `60` | Resend cooldown |
| `MaxAttempts` | `int` | `5` | Failures before user deletion |
| `LockSeconds` | `int` | `600` | Lockout duration |
| `Channel` | `string` | `"email"` | Delivery channel |
| `VerifiedField` | `string` | `"is_verified"` | Boolean column |
| `VerifiedAtField` | `string` | `"verified_at"` | Timestamp column |
| `CodeHashField` | `string` | `"verification_code_hash"` | Hashed-code column |
| `ExpiresAtField` | `string` | `"verification_code_expires_at"` | Expiry column |
| `AttemptsField` | `string` | `"verification_attempts"` | Attempt counter column |
| `LastSentAtField` | `string` | `"verification_last_sent_at"` | Cooldown column |
| `LockUntilField` | `string` | `"verification_locked_until"` | Lockout column |
| `InputCodeField` | `string` | `"code"` | Body field for the code |
| `IdentifierField` | `string` | first identifier | Which identifier to deliver to |
| `DeliverCode` | `func(OTPDelivery)` | — | **Required when enabled** |

### `OnboardingOptions`

| Option | Type | Default | Description |
|---|---|---|---|
| `Enabled` | `bool` | `false` | Enable assisted onboarding |
| `CodeLength` | `int` | `6` | OTP code length |
| `TTLSeconds` | `int` | `300` | Code validity |
| `CooldownSeconds` | `int` | `60` | Min time between starts |
| `MaxAttempts` | `int` | `5` | Failed completes before lock |
| `LockSeconds` | `int` | `300` | Lockout duration |
| `Channel` | `string` | `"email"` | Delivery channel |
| `OnboardingTokenSecret` | `string` | `= JWTSecret` | Signing secret for onboarding JWT |
| `OnboardingTokenExpiresIn` | `time.Duration` | `15m` | Onboarding JWT TTL |
| `BuildDeliveryContext` | `func(DeliveryCtx) map[string]any` | `nil` | Extra context |
| `DeliverCode` | `func(OTPDelivery)` | — | **Required when enabled** |

### `RBACOptions`

| Option | Type | Default | Description |
|---|---|---|---|
| `DirectPermissionsKey` | `string` | `"permissions"` | Key holding direct permissions on the user |
| `RolesKey` | `string` | `"roles"` | Key holding roles/user-role rows |
| `UserRolesRelation` | `string` | `"UserRoles"` | GORM relation to preload |
| `NestedRoleKey` | `string` | `"role"` | Key on a user-role row holding the role |
| `RequireAllPermissions` | `*bool` | `true` | `false` = any match suffices; `nil` defaults to `true` |
| `PermissionEvaluator` | `func(EvalContext) (bool, error)` | `nil` | Custom permission logic |
| `SuperAdminPermission` | `string` | `""` | Bypasses all permission checks |

> The library `Role` has a fixed `Permissions []string` field, so `RolePermissionsKey`
> was removed: a role's permissions are always read from that field.

### `PermissionRegistry`

```go
type PermissionRegistry struct {
    Resources []PermissionResource // { Resource string; Permissions []string }
}
```

`BuildCRUDPermissions(reg, resource string, endpointActions map[string]string)`
generates `posts.read`, `posts.create`, … and (optionally, strict) panics on
missing permissions.

### `RegisterHooks`

```go
type RegisterHooks struct {
    BeforeRegister func(ctx *RegisterHookContext) error // mutate payload
    AfterRegister  func(ctx *RegisterHookContext) error // after user saved (tx)
}
type RegisterHookContext struct {
    Payload    map[string]any          // mutable
    Entity     any                     // AfterRegister only
    UserID     any                     // AfterRegister only
    DB         *gorm.DB                // transaction-scoped
    AssignRole func(roleIDOrName string) error // AfterRegister only
}
```

---

## Public API

```go
package goauth

type Service struct { /* ... */ }
func New(opts Options) (*Service, error)   // validates secrets & required callbacks

// Core methods (each takes (c *gin.Context, ...) or (ctx, ...) and returns data, error):
func (s *Service) Register(c *gin.Context)          // POST /auth/register
func (s *Service) Login(c *gin.Context)             // POST /auth/login
func (s *Service) Refresh(c *gin.Context)           // POST /auth/refresh
func (s *Service) Logout(c *gin.Context)            // POST /auth/logout
func (s *Service) Me(c *gin.Context)                // GET  /auth/me
func (s *Service) MePermissions(c *gin.Context)     // GET  /auth/me/permissions
func (s *Service) ChangePassword(c *gin.Context)    // POST /auth/update-password
func (s *Service) RequestOTP(c *gin.Context)        // POST /auth/otp/request
func (s *Service) LoginWithOTP(c *gin.Context)      // POST /auth/otp/login
func (s *Service) RequestPasswordReset(c *gin.Context) // POST /auth/password-reset/request
func (s *Service) ResetPassword(c *gin.Context)     // POST /auth/password-reset/reset
func (s *Service) VerifyAccount(c *gin.Context)     // POST /auth/verify
func (s *Service) ResendVerification(c *gin.Context)// POST /auth/verify/resend
func (s *Service) StartOnboarding(c *gin.Context)   // POST /auth/onboarding/start
func (s *Service) CompleteOnboarding(c *gin.Context)// POST /auth/onboarding/complete
func (s *Service) CreateUserFromOnboarding(c *gin.Context) // POST /auth/onboarding/user
// Roles / user-roles / permissions / api-keys / user management (admin):
func (s *Service) CreateRole(c *gin.Context)
func (s *Service) GetAllRoles(c *gin.Context)
func (s *Service) AssignRoleToUser(c *gin.Context)
func (s *Service) RemoveRoleFromUser(c *gin.Context)
func (s *Service) GetUserRoles(c *gin.Context)
func (s *Service) AssignPermissionsToRole(c *gin.Context)
func (s *Service) RemovePermissionsFromRole(c *gin.Context)
func (s *Service) ListUsers(c *gin.Context)        // GET /auth/users?page=&limit=&q=&active=
func (s *Service) GetUser(c *gin.Context)          // GET /auth/users/:id
func (s *Service) CreateUser(c *gin.Context)       // POST /auth/users
func (s *Service) UpdateUser(c *gin.Context)       // PATCH /auth/users/:id
func (s *Service) ActivateUser(c *gin.Context)     // POST /auth/users/:id/activate
func (s *Service) DeactivateUser(c *gin.Context)   // POST /auth/users/:id/deactivate
func (s *Service) DeleteUser(c *gin.Context)       // DELETE /auth/users/:id
func (s *Service) UpdateMe(c *gin.Context)         // PATCH /auth/me
func (s *Service) CreateAPIKey(c *gin.Context)
func (s *Service) ListAPIKeys(c *gin.Context)
func (s *Service) RevokeAPIKey(c *gin.Context)
func (s *Service) AssignRoleToAPIKey(c *gin.Context)
func (s *Service) RemoveRoleFromAPIKey(c *gin.Context)

// RegisterRoutes wires every enabled endpoint onto a gin.RouterGroup (default "/auth").
func RegisterRoutes(rg *gin.RouterGroup, s *Service)

// Middleware & context helpers:
func (s *Service) JWTMiddleware() gin.HandlerFunc            // validates JWT/API key
func (s *Service) PermissionsMiddleware(perms ...string) gin.HandlerFunc
func (s *Service) APIMiddleware() gin.HandlerFunc            // API-key only, passes through if absent
func (s *Service) OnboardingJWTMiddleware() gin.HandlerFunc  // single-purpose onboarding JWT
func Require(perm string, h gin.HandlerFunc) gin.HandlerFunc // sugar: permissions + handler
func CurrentUser(c *gin.Context) *AuthUser                   // read from context
func SetCurrentUser(c *gin.Context, u *AuthUser)             // write to context

// Resolved permissions helper:
func (s *Service) ResolvePermissions(user *AuthUser) []string
```

> **Performance note:** `ResolvePermissions` reads the user→role links once per
> call. For high-volume services, cache the resolved slice per request (e.g. on
> `AuthUser.Permissions`) rather than calling it in a hot loop — `validateAPIKey`
> and the middleware already do this. A process-wide cache is deliberately avoided
> so permission changes apply on the next request with no stale window.

## Endpoints

All under `/auth` (configurable group path):

| Method | Path | Auth | Notes |
|---|---|---|---|
| POST | `/register` | none | Unverified if `Verification.Enabled` |
| POST | `/login` | none | Lockout + rate-limited |
| POST | `/refresh` | none (body or `x-refresh-token`) | Rotates tokens |
| POST | `/logout` | JWT | Invalidates the current session |
| POST | `/logout-all` | JWT | Invalidates all of the user's sessions |
| GET | `/me` | JWT | Sanitized `AuthUser` |
| GET | `/me/permissions` | JWT | Resolved permissions |
| POST | `/update-password` | JWT | `{currentPassword, newPassword}` |
| POST | `/password-reset/request` | none | Anti-enumeration |
| POST | `/password-reset/reset` | none | `{token, newPassword}`; invalidates sessions |
| POST | `/otp/request` | none | Rate-limited |
| POST | `/otp/login` | none | Returns tokens |
| POST | `/verify` | none | Marks verified + issues tokens |
| POST | `/verify/resend` | none | Cooldown enforced |
| POST | `/onboarding/start` | JWT + `onboarding.start` | Sends OTP to invitee |
| POST | `/onboarding/complete` | JWT + `onboarding.complete` | Returns single-use onboarding token |
| POST | `/onboarding/user` | onboarding JWT only | Creates user, consumes attempt |
| GET | `/permissions` | JWT + `admin.access` | Permission catalog |
| POST | `/roles` | JWT + `admin.access` | Create role |
| GET | `/roles` | JWT + `admin.access` | List roles |
| POST | `/roles/:roleId/permissions` | admin | Add permissions |
| DELETE | `/roles/:roleId/permissions` | admin | Remove permissions |
| POST | `/users/:userId/roles/:roleId` | admin | Assign role |
| DELETE | `/users/:userId/roles/:roleId` | admin | Remove role |
| GET | `/users/:userId/roles` | admin | Get roles |
| GET | `/users/:userId/sessions` | admin | List session metadata (no hashes) |
| DELETE | `/users/:userId/sessions/:sessionId` | admin | Revoke one session (404 if unknown) |
| GET | `/users` | admin | Paginated list |
| GET | `/users/:id` | admin | Fetch one |
| POST | `/users` | admin | Create (bcrypt password) |
| PATCH | `/users/:id` | admin | Update whitelisted fields |
| POST | `/users/:id/activate` | admin | Set active true |
| POST | `/users/:id/deactivate` | admin | Set active false |
| DELETE | `/users/:id` | admin | Delete |
| PATCH | `/me` | JWT + `profile.edit` | Self-service profile |
| POST | `/api-keys` | admin | Create key (raw returned once) |
| GET | `/api-keys` | admin | List keys |
| DELETE | `/api-keys/:id` | admin | Revoke key |
| POST | `/api-keys/:id/roles/:roleId` | admin | Assign role |
| DELETE | `/api-keys/:id/roles/:roleId` | admin | Remove role |

## Behavior & semantics

- **Tokens:** JWT access + refresh. Refresh tokens rotate on every use. The raw
  refresh token is only in the body/header and returned once.
- **Sessions (single, default):** access and refresh nonces are bcrypt-hashed and
  stored on the user row (`AccessTokenField` / `RefreshTokenField`). Each login,
  refresh, or token issue overwrites them, so the previous session is invalidated
  (single-session enforcement). Logout clears both nonces.
- **Sessions (multi):** set `Session = &SessionOptions{Multi: true}` to allow
  multiple concurrent sessions. Each token issue creates a row in the
  library-owned `sessions` table (bcrypt-hashed access + refresh nonces) and the
  tokens carry a `sid` binding them to that row. Logout revokes only the caller's
  session; `logout-all`, password change, and password reset revoke **all** sessions.
  `SessionOptions.MaxSessions` (0 = unlimited) caps concurrent sessions, revoking
  the oldest when exceeded. See `SessionOptions` in `options.go`.
- **Session safety:** refresh rotation is a compare-and-swap on the stored nonce
  hash (in both modes), so two concurrent refreshes of the same token cannot both
  succeed, and a replayed token is rejected. Admins can list a user's sessions
  (`GET /users/:userId/sessions`) and revoke one (`DELETE .../sessions/:sessionId`);
  responses expose only `SessionView` metadata, never nonce hashes. Expired and
  long-revoked sessions are pruned opportunistically on login; `Service.PruneSessions()`
  is available for scheduled cleanup.
- **Sensitive fields:** the raw `User` row is never serialized. Responses use a
  sanitized `AuthUser` (id, identifier, roles/permissions, and consumer-listed
  `UserManagement.ListFields`). Password/token/OTP/verification columns are
  excluded by construction (`json:"-"` enforced in the demo app).
- **Login:** resolves identifier (single or multi), checks lockout (returns the
  generic 401 while locked), verifies bcrypt password, resets counters on success,
  issues tokens. Unknown identifiers are covered by IP rate limiting (anti-enumeration).
- **OTP:** `request` generates/hashes a code and calls `DeliverCode`; `login`
  validates code against cooldown/lockout, issues tokens, clears the code.
- **Password reset:** `request` always returns success (anti-enumeration);
  `reset` validates the token, updates password, and invalidates all sessions.
  Abuse prevention via cooldown + per-account lockout.
- **Verification:** registration creates `is_verified=false`, sends a code;
  login/refresh/JWT reject unverified users with 401. On exceeding max attempts or
  code expiry, the user is **deleted** (must register again). `resend` returns
  success whether or not the account exists.
- **Onboarding:** attempt state lives on `onboarding_attempts` (not the user row).
  `complete` returns a single-purpose onboarding JWT usable only on
  `/onboarding/user`. Created users have no password and log in via OTP.
  A partial unique index on `(identifier, identifier_field)` where `consumed_at IS
  NULL` prevents duplicate pending attempts. If the user already exists, `409`.
- **RBAC:** `ResolvePermissions` merges direct permissions + role permissions.
  `PermissionsMiddleware` honors `RequireAllPermissions`, `PermissionEvaluator`,
  and `SuperAdminPermission` (checked first — super admin passes everything).
- **API keys:** `JWTMiddleware` auto-detects `x-api-key` and delegates to the API
  key path (no separate guard needed). Keys are bcrypt-hashed; the raw key is
  returned once at creation. Revoked/expired keys → 401.
- **Startup validation:** `New` returns an error if a `DeliverCode`/`DeliverToken`
  callback is missing for an enabled feature (mirrors nest-util's startup throw).
- **Disabled routes:** `DisabledRoutes` skips registration of the named route keys.

## Data model

### Consumer-owned `users` columns (add as features are enabled)

| Feature | Columns (default names, all optional except id/password/identifier) |
|---|---|
| Core | `id`, `email` (identifier), `password`, `refresh_token`, `access_token` |
| OTP | `otp_code_hash`, `otp_code_expires_at`, `otp_request_attempts`, `otp_last_sent_at`, `otp_locked_until` |
| Password reset | `password_reset_token_hash`, `password_reset_token_expires_at`, `password_reset_attempts`, `password_reset_locked_until`, `password_reset_last_requested_at` |
| Login lockout | `login_attempts`, `login_locked_until` |
| Verification | `is_verified`, `verified_at`, `verification_code_hash`, `verification_code_expires_at`, `verification_attempts`, `verification_last_sent_at`, `verification_locked_until` |
| RBAC | relation `UserRoles []UserRole` |

### Library-owned tables (versioned migrations)

- `roles` — `id`, `name` (unique), `permissions` (JSON/text array).
- `user_roles` — `id`, `user_id`, `role_id` (unique pair).
- `api_keys` — `id`, `user_id`, `name`, `key_hash`, `prefix`, `expires_at`, `revoked_at`, `created_at`.
- `api_key_roles` — `id`, `api_key_id`, `role_id` (unique pair).
- `onboarding_attempts` — `id`, `identifier_field`, `identifier`, `code_hash`, `expires_at`, `attempts`, `locked_until`, `consumed_at`, `metadata`, timestamps + partial unique index.
- `sessions` — one row per concurrent refresh/session nonce in multi-session mode.
- `oauth_accounts` — provider + provider-user identity linked to a consumer user.
- `telegram_accounts` — Telegram bot ID + numeric Telegram user ID linked to a consumer user.
- `schema_migrations` — shared namespaced migration tracking, checksums, and applied times.

Development may use GORM `AutoMigrate`; production calls `MigrateContext` with
versioned baselines. New columns are introduced by versioned steps, not by
implicit struct edits.

## Error keys

`AUTH_INVALID_CREDENTIALS` (401), `AUTH_UNAUTHORIZED` (401), `AUTH_PERMISSION_DENIED`
(403), `AUTH_USER_NOT_FOUND` (404), `AUTH_PASSWORD_WEAK` (400), `AUTH_ROLE_ALREADY_EXISTS`
(409), `AUTH_ROLE_NOT_FOUND` (404), `AUTH_OTP_INVALID` (400), `AUTH_OTP_EXPIRED` (400),
`AUTH_OTP_LOCKED` (429/400), `AUTH_RESET_INVALID` (400), `AUTH_RESET_EXPIRED` (400),
`AUTH_ACCOUNT_LOCKED` (401), `AUTH_UNVERIFIED` (401), `AUTH_API_KEY_INVALID` (401),
`DB_DUPLICATE_ENTRY` (422), plus `go-error` defaults.

## Testing

- Unit tests per method (register, login incl. lockout, refresh rotation, OTP
  request/login incl. cooldown/lockout, password reset incl. anti-enumeration,
  verification incl. deletion-on-max-attempts, onboarding lifecycle, roles,
  user management whitelists, API keys).
- Middleware tests: JWT valid/invalid, permissions (all/any/super-admin/evaluator),
  API-key pass-through.
- Shipped helpers: fake `DeliverCode`/`DeliverToken` captures, a test `User`
  fixture with all columns, and a `goutil`-style test DB (SQLite in-memory).

## Acceptance criteria

- Installing `go-auth` + one `Options` struct + `RegisterRoutes` yields the full
  `/auth` surface above.
- No password/token/OTP/verification value ever appears in a response or log.
- Anti-enumeration holds for login, OTP request, password-reset request, and
  verification resend.
- Token rotation prevents replay; logout invalidates the session.

## Social and Telegram identities

- Google OAuth is supported as an opt-in identity provider. It requires verified
  email plus complete provider credentials and exposes a public OAuth config flag.
- Telegram Mini App authentication is opt-in and belongs to the authentication
  composition seam: `go-auth` owns Telegram account links and session issuance,
  while `go-bot` owns the bot registry, encrypted bot tokens, and verification.
- Telegram Mini App login requires signed Telegram `initData`, freshness checks,
  and an explicit bot ID when multiple enabled bots exist.
- Raw `initData` and bot tokens are never persisted or returned.

## Out of scope

- GitHub and other social providers until they are implemented explicitly.
- Multi-factor (TOTP) — OTP login is single-channel email/SMS.
- Multi-tenancy-specific scoping (tenant columns are optional `AuditLog`-style
  metadata only).
