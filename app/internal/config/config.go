// Package config loads demo API configuration from the environment.
package config

import (
	"os"
	"strconv"
)

type Config struct {
	Port          string
	Debug         bool
	DatabaseDSN   string
	JWTSecret     string
	RefreshSecret string
	S3Endpoint    string
	S3Region      string
	S3Bucket      string
	S3AccessKey   string
	S3SecretKey   string
	S3PublicURL   string

	// DisableRateLimit is a test-only seam. When true, go-auth's rate limiting
	// and per-account login lockout are turned off so the bulk e2e suite can run
	// deterministically. Default (false) keeps the security defaults intact.
	DisableRateLimit bool
	// CodeCaptureFile, when set, records every delivered OTP / reset / verification
	// code as "<identifier>\t<code>" lines so the e2e suite can drive flows that
	// require a code without parsing unstructured logs.
	CodeCaptureFile string

	// SessionMulti enables multi-session auth (multiple concurrent sessions per
	// user). Default (false) enforces single-session: each login invalidates the
	// previous session.
	SessionMulti bool
	// SessionMaxSessions caps concurrent sessions per user when SessionMulti is
	// true (0 = unlimited).
	SessionMaxSessions int
}

func Load() Config {
	return Config{
		Port:          env("PORT", "3000"),
		Debug:         os.Getenv("DEBUG") == "true",
		DatabaseDSN:   env("DATABASE_DSN", "host=localhost user=postgres password=postgres dbname=go_util port=5432 sslmode=disable"),
		JWTSecret:     env("JWT_SECRET", "demo-jwt-secret"),
		RefreshSecret: env("REFRESH_TOKEN_SECRET", "demo-refresh-secret"),
		S3Endpoint:    os.Getenv("S3_ENDPOINT"),
		S3Region:      env("S3_REGION", "us-east-1"),
		S3Bucket:      env("S3_BUCKET", "go-util"),
		S3AccessKey:   env("AWS_ACCESS_KEY_ID", "minioadmin"),
		S3SecretKey:   env("AWS_SECRET_ACCESS_KEY", "minioadmin"),
		S3PublicURL:   os.Getenv("S3_PUBLIC_URL"),
		// E2E-only seams; default to secure behavior.
		DisableRateLimit: os.Getenv("E2E_DISABLE_RATE_LIMIT") == "true",
		CodeCaptureFile:  os.Getenv("E2E_CODE_CAPTURE_FILE"),
		// Session policy (production config, not an e2e seam).
		SessionMulti:       os.Getenv("SESSION_MULTI") == "true",
		SessionMaxSessions: intEnv("SESSION_MAX", 0),
	}
}

func env(key, fallback string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return fallback
}

func intEnv(key string, fallback int) int {
	if value := os.Getenv(key); value != "" {
		if parsed, err := strconv.Atoi(value); err == nil {
			return parsed
		}
	}
	return fallback
}
