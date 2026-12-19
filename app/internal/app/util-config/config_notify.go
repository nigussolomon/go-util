package utilconfig

import (
	"time"

	goauth "github.com/nigussolomon/go-util/libs/go-auth"
	gonotify "github.com/nigussolomon/go-util/libs/go-notify"
	"gorm.io/gorm"

	"github.com/nigussolomon/go-util-demo/internal/config"
)

// NewNotifyService wires go-notify. Providers are enabled by credentials, while
// the HTTP surface is gated by NOTIFY_ENABLED. Socket streaming is left to the
// consumer: supply a Verifier or socket.authorize when enabling it.
func NewNotifyService(cfg config.Config, db *gorm.DB, auth *goauth.Service) (*gonotify.Service, error) {
	if !cfg.NotifyEnabled {
		return nil, nil
	}
	options := gonotify.Options{
		DB:              db,
		Authorizer:      auth,
		AdminPermission: "admin.access",
		Controller: &gonotify.ControllerOptions{
			Enable: true,
			Path:   "notify",
			Permissions: gonotify.NotifyPermissions{
				Devices: "notify.devices",
				Push:    "notify.push",
				Email:   "notify.email",
				History: "notify.history",
				Mine:    "notify.mine",
			},
		},
	}
	if cfg.FCMProjectID != "" && cfg.FCMClientEmail != "" && cfg.FCMPrivateKey != "" {
		options.FCM = &gonotify.FCMOptions{
			Enabled:     true,
			ProjectID:   cfg.FCMProjectID,
			ClientEmail: cfg.FCMClientEmail,
			PrivateKey:  cfg.FCMPrivateKey,
		}
	}
	if cfg.SMTPHost != "" && cfg.SMTPPort > 0 && cfg.SMTPFromAddress != "" {
		options.SMTP = &gonotify.SMTPOptions{
			Enabled: true,
			Host:    cfg.SMTPHost,
			Port:    cfg.SMTPPort,
			User:    cfg.SMTPUser,
			Pass:    cfg.SMTPPass,
			From:    gonotify.From{Name: cfg.SMTPFromName, Address: cfg.SMTPFromAddress},
		}
	}
	if cfg.NotifyWorkersEnabled {
		options.Worker = &gonotify.WorkerOptions{
			Enabled:      true,
			Concurrency:  cfg.NotifyWorkerConcurrency,
			PollInterval: time.Duration(cfg.NotifyWorkerPollSeconds) * time.Second,
			MaxAttempts:  cfg.NotifyWorkerMaxAttempts,
		}
	}
	return gonotify.New(options)
}
