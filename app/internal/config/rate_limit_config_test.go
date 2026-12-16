package config

import (
	"testing"

	goauth "github.com/nigussolomon/go-util/libs/go-auth"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func TestRateLimitConfigDefaultsAndValidation(t *testing.T) {
	for _, key := range []string{
		"AUTH_RATE_LIMIT_STORE", "AUTH_RATE_LIMIT_ON_STORE_ERROR",
		"AUTH_RATE_LIMIT_CLEANUP_INTERVAL_SECONDS", "AUTH_RATE_LIMIT_CLEANUP_BATCH",
		"AUTH_PRINCIPAL_RATE_LIMITS",
	} {
		t.Setenv(key, "")
	}
	t.Setenv("APP_ENV", "dev")

	cfg, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.RateLimitStore != "memory" || cfg.RateLimitOnStoreError != "open" {
		t.Fatalf("defaults = %q/%q", cfg.RateLimitStore, cfg.RateLimitOnStoreError)
	}
	if cfg.RateLimitCleanupInterval.Seconds() != 300 || cfg.RateLimitCleanupBatch != 500 {
		t.Fatalf("cleanup defaults = %v/%d", cfg.RateLimitCleanupInterval, cfg.RateLimitCleanupBatch)
	}
	if cfg.PrincipalRateLimits != "" {
		t.Fatalf("principal limits default = %q, want empty", cfg.PrincipalRateLimits)
	}

	for _, tc := range []struct {
		key   string
		value string
	}{
		{key: "AUTH_RATE_LIMIT_STORE", value: "redis"},
		{key: "AUTH_RATE_LIMIT_ON_STORE_ERROR", value: "strict"},
		{key: "AUTH_RATE_LIMIT_CLEANUP_INTERVAL_SECONDS", value: "abc"},
		{key: "AUTH_RATE_LIMIT_CLEANUP_BATCH", value: "0"},
		{key: "AUTH_PRINCIPAL_RATE_LIMITS", value: "redis"},
	} {
		t.Run(tc.key+"="+tc.value, func(t *testing.T) {
			t.Setenv(tc.key, tc.value)
			if _, err := Load(); err == nil {
				t.Fatalf("Load must reject %s=%q", tc.key, tc.value)
			}
		})
	}
}

func TestMigrateGatesRateLimitTable(t *testing.T) {
	for _, tc := range []struct {
		store     string
		wantTable bool
	}{
		{store: "memory", wantTable: false},
		{store: "gorm", wantTable: true},
	} {
		t.Run(tc.store, func(t *testing.T) {
			db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
			if err != nil {
				t.Fatal(err)
			}
			sqlDB, err := db.DB()
			if err != nil {
				t.Fatal(err)
			}
			sqlDB.SetMaxOpenConns(1)
			if err := Migrate(Config{RateLimitStore: tc.store}, db); err != nil {
				t.Fatal(err)
			}
			if got := db.Migrator().HasTable(&goauth.RateLimitRecord{}); got != tc.wantTable {
				t.Fatalf("rate-limit table = %v, want %v", got, tc.wantTable)
			}
		})
	}
}
