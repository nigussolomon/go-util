package app

import (
	"github.com/nigussolomon/go-util-demo/internal/app/modules/posts"
	utilconfig "github.com/nigussolomon/go-util-demo/internal/app/util-config"
	"github.com/nigussolomon/go-util-demo/internal/config"

	goaudit "github.com/nigussolomon/go-util/libs/go-audit"
	goauth "github.com/nigussolomon/go-util/libs/go-auth"
	gocrud "github.com/nigussolomon/go-util/libs/go-crud"
	gofile "github.com/nigussolomon/go-util/libs/go-file"
	gonotify "github.com/nigussolomon/go-util/libs/go-notify"
	gopipe "github.com/nigussolomon/go-util/libs/go-pipe"
	"gorm.io/gorm"
)

// Registry holds every service, controller, and permission map the demo wires.
// It is built once in app.New and handed to the route layer; adding a new
// controller means adding its construction here and one route file under
// internal/routes — app.go itself never grows.
type Registry struct {
	Config       config.Config
	DB           *gorm.DB
	AuditService *gocrud.AuditService
	AuditSink    *goaudit.AsyncSink
	Auth         *goauth.Service
	Posts        *posts.Controller
	Files        *gofile.Service
	Notify       *gonotify.Service
	Pipe         *gopipe.Engine
	Permissions  map[string]string
	Generated    *GeneratedModules
}

// NewRegistry registers all services and controllers in one place, mirroring
// the wiring that used to live inline in app.New.
func NewRegistry(
	cfg config.Config,
	db *gorm.DB,
	userRoleID uint,
	observer goauth.RateLimitObserver,
	deliverOTP, deliverReset func(goauth.OTPDelivery) error,
) (*Registry, error) {
	permissionRegistry := utilconfig.AuthPermissionRegistry()
	registerGeneratedPermissions(permissionRegistry)

	auditService := gocrud.NewAuditService(db)
	auditSink := utilconfig.NewAuditSink(auditService)

	auth, err := utilconfig.NewAuthService(cfg, db, userRoleID, permissionRegistry, auditSink, observer, deliverOTP, deliverReset)
	if err != nil {
		return nil, err
	}
	postService := posts.NewService(db, auditService, cfg.RequireCreateIdempotency)
	postController := posts.NewController(postService)
	postPermissions := posts.BuildPermissions(permissionRegistry)
	generated := newGeneratedModules(db, auditService, permissionRegistry, cfg.RequireCreateIdempotency)
	files, err := utilconfig.NewFileService(cfg, db, auth)
	if err != nil {
		return nil, err
	}
	notify, err := utilconfig.NewNotifyService(cfg, db, auth)
	if err != nil {
		return nil, err
	}
	var pipe *gopipe.Engine
	if cfg.EnablePipe {
		pipe, err = utilconfig.NewPipeEngine(cfg, db, auth, auditService)
		if err != nil {
			return nil, err
		}
	}

	return &Registry{
		Config:       cfg,
		DB:           db,
		AuditService: auditService,
		AuditSink:    auditSink,
		Auth:         auth,
		Posts:        postController,
		Files:        files,
		Notify:       notify,
		Pipe:         pipe,
		Permissions:  postPermissions,
		Generated:    generated,
	}, nil
}

// Close drains the async audit sink and the go-pipe engine in the right order.
func (r *Registry) Close() error {
	if r.Pipe != nil {
		if err := r.Pipe.Close(); err != nil {
			return err
		}
	}
	return utilconfig.CloseAuditSink(r.AuditSink)
}
