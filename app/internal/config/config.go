// Package config loads demo API configuration from the environment.
package config

import (
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"
)

type Config struct {
	AppEnv               string
	Port                 string
	Debug                bool
	LogLevel             string
	LogFormat            string
	LogSource            bool
	OTELServiceName      string
	OTELExporterEndpoint string
	PrometheusURL        string
	EnableSwagger        bool
	SeedDemoData         bool
	SeedAdminEmail       string
	SeedAdminPassword    string
	EnablePipe           bool
	EnableBot            bool
	// BotTokenKey is a base64-encoded 16/24/32 byte AES key. go-bot fails closed
	// when go-bot is enabled and this key is missing or invalid.
	BotTokenKey              string
	BotWebhookBaseURL        string
	BotSendAllowlist         string
	RequireCreateIdempotency bool
	// RateLimitStore selects the shared limiter backend: "memory" (default,
	// per process) or "gorm" (shared through the application database).
	RateLimitStore string
	// RateLimitOnStoreError is "open" (default) or "closed".
	RateLimitOnStoreError string
	// PrincipalRateLimits is a comma-separated allowlist of operations that
	// get per-principal limiting: login, otp/login, password-reset/reset,
	// mfa/recover. Empty means only the always-on recovery cap applies.
	PrincipalRateLimits string
	// RateLimitCleanupInterval and RateLimitCleanupBatch bound the cleanup job
	// that reclaims expired counters when RateLimitStore is "gorm".
	RateLimitCleanupInterval time.Duration
	RateLimitCleanupBatch    int

	// File upload retention and quota bounds. Zero quotas are unlimited.
	FilePendingTTL        time.Duration
	FileMaxPendingPerUser int
	FileMaxUserBytes      int64
	FileCleanupInterval   time.Duration
	FileCleanupBatch      int
	// PipeNamespaceDir is where per-pipe SQLite namespaces are stored. Empty
	// means the OS temp directory (the disposable default).
	PipeNamespaceDir string
	DatabaseDSN      string
	JWTSecret        string
	RefreshSecret    string
	S3Endpoint       string
	S3Region         string
	S3Bucket         string
	S3AccessKey      string
	S3SecretKey      string
	S3PublicURL      string

	// Notification settings. FCM/SMTP providers are enabled by the presence
	// of their credentials; the HTTP surface is controlled by NotifyEnabled.
	NotifyEnabled   bool
	FCMProjectID    string
	FCMClientEmail  string
	FCMPrivateKey   string
	SMTPHost        string
	SMTPPort        int
	SMTPUser        string
	SMTPPass        string
	SMTPFromName    string
	SMTPFromAddress string
	// NotifyWorkersEnabled opts the generated project into the durable delivery
	// pool. Bounds are validated at startup.
	NotifyWorkersEnabled    bool
	NotifyWorkerConcurrency int
	NotifyWorkerPollSeconds int
	NotifyWorkerMaxAttempts int

	// DisableRateLimit and CodeCaptureFile are populated ONLY in builds compiled
	// with `-tags e2e` (see config_e2e.go). Production builds always keep them
	// disabled/empty.
	DisableRateLimit bool
	CodeCaptureFile  string

	// SessionMulti enables multi-session auth (multiple concurrent sessions per
	// user). Default (false) enforces single-session.
	SessionMulti bool
	// SessionMaxSessions caps concurrent sessions per user when SessionMulti is
	// true (0 = unlimited).
	SessionMaxSessions int
	// PasswordResetEnabled turns on /auth/password-reset/* routes.
	PasswordResetEnabled bool
	// VerificationEnabled turns on /auth/verify* and requires email verification
	// after registration. It is opt-in so the demo's register flow can sign in
	// immediately; production deployments should enable it.
	VerificationEnabled bool
	// OTPEnabled turns on OTP login and the MFA challenge endpoints.
	OTPEnabled bool
	// OTPChannel is the delivery channel ("email" or "phone").
	OTPChannel string
	// Google OAuth credentials. Empty values disable the provider.
	GoogleClientID     string
	GoogleClientSecret string
	GoogleRedirectURL  string
	GoogleClientURL    string
	// Telegram Mini App authentication policy. Bot credentials and bot IDs come
	// from go-bot's registry; these are verification/link TTL settings only.
	TelegramInitDataTTL  int
	TelegramLinkTokenTTL int
	// Impersonation settings. Enabled only with a key.
	ImpersonationEnabled  bool
	ImpersonationKey      string
	ImpersonationAdminURL string
	CookieDomain          string
	// PortalAccessEnabled restricts which role types may sign in per portal.
	PortalAccessEnabled bool
}

