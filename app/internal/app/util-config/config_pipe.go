package utilconfig

import (
	"os"

	goauth "github.com/nigussolomon/go-util/libs/go-auth"
	gocrud "github.com/nigussolomon/go-util/libs/go-crud"
	gopipe "github.com/nigussolomon/go-util/libs/go-pipe"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"

	"github.com/nigussolomon/go-util-demo/internal/config"
)

// NewPipeEngine wires go-pipe with a disposable, namespace-per-pipe data plane
// and the shared durable control/audit planes.
func NewPipeEngine(cfg config.Config, db *gorm.DB, authService *goauth.Service, auditSvc *gocrud.AuditService) (*gopipe.Engine, error) {
	pipeDataDB, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		return nil, err
	}
	if sqlDB, err := pipeDataDB.DB(); err == nil {
		sqlDB.SetMaxOpenConns(1)
	}
	namespaceDir := cfg.PipeNamespaceDir
	if namespaceDir == "" {
		namespaceDir = os.TempDir() + "/gopipe-namespaces"
	}
	return gopipe.New(gopipe.Options{
		DataDB:       pipeDataDB,
		Namespaces:   true,
		NamespaceDir: namespaceDir,
		ControlDB:    db,
		AuditSink:    auditSvc,
		AuditReader:  pipeAuditReader{svc: auditSvc},
		Secrets:      gopipe.NewSecrets(),
		Authorizer:   authService,
		Controller: &gopipe.ControllerOptions{
			Enable: true,
			Path:   "pipes",
			Permissions: gopipe.PipePermissions{
				List: "admin.access", Upload: "admin.access", Update: "admin.access",
				Enable: "admin.access", Disable: "admin.access", Run: "admin.access",
				GetRun: "admin.access", ReadAudit: "admin.access", Data: "admin.access",
				ProjectsRead: "admin.access", ProjectsWrite: "admin.access",
				Secrets: "admin.access",
			},
		},
	})
}
