package gopipe

import (
	"context"
	"log/slog"

	"github.com/gin-gonic/gin"
	goaudit "github.com/nigussolomon/go-util/libs/go-audit"
	"gorm.io/gorm"
)

// User is the authenticated principal. It is mirrored from go-auth to keep the
// pipe layer free of a hard dependency at this layer; the go-auth bridge
// populates it in the admin API (Phase 8).
type User struct {
	ID          any
	Permissions []string
}

// Authorizer gates admin endpoints. The go-auth bridge implements Require and
// returns a gin middleware that enforces a permission string.
type Authorizer interface {
	Require(permission string) gin.HandlerFunc
}

// PipePermissions maps admin endpoints to go-auth permission strings. An empty
// string leaves the endpoint open (use the Authorizer to enforce).
type PipePermissions struct {
	List          string
	Upload        string
	Enable        string
	Disable       string
	Run           string
	GetRun        string
	ReadAudit     string
	Secrets       string
	Update        string
	Data          string
	ProjectsRead  string
	ProjectsWrite string
}

// Default go-auth permission strings for the admin endpoints (spec taxonomy).
const (
	PermPipesRead     = "pipes.read"
	PermPipesCreate   = "pipes.create"
	PermPipesEnable   = "pipes.enable"
	PermPipesDisable  = "pipes.disable"
	PermPipesRun      = "pipes.run"
	PermAuditRead     = "audit.read"
	PermPipesSecrets  = "pipes.secrets"
	PermPipesUpdate   = "pipes.update"
	PermDataRead      = "data.read"
	PermProjectsRead  = "projects.read"
	PermProjectsWrite = "projects.write"
)

// ControllerOptions configures the optional admin HTTP API.
type ControllerOptions struct {
	// Enable is reserved for explicit future gating; currently a non-nil
	// Options.Controller enables route registration (matching existing callers
	// and go-file). Set Options.Controller to nil to disable the admin API.
	Enable bool
	// Path is the router-group prefix. Default "pipes".
	Path string
	// Permissions is the per-endpoint RBAC mapping.
	Permissions PipePermissions
}

// RouteOptions is reserved for RegisterRoutes (Phase 8).
type RouteOptions struct{}

// AuditReader is an OPTIONAL capability for the audit sink to serve stored
// records back over the admin API. Sinks that persist (e.g. a go-crud-backed
// ledger) implement it; when the configured sink does not, the read-audit
// endpoint returns 501 Not Implemented.
type AuditReader interface {
	Read(ctx context.Context, filter AuditQuery) ([]goaudit.Record, error)
}

// AuditQuery scopes a read-audit request. Empty fields are wildcard.
type AuditQuery struct {
	Action   string
	Entity   string
	EntityID string
	Limit    int
}

// Options configures a Pipe engine.
//
// DataDB is the disposable data plane (landing tables, identity map, quarantine).
// ControlDB is the durable control plane (pipe definitions + run metadata).
// AuditSink is the durable audit ledger (go-audit). Secrets resolves credential
// references to in-memory material; Authorizer and CurrentUserResolver bridge
// go-auth for the admin API.
type Options struct {
	// DataDB is the throwaway landing database. Required.
	DataDB *gorm.DB
	// Namespaces enables one isolated data-plane namespace per pipe. With it off
	// (the default) all landing tables live in DataDB exactly as before.
	Namespaces bool
	// NamespaceDir is where per-pipe SQLite files are stored when Namespaces is
	// enabled. Empty means shared-cache in-memory databases.
	NamespaceDir string
	// ControlDB is the durable definitions/runs store. Required.
	ControlDB *gorm.DB
	// AuditSink is the durable audit ledger. Required.
	AuditSink goaudit.Sink
	// AuditReader optionally serves audit records back over the admin API.
	AuditReader AuditReader
	// Secrets resolves credential/key references to in-memory material. Required.
	Secrets Secrets
	// SecretStoreKeyRef resolves the master key for the per-pipe encrypted secret
	// store (default "secret:PIPE_SECRET_KEY"). If it cannot be resolved, the store
	// is disabled and secret: refs fall back to the root Secrets resolver.
	SecretStoreKeyRef string

	// Authorizer is the optional go-auth permission bridge.
	Authorizer Authorizer
	// CurrentUserResolver extracts the authenticated user (defaults to go-auth by
	// reflection in the admin API).
	CurrentUserResolver func(*gin.Context) *User

	// Controller configures the admin API; nil disables it.
	Controller *ControllerOptions

	// Logger receives internal/audit errors. Defaults to slog.Default().
	Logger *slog.Logger

	// MaxRecordBytes caps a single raw record (default 1 MiB).
	MaxRecordBytes int64
	// MaxUploadBytes caps the admin upload body (default 1 MiB).
	MaxUploadBytes int64
}