// Load reads configuration from the environment. Outside APP_ENV=dev, required
// secrets and DatabaseDSN must be explicitly provided (fail-fast).
func Load() (Config, error) {
	appEnv := env("APP_ENV", "production")
	isDev := appEnv == "dev" || appEnv == "development"

	cleanupSeconds, err := strictIntEnv("AUTH_RATE_LIMIT_CLEANUP_INTERVAL_SECONDS", 300)
	if err != nil {
		return Config{}, err
	}
	cleanupBatch, err := strictIntEnv("AUTH_RATE_LIMIT_CLEANUP_BATCH", 500)
	if err != nil {
		return Config{}, err
	}
	filePendingTTL, err := strictIntEnv("FILE_PENDING_TTL_SECONDS", 86400)
	if err != nil {
		return Config{}, err
	}
	fileMaxPending, err := strictIntEnv("FILE_MAX_PENDING_PER_USER", 0)
	if err != nil {
		return Config{}, err
	}
	fileMaxBytes, err := strictInt64Env("FILE_MAX_USER_BYTES", 0)
	if err != nil {
		return Config{}, err
	}
	fileCleanupInterval, err := strictIntEnv("FILE_CLEANUP_INTERVAL_SECONDS", 300)
	if err != nil {
		return Config{}, err
	}
	fileCleanupBatch, err := strictIntEnv("FILE_CLEANUP_BATCH", 100)
	if err != nil {
		return Config{}, err
	}

	seedDemo := isDev
	if v := os.Getenv("SEED_DEMO_DATA"); v != "" {
		seedDemo = v == "true"
	}

	cfg := Config{
		AppEnv:                   appEnv,
		Port:                     env("PORT", "3000"),
		Debug:                    os.Getenv("DEBUG") == "true",
		LogLevel:                 env("LOG_LEVEL", "info"),
		LogFormat:                env("LOG_FORMAT", "json"),
		LogSource:                os.Getenv("LOG_SOURCE") == "true",
		OTELServiceName:          env("OTEL_SERVICE_NAME", "go-util-demo"),
		OTELExporterEndpoint:     env("OTEL_EXPORTER_OTLP_ENDPOINT", "http://localhost:4318"),
		PrometheusURL:            env("PROMETHEUS_URL", "http://localhost:9090"),
		EnableSwagger:            os.Getenv("ENABLE_SWAGGER") == "true" || isDev,
		SeedDemoData:             seedDemo,
		SeedAdminEmail:           os.Getenv("SEED_ADMIN_EMAIL"),
		SeedAdminPassword:        os.Getenv("SEED_ADMIN_PASSWORD"),
		EnablePipe:               os.Getenv("ENABLE_PIPE") != "false",
		EnableBot:                os.Getenv("ENABLE_BOT") == "true",
		BotTokenKey:              os.Getenv("BOT_TOKEN_ENCRYPTION_KEY"),
		BotWebhookBaseURL:        os.Getenv("BOT_WEBHOOK_BASE_URL"),
		BotSendAllowlist:         os.Getenv("BOT_SEND_ALLOWLIST"),
		RequireCreateIdempotency: os.Getenv("REQUIRE_CREATE_IDEMPOTENCY") == "true",
		RateLimitStore:           env("AUTH_RATE_LIMIT_STORE", "memory"),
		RateLimitOnStoreError:    env("AUTH_RATE_LIMIT_ON_STORE_ERROR", "open"),
		PrincipalRateLimits:      env("AUTH_PRINCIPAL_RATE_LIMITS", ""),
		RateLimitCleanupInterval: time.Duration(cleanupSeconds) * time.Second,
		RateLimitCleanupBatch:    cleanupBatch,
		FilePendingTTL:           time.Duration(filePendingTTL) * time.Second,
		FileMaxPendingPerUser:    fileMaxPending,
		FileMaxUserBytes:         fileMaxBytes,
		FileCleanupInterval:      time.Duration(fileCleanupInterval) * time.Second,
		FileCleanupBatch:         fileCleanupBatch,
		PipeNamespaceDir:         os.Getenv("PIPE_NAMESPACE_DIR"),
		DatabaseDSN:              os.Getenv("DATABASE_DSN"),
		JWTSecret:                os.Getenv("JWT_SECRET"),
		RefreshSecret:            os.Getenv("REFRESH_TOKEN_SECRET"),
		S3Endpoint:               os.Getenv("S3_ENDPOINT"),
		S3Region:                 env("S3_REGION", "us-east-1"),
		S3Bucket:                 env("S3_BUCKET", "go-util"),
		S3AccessKey:              os.Getenv("AWS_ACCESS_KEY_ID"),
		S3SecretKey:              os.Getenv("AWS_SECRET_ACCESS_KEY"),
		S3PublicURL:              os.Getenv("S3_PUBLIC_URL"),
		NotifyEnabled:            os.Getenv("NOTIFY_ENABLED") == "true",
		FCMProjectID:             os.Getenv("FCM_PROJECT_ID"),
		FCMClientEmail:           os.Getenv("FCM_CLIENT_EMAIL"),
		FCMPrivateKey:            os.Getenv("FCM_PRIVATE_KEY"),
		SMTPHost:                 os.Getenv("SMTP_HOST"),
		SMTPPort:                 intEnv("SMTP_PORT", 587),
		SMTPUser:                 os.Getenv("SMTP_USER"),
		SMTPPass:                 os.Getenv("SMTP_PASS"),
		SMTPFromName:             os.Getenv("SMTP_FROM_NAME"),
		SMTPFromAddress:          os.Getenv("SMTP_FROM_ADDRESS"),
		NotifyWorkersEnabled:     os.Getenv("NOTIFY_WORKERS_ENABLED") == "true",
		NotifyWorkerConcurrency:  intEnv("NOTIFY_WORKER_CONCURRENCY", 2),
		NotifyWorkerPollSeconds:  intEnv("NOTIFY_WORKER_POLL_SECONDS", 5),
		NotifyWorkerMaxAttempts:  intEnv("NOTIFY_WORKER_MAX_ATTEMPTS", 5),
		SessionMulti:             os.Getenv("SESSION_MULTI") == "true",
		PasswordResetEnabled:     os.Getenv("PASSWORD_RESET_ENABLED") == "true",
		VerificationEnabled:      os.Getenv("VERIFICATION_ENABLED") == "true",
		OTPEnabled:               os.Getenv("OTP_ENABLED") == "true",
		OTPChannel:               env("OTP_CHANNEL", "email"),
		GoogleClientID:           os.Getenv("GOOGLE_CLIENT_ID"),
		GoogleClientSecret:       os.Getenv("GOOGLE_CLIENT_SECRET"),
		GoogleRedirectURL:        os.Getenv("GOOGLE_REDIRECT_URL"),
		GoogleClientURL:          os.Getenv("GOOGLE_CLIENT_URL"),
		TelegramInitDataTTL:      intEnv("TELEGRAM_INIT_DATA_TTL_SECONDS", 300),
		TelegramLinkTokenTTL:     intEnv("TELEGRAM_LINK_TOKEN_TTL_SECONDS", 300),
		ImpersonationEnabled:     os.Getenv("IMPERSONATION_ENABLED") == "true",
		ImpersonationKey:         os.Getenv("IMPERSONATION_KEY"),
		ImpersonationAdminURL:    os.Getenv("IMPERSONATION_ADMIN_URL"),
		CookieDomain:             os.Getenv("COOKIE_DOMAIN"),
		PortalAccessEnabled:      os.Getenv("PORTAL_ACCESS_ENABLED") == "true",
		SessionMaxSessions:       intEnv("SESSION_MAX", 0),
	}

	switch cfg.RateLimitStore {
	case "memory", "gorm":
	default:
		return Config{}, fmt.Errorf("config: AUTH_RATE_LIMIT_STORE must be memory or gorm, got %q", cfg.RateLimitStore)
	}
	switch cfg.RateLimitOnStoreError {
	case "open", "closed":
	default:
		return Config{}, fmt.Errorf("config: AUTH_RATE_LIMIT_ON_STORE_ERROR must be open or closed, got %q", cfg.RateLimitOnStoreError)
	}
	for _, operation := range strings.Split(cfg.PrincipalRateLimits, ",") {
		operation = strings.TrimSpace(operation)
		if operation == "" {
			continue
		}
		switch operation {
		case "login", "otp/login", "password-reset/reset", "mfa/recover":
		default:
			return Config{}, fmt.Errorf("config: AUTH_PRINCIPAL_RATE_LIMITS contains unknown operation %q", operation)
		}
	}
	if cfg.RateLimitCleanupInterval <= 0 {
		return Config{}, errors.New("config: AUTH_RATE_LIMIT_CLEANUP_INTERVAL_SECONDS must be positive")
	}
	if cfg.RateLimitCleanupBatch <= 0 {
		return Config{}, errors.New("config: AUTH_RATE_LIMIT_CLEANUP_BATCH must be positive")
	}
	if cfg.FilePendingTTL <= 0 || cfg.FileCleanupInterval <= 0 || cfg.FileCleanupBatch <= 0 {
		return Config{}, errors.New("config: file cleanup TTL, interval, and batch must be positive")
	}
	if cfg.FileMaxPendingPerUser < 0 || cfg.FileMaxUserBytes < 0 {
		return Config{}, errors.New("config: file quotas must not be negative")
	}
	if cfg.NotifyWorkersEnabled && (cfg.NotifyWorkerConcurrency <= 0 ||
		cfg.NotifyWorkerPollSeconds <= 0 || cfg.NotifyWorkerMaxAttempts <= 0) {
		return Config{}, errors.New("config: notify worker bounds must be positive when enabled")
	}

	if isDev {
		if cfg.DatabaseDSN == "" {
			cfg.DatabaseDSN = "host=localhost user=postgres password=postgres dbname=go_util port=5432 sslmode=disable"
		}
		if cfg.JWTSecret == "" {
			cfg.JWTSecret = "dev-only-jwt-secret-do-not-use-in-production-32b"
		}
		if cfg.RefreshSecret == "" {
			cfg.RefreshSecret = "dev-only-refresh-secret-do-not-use-in-prod-32b"
		}
		if cfg.S3AccessKey == "" {
			cfg.S3AccessKey = "minioadmin"
		}
		if cfg.S3SecretKey == "" {
			cfg.S3SecretKey = "minioadmin"
		}
	} else {
		if cfg.Debug {
			return Config{}, errors.New("config: DEBUG must be false outside APP_ENV=dev")
		}
		if cfg.SeedDemoData {
			return Config{}, errors.New("config: SEED_DEMO_DATA must be false outside APP_ENV=dev")
		}
		if cfg.DatabaseDSN == "" {
			return Config{}, errors.New("config: DATABASE_DSN is required outside APP_ENV=dev")
		}
		if len(cfg.JWTSecret) < 32 {
			return Config{}, errors.New("config: JWT_SECRET must be at least 32 bytes outside APP_ENV=dev")
		}
		if len(cfg.RefreshSecret) < 32 {
			return Config{}, errors.New("config: REFRESH_TOKEN_SECRET must be at least 32 bytes outside APP_ENV=dev")
		}
		if cfg.JWTSecret == cfg.RefreshSecret {
			return Config{}, errors.New("config: JWT_SECRET and REFRESH_TOKEN_SECRET must be distinct outside APP_ENV=dev")
		}
		if cfg.JWTSecret == "dev-only-jwt-secret-do-not-use-in-production-32b" ||
			cfg.RefreshSecret == "dev-only-refresh-secret-do-not-use-in-prod-32b" {
			return Config{}, errors.New("config: dev-only JWT secrets are forbidden outside APP_ENV=dev")
		}
		if cfg.ImpersonationEnabled && len(cfg.ImpersonationKey) < 32 {
			return Config{}, errors.New("config: IMPERSONATION_KEY must be at least 32 bytes when enabled outside APP_ENV=dev")
		}
	}

	applyE2ESeams(&cfg)
	return cfg, nil
}

func env(key, fallback string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return fallback
}

func strictIntEnv(key string, fallback int) (int, error) {
	value := os.Getenv(key)
	if value == "" {
		return fallback, nil
	}
	parsed, err := strconv.Atoi(value)
	if err != nil {
		return 0, fmt.Errorf("config: %s must be an integer", key)
	}
	return parsed, nil
}

func strictInt64Env(key string, fallback int64) (int64, error) {
	value := os.Getenv(key)
	if value == "" {
		return fallback, nil
	}
	parsed, err := strconv.ParseInt(value, 10, 64)
	if err != nil {
		return 0, fmt.Errorf("config: %s must be an integer", key)
	}
	return parsed, nil
}

func intEnv(key string, fallback int) int {
	if value := os.Getenv(key); value != "" {
		if parsed, err := strconv.Atoi(value); err == nil {
			return parsed
		}
	}
	return fallback
}
