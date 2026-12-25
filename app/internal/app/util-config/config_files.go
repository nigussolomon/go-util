package utilconfig

import (
	"github.com/gin-gonic/gin"
	goauth "github.com/nigussolomon/go-util/libs/go-auth"
	gofile "github.com/nigussolomon/go-util/libs/go-file"
	"gorm.io/gorm"

	"github.com/nigussolomon/go-util-demo/internal/config"
)

// NewFileService wires go-file with S3/MinIO settings, JWT gating, and RBAC.
func NewFileService(cfg config.Config, db *gorm.DB, authService *goauth.Service) (*gofile.Service, error) {
	return gofile.New(gofile.Options{
		DB: db,
		S3: gofile.S3Options{
			Endpoint:        cfg.S3Endpoint,
			Region:          cfg.S3Region,
			Bucket:          cfg.S3Bucket,
			AccessKeyID:     cfg.S3AccessKey,
			SecretAccessKey: cfg.S3SecretKey,
			PublicURL:       cfg.S3PublicURL,
			ForcePathStyle:  cfg.S3Endpoint != "",
		},
		Upload: &gofile.UploadOptions{
			AllowedMimeTypes:  []string{"image/jpeg", "image/png", "image/gif", "image/webp", "application/pdf"},
			PendingTTL:        cfg.FilePendingTTL,
			MaxPendingPerUser: cfg.FileMaxPendingPerUser,
			MaxUserBytes:      cfg.FileMaxUserBytes,
		},
		Controller: &gofile.ControllerOptions{
			Enable:     true,
			Path:       "files",
			Middleware: []gin.HandlerFunc{authService.JWTMiddleware()},
			Permissions: gofile.FilePermissions{
				Upload: "files.create", Download: "files.read",
				List: "files.read", Remove: "files.delete",
			},
		},
		Authorizer:                 authService,
		EnforceReadOwnership:       true,
		OwnershipBypassPermissions: []string{"admin.access"},
		SuperAdminPermission:       "admin.access",
	})
}
