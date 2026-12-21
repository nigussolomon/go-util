package goauth

import (
	"log/slog"
	"time"

	"github.com/gin-gonic/gin"
	goaudit "github.com/nigussolomon/go-util/libs/go-audit"
	"gorm.io/gorm"
)

// Options configures the auth service. The consumer's UserEntity is a GORM
// struct value (e.g. User{}); column names are configurable strings resolved
// against GORM's schema, matching nest-util's config philosophy.
type Options struct {
	DB               *gorm.DB // required: GORM handle
	UserEntity       any      // required: consumer user struct
	IdentifierField  string   // default "email"
	IdentifierFields []string // optional multi-identifier login
	PasskeyField     string   // default "password"

	JWTSecret              string        // required (>= 32 bytes)
	ExpiresIn              time.Duration // default 1h
	RefreshTokenSecret     string        // default JWTSecret (>= 32 bytes when set)
	RefreshTokenExpiresIn  time.Duration // default 7d
	APIKeyHMACSecret       string        // optional dedicated HMAC key for API keys (defaults to domain-separated derivation from JWTSecret)
	ResetTokenSecret       string        // optional dedicated HMAC key for password reset tokens
	MaxBodyBytes           int64         // optional max HTTP request body bytes (default 64 KiB)
	Logger                 *slog.Logger  // optional structured logger (defaults to slog.Default())
	RefreshTokenField      string        // default "refresh_token"
	AccessTokenField       string        // default "access_token"
	RefreshTokenHeaderName string        // default "x-refresh-token"
	// TrustedClientIPHeader names a header injected by a trusted reverse proxy
	// that carries the original client IP (for example "X-Forwarded-For"). Only
	// set it when the service accepts traffic solely through that proxy; an
	// arbitrary client-supplied value would otherwise control per-client limits.
	// For comma-separated values (X-Forwarded-For), the rightmost IP is used
	// by default; it is the address the trusted proxy observed, while leftmost
	// entries can be supplied by the client. TrustedClientIPHops selects that
	// many entries further left for chained proxies that each append. The
	// selected value must parse as an IP; invalid, out-of-range, or missing
	// values fall back to the connection peer (Request.RemoteAddr).
	// An empty header (default) always uses the connection peer.
	TrustedClientIPHeader string
	// TrustedClientIPHops is the number of additional trusted proxies that
	// append to TrustedClientIPHeader before the client address. 0 (default)
	// uses the rightmost entry; 1 uses the second-from-right, and so on.
	// Negative values are rejected by New.
	TrustedClientIPHops int
	// Cookies enables httpOnly access/refresh cookies for browser clients.
	Cookies *CookieOptions

	DisabledRoutes []string

	RegisterDTO any // custom DTO structs (optional)
	LoginDTO    any
	RefreshDTO  any
	MeFields    []string // extra safe fields returned by GET /me

	RegisterHooks RegisterHooks

	RBAC               *RBACOptions
	PortalAccess       *PortalAccessOptions
	PermissionRegistry *PermissionRegistry

	OTP           *OTPOptions
	Impersonation *ImpersonationOptions
	OAuth         *OAuthOptions
	Telegram      *TelegramOptions
	PasswordReset *PasswordResetOptions
	Verification  *VerificationOptions
	Onboarding    *OnboardingOptions

	RateLimit      *RateLimitOptions
	LoginAttempts  *LoginAttemptOptions
	APIKey         *APIKeyOptions
	UserManagement *UserManagementOptions
	Session        *SessionOptions
	Relations      []string

	// AuditSink, when set, lets go-auth write auth-side events (login, logout,
	// password change/reset, OTP, registration) into the same audit trail that
	// go-crud uses. When the go-audit capture middleware is registered on the
	// router, that middleware enriches each event with full request/response/
	// client evidence and the sink is not required. Leave nil to disable auth
	// auditing (it is opt-in and never breaks a request).
	AuditSink goaudit.Sink
}

// RegisterHookContext is passed to registration hooks.
type RegisterHookContext struct {
	Payload    map[string]any
	Entity     any
	UserID     any
	DB         *gorm.DB
	AssignRole func(roleIDOrName string) error
}

type RegisterHooks struct {
	BeforeRegister func(*RegisterHookContext) error
	AfterRegister  func(*RegisterHookContext) error
}

// OTPDelivery is passed to OTP/verification/onboarding delivery callbacks.
type OTPDelivery struct {
	Identifier string
	Code       string
	Channel    string
	ExpiresAt  time.Time
	Metadata   map[string]any
	Context    map[string]any
}

type DeliveryContext struct {
	Identifier string
	User       any
}

type OTPOptions struct {
	Enabled                                                                                   bool
	CodeLength                                                                                int    // 4-10, default 6
	TTLSeconds                                                                                int    // default 300
	CooldownSeconds                                                                           int    // default 60
	MaxAttempts                                                                               int    // default 5
	LockSeconds                                                                               int    // default 300
	Channel                                                                                   string // default "email"
	CodeField, ExpiresAtField, AttemptsField, LastSentAtField, LockUntilField, InputCodeField string
	Metadata                                                                                  map[string]any
	BuildDeliveryContext                                                                      func(DeliveryContext) map[string]any
	DeliverCode                                                                               func(OTPDelivery) error // required when enabled
}

