package gofile

import (
	"time"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

// Options configures the file service.
type Options struct {
	DB         *gorm.DB // required: GORM handle for file metadata
	S3         S3Options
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
}

type S3Options struct {
	Endpoint        string // custom endpoint (MinIO, etc.); empty = AWS
	Region          string // required
	Bucket          string // required
	AccessKeyID     string // required
	SecretAccessKey string // required
	ForcePathStyle  bool   // true for MinIO
	PublicURL       string // public URL prefix
}

type UploadOptions struct {
	MaxFileSize           int64         // 0 = unlimited
	AllowedMimeTypes      []string      // supports "image/*"
	PathPrefix            string        // default "uploads"
	PresignedURLExpiresIn time.Duration // default 1h
}

type ControllerOptions struct {
	Enable      bool   // default true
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
	GeneratePresignedUploadURL(key, contentType string, expires time.Duration) (*PresignedUploadResult, error)
	GeneratePresignedDownloadURL(key string, expires time.Duration) (string, error)
	UploadBuffer(key string, buffer []byte, contentType string) error
	DeleteObject(key string) error
	ObjectExists(key string) (bool, error)
	ObjectSize(key string) (int64, error) // object size in bytes (0 when unknown)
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
