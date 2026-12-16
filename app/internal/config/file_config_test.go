package config

import (
	"testing"
	"time"
)

func TestFileConfigDefaultsAndValidation(t *testing.T) {
	for _, key := range []string{
		"FILE_PENDING_TTL_SECONDS", "FILE_MAX_PENDING_PER_USER",
		"FILE_MAX_USER_BYTES", "FILE_CLEANUP_INTERVAL_SECONDS", "FILE_CLEANUP_BATCH",
	} {
		t.Setenv(key, "")
	}
	t.Setenv("APP_ENV", "dev")

	cfg, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.FilePendingTTL != 24*time.Hour || cfg.FileCleanupInterval != 300*time.Second || cfg.FileCleanupBatch != 100 {
		t.Fatalf("file defaults = %v/%v/%d", cfg.FilePendingTTL, cfg.FileCleanupInterval, cfg.FileCleanupBatch)
	}
	if cfg.FileMaxPendingPerUser != 0 || cfg.FileMaxUserBytes != 0 {
		t.Fatal("file quotas must default to unlimited")
	}

	for _, tc := range []struct {
		key   string
		value string
	}{
		{key: "FILE_PENDING_TTL_SECONDS", value: "0"},
		{key: "FILE_MAX_PENDING_PER_USER", value: "-1"},
		{key: "FILE_MAX_USER_BYTES", value: "abc"},
		{key: "FILE_CLEANUP_INTERVAL_SECONDS", value: "0"},
		{key: "FILE_CLEANUP_BATCH", value: "0"},
	} {
		t.Run(tc.key+"="+tc.value, func(t *testing.T) {
			t.Setenv(tc.key, tc.value)
			if _, err := Load(); err == nil {
				t.Fatalf("Load must reject %s=%q", tc.key, tc.value)
			}
		})
	}
}