type PasswordResetOptions struct {
	Enabled                                                                       bool
	TokenLength                                                                   int // default 64
	TokenTTLSeconds                                                               int // default 3600
	TokenField, ExpiresAtField, AttemptsField, LockUntilField, LastRequestAtField string
	CooldownSeconds                                                               int // default 60
	MaxAttempts                                                                   int // default 5
	LockSeconds                                                                   int // default 300
	BuildResetContext                                                             func(DeliveryContext) map[string]any
	DeliverToken                                                                  func(OTPDelivery) error // required when enabled
}

type VerificationOptions struct {
	Enabled                                                        bool
	CodeLength                                                     int
	TTLSeconds                                                     int
	CooldownSeconds                                                int
	MaxAttempts                                                    int
	LockSeconds                                                    int
	Channel                                                        string
	VerifiedField, VerifiedAtField, CodeHashField, ExpiresAtField  string
	AttemptsField, LastSentAtField, LockUntilField, InputCodeField string
	IdentifierField                                                string
	DeliverCode                                                    func(OTPDelivery) error // required when enabled
}

type OnboardingOptions struct {
	Enabled                  bool
	CodeLength               int
	TTLSeconds               int
	CooldownSeconds          int
	MaxAttempts              int
	LockSeconds              int
	Channel                  string
	OnboardingTokenSecret    string
	OnboardingTokenExpiresIn time.Duration
	Metadata                 map[string]any
	BuildDeliveryContext     func(DeliveryContext) map[string]any
	DeliverCode              func(OTPDelivery) error // required when enabled
}

type RBACOptions struct {
	DirectPermissionsKey string
	UserRolesRelation    string
	// RequireAllPermissions controls whether Require / PermissionsMiddleware demand
	// every listed permission (true) or any one of them (false). Defaults to true
	// when unset (see Service.requireAllPermissions).
	RequireAllPermissions *bool
	PermissionEvaluator   func(PermissionEvaluationContext) (bool, error)
	SuperAdminPermission  string
}

type PermissionEvaluationContext struct {
	User                *AuthUser
	RequiredPermissions []string
	ResolvedPermissions []string
}

type PermissionRegistry struct {
	Resources []PermissionResource
}

type PermissionResource struct {
	Resource    string
	Permissions []string
}

type RateLimit struct {
	TTLSeconds int
	Limit      int
}

type RateLimitOptions struct {
	Enabled              bool
	Global               RateLimit
	Login                RateLimit
	Register             RateLimit
	Refresh              RateLimit
	OTPRequest           RateLimit
	OTPLogin             RateLimit
	PasswordResetRequest RateLimit
	PasswordResetReset   RateLimit
	Verify               RateLimit
	VerifyResend         RateLimit
	MFARecover           RateLimit
	KeyGenerator         func(c *gin.Context) string
	// Store plugs in a distributed rate-limit backend for multi-replica
	// deployments. When nil, a bounded in-memory fixed-window store with expiry
	// eviction is used. GORMRateLimitStore shares counters through the
	// application database without adding a dependency.
	Store RateLimitStore
	// OnStoreError selects fail-open (default) or fail-closed behavior when a
	// configured store is unavailable. It is ignored when Store is nil.
	OnStoreError StoreErrorPolicy
	// Observer receives bounded allow/deny/error decisions. Keys, IPs, and
	// identifiers are never passed to it.
	Observer RateLimitObserver
	// PrincipalLimits enables per-principal limits by operation. Operations not
	// present are not checked; mfa/recover is always capped with its defaults.
	PrincipalLimits map[string]RateLimit
}

type LoginAttemptOptions struct {
	Enabled        bool
	MaxAttempts    int
	LockSeconds    int
	AttemptsField  string
	LockUntilField string
}

type APIKeyOptions struct {
	Enabled    bool
	HeaderName string // default "x-api-key"
	KeyPrefix  string // default "nuk_live_"
}

type UserManagementOptions struct {
	Enabled           bool
	Permission        string // default "admin.access"
	ActiveField       string // default "is_active"
	ListFields        []string
	CreateFields      []string
	UpdateFields      []string
	ProfilePermission string // default "profile.edit"
	ProfileFields     []string
	Relations         []string
	AllowPassword     bool
	MaxLimit          int
}

// SessionOptions controls whether a user may hold multiple concurrent sessions.
//
// By default (Multi == false) go-auth enforces a single session: each login,
// refresh, or token issue overwrites the previous access/refresh nonce on the user
// row, so the prior session is invalidated. This is the safest default and
// requires no extra storage.
//
// With Multi == true, each token issue creates a row in the library-owned
// `sessions` table and the previous sessions remain valid. Logout revokes only the
// caller's session; password change / reset revoke all sessions.
type SessionOptions struct {
	// Multi enables multiple concurrent sessions per user.
	Multi bool
	// MaxSessions caps the number of concurrent (non-revoked) sessions per user
	// when Multi is true. Zero means unlimited.
	MaxSessions int
}

// PortalAccessOptions restricts which role types may sign in to a named portal.
// The portal is read from the request header (default X-Portal-Id). Requests
// without the header are not restricted, so non-browser clients keep working.
type PortalAccessOptions struct {
	Enabled bool
	Header  string
	Roles   map[string][]RoleType
}
