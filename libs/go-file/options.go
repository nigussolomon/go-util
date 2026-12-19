package gofile

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

// Options configures the file service.
type Options struct {
	DB         *gorm.DB // required: GORM handle for file metadata
	S3         S3Options
	Store      ObjectStore // optional: override S3Service (for tests or custom backends)
	Upload     *UploadOptions
	Controller *ControllerOptions

	// CurrentUserResolver extracts the uploader from gin.Context.
	// Default reads go-auth's AuthUser by reflection (no import dependency).
	CurrentUserResolver func(*gin.Context) *OwnershipUser

	// Authorizer is implemented by go-auth; applies per-endpoint permissions.
	Authorizer Authorizer

	// OwnershipBypassPermissions are permission strings that, when held by the
	// current user, bypass file ownership checks (e.g. an admin deleting any file).
	OwnershipBypassPermissions []string
	// SuperAdminPermission, when held by the current user, bypasses ownership
	// checks. Empty disables the super-admin bypass.
	SuperAdminPermission string

	// EnforceReadOwnership, when true, restricts GetFile and GetDownloadURL to the
	// file's owner or a bypass user (returning 404 on mismatch). It also scopes
	// FindAll to the caller's files and fails with 401 when no caller is present;
	// bypass users keep the unscoped listing behavior. FindMine is unchanged:
	// it lists the user ID passed by the caller.
	EnforceReadOwnership bool

	// MaxBodyBytes caps HTTP JSON request bodies (default 64 KiB).
	MaxBodyBytes int64
	// Logger receives structured logs for cleanup/storage errors (defaults to slog.Default()).
	Logger *slog.Logger
}

type S3Options struct {
	Endpoint        string       // custom endpoint (RustFS/MinIO, etc.); empty = AWS
	Region          string       // required
	Bucket          string       // required
	AccessKeyID     string       // optional: omit to use AWS default credential chain (IAM/IRSA)
	SecretAccessKey string       // optional: omit to use AWS default credential chain (IAM/IRSA)
	SessionToken    string       // optional temporary session token
	ForcePathStyle  bool         // true for RustFS/MinIO
	PublicURL       string       // public URL prefix
	HTTPClient      *http.Client // optional custom HTTP client (timeouts, TLS, transport)
}

type UploadOptions struct {
	MaxFileSize           int64         // 0 = unlimited
	AllowedMimeTypes      []string      // supports "image/*"
	PathPrefix            string        // default "uploads"
	PresignedURLExpiresIn time.Duration // default 1h
	// PendingTTL bounds how long an unconfirmed upload session survives.
	// Default 24h.
	PendingTTL time.Duration
	// MaxPendingPerUser caps unconfirmed sessions per user (0 = unlimited).
	MaxPendingPerUser int
	// MaxUserBytes caps total confirmed bytes per user (0 = unlimited). It is
	// enforced both when requesting and confirming an upload.
	MaxUserBytes int64
}

type ControllerOptions struct {
	// Enable is retained for configuration parity; existing callers pass
	// &ControllerOptions{Path: "files"} without setting Enable: true, so
	// RegisterRoutes mounts routes whenever Controller is non-nil. Set
	// Options.Controller to nil to disable route registration.
	Enable      bool
	Path        string // default "files"
	Permissions FilePermissions
	Middleware  []gin.HandlerFunc // applied to the file route group
}

type FilePermissions struct {
	Upload, Download, List, Remove string
}

// OwnershipUser is the subset of the authenticated user used for file ownership.
type OwnershipUser struct {
	ID          any
	Permissions []string
	Raw         any
}

// Authorizer is implemented by go-auth.
type Authorizer interface {
	Require(permission string) gin.HandlerFunc
}

// ObjectStore is the storage contract; S3Service implements it and tests can
// substitute a fake without any network access.
type ObjectStore interface {
	GeneratePresignedUploadURL(ctx context.Context, key, contentType string, expires time.Duration) (*PresignedUploadResult, error)
	GeneratePresignedDownloadURL(ctx context.Context, key string, expires time.Duration) (string, error)
	UploadBuffer(ctx context.Context, key string, buffer []byte, contentType string) error
	DeleteObject(ctx context.Context, key string) error
	ObjectInfo(ctx context.Context, key string) (exists bool, size int64, err error)
	GetObject(ctx context.Context, key string) (io.ReadCloser, error)
	Bucket() string
	PublicURL() string
}

type PresignedUploadResult struct {
	UploadURL string            `json:"uploadUrl"`
	Key       string            `json:"key"`
	FileID    string            `json:"fileId"`
	Headers   map[string]string `json:"headers,omitempty"`
}

type PresignedDownloadResult struct {
	DownloadURL string `json:"downloadUrl"`
}
