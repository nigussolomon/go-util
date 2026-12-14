package gocrud

import (
	"log/slog"
	"time"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

// Endpoint identifies a generated route. It can be disabled via Options.
type Endpoint string

const (
	FindAll             Endpoint = "findAll"
	FindOne             Endpoint = "findOne"
	Create              Endpoint = "create"
	Update              Endpoint = "update"
	Remove              Endpoint = "remove"
	ChangeStatus        Endpoint = "changeStatus"
	FindAuditLogs       Endpoint = "findAuditLogs"
	FindMine            Endpoint = "findMine"
	GetApproval         Endpoint = "getApproval"
	SubmitApproval      Endpoint = "submitApproval"
	ApproveApproval     Endpoint = "approveApproval"
	RejectApproval      Endpoint = "rejectApproval"
	RequestModification Endpoint = "requestModification"
	ResubmitApproval    Endpoint = "resubmitApproval"
)

// Options configures a CRUD service. E is the GORM entity struct type.
type Options[E any] struct {
	// DB is the GORM handle. When nil, the db passed to New is used.
	DB *gorm.DB

	// PrimaryKeyField overrides auto-detection (Go field name or DB column).
	PrimaryKeyField string

	AllowedFilters    []string
	AllowedSortFields []string // empty = all valid identifiers
	Include           []string // GORM Preload relations, dot-notation supported
	Relations         []RelationConfig

	CreateDTO any // DTO type for create binding (defaults to E)
	UpdateDTO any // DTO type for update binding (defaults to E)

	DisabledEndpoints []Endpoint

	Hooks             Hooks[E]
	TransactionConfig TransactionConfig

	// AuditService enables persistent audit logs and GET /auditlogs.
	AuditService *AuditService
	// Logger receives structured logs for internal/audit errors (defaults to slog.Default()).
	Logger *slog.Logger
	// MaxBodyBytes caps HTTP JSON request bodies (default 1 MiB).
	MaxBodyBytes int64
	// Idempotency configures durable replay protection for supported mutations.
	Idempotency IdempotencyOptions

	// --- Ownership (Phase 4) ---
	UserOwnershipField         string
	FindMineQuery              func(*gorm.DB, any) *gorm.DB
	EnforceOwnership           bool
	OwnershipBypassPermissions []string
	OwnershipBypass            func(*OwnershipUser) bool
	SuperAdminPermission       string

	// CurrentUserResolver extracts the authenticated user from gin.Context.
	// The default reads go-auth's AuthUser by reflection (no import dependency).
	CurrentUserResolver func(*gin.Context) *OwnershipUser

	// --- Reserved: implemented in Phase 6 (pipelines) ---
	CursorStrategy   *CursorStrategy
	StatusPipeline   *StatusPipelineConfig
	ApprovalPipeline *ApprovalPipelineConfig
}

// RelationConfig resolves a payload field like authorID into a related entity.
type RelationConfig struct {
	Property string   // entity field to assign (e.g. "Author")
	Repo     *gorm.DB // DB session scoped to the related model
	IDField  string   // payload field; defaults to Property + "ID"
}

// TransactionConfig controls hook transactions.
type TransactionConfig struct {
	IsolationLevel string // READ UNCOMMITTED | READ COMMITTED | REPEATABLE READ | SERIALIZABLE
	Timeout        time.Duration
}

// RouteOptions configures RegisterRoutes.
type RouteOptions struct {
	Path             string // defaults to pluralized entity name
	EnableFindMine   bool   // Phase 4
	Permissions      Permissions
	EntityName       string // singular, for messages and audit
	EntityNamePlural string
	ResponseMessage  string
	Middleware       []gin.HandlerFunc
	Authorizer       Authorizer // optional bridge to go-auth, applied per permission
}

// Permissions maps endpoints to permission strings.
type Permissions struct {
	FindAll, FindOne, Create, Update, Remove              string
	FindMine, ChangeStatus, FindAuditLogs                 string
	GetApproval, SubmitApproval, ApproveApproval          string
	RejectApproval, RequestModification, ResubmitApproval string
}

// Authorizer is implemented by go-auth. It keeps go-crud free of an import
// dependency on go-auth while still allowing per-route permission checks.
type Authorizer interface {
	Require(permission string) gin.HandlerFunc
}

// OwnershipUser is the subset of the authenticated user used by ownership rules.
type OwnershipUser struct {
	ID          any
	TenantID    any
	Permissions []string
	Raw         any
}
