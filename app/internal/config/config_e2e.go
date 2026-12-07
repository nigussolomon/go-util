//go:build e2e

package config

import "os"

func applyE2ESeams(cfg *Config) {
	cfg.DisableRateLimit = os.Getenv("E2E_DISABLE_RATE_LIMIT") == "true"
	cfg.CodeCaptureFile = os.Getenv("E2E_CODE_CAPTURE_FILE")
}
