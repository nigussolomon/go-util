package goauth

import (
	"context"
	"net/http"

	goerror "github.com/nigussolomon/go-util/libs/go-error"
	migrate "github.com/nigussolomon/go-util/libs/go-migrate"
	"gorm.io/gorm"
)

// migrationSteps is the complete schema authority for go-auth. Version 1 is a
// baseline: it creates the tables on a fresh database and records the version
// on a database that already has them, without touching existing data.
var migrationSteps = []migrate.Step{
	{
		Version:              1,
		Name:                 "baseline",
		Fingerprint:          "v0.1.21",
		AcceptedFingerprints: []string{"v0.1.19", "v0.1.20"},
		Up: func(db *gorm.DB) error {
			return migrate.Baseline(db,
				&Role{},
				&UserRole{},
				&APIKey{},
				&APIKeyRole{},
				&OnboardingAttempt{},
				&Session{},
				&SecurityAnswer{},
				&OAuthAccount{},
				&TelegramAccount{},
				&Impersonation{},
			)
		},
	},
}

// rateLimitSteps is separate because the consumer opts into the shared rate
// limit store; it must not be provisioned when the memory store is selected.
var rateLimitSteps = []migrate.Step{
	{
		Version:              1,
		Name:                 "baseline",
		Fingerprint:          "v0.1.21",
		AcceptedFingerprints: []string{"v0.1.19", "v0.1.20"},
		Up: func(db *gorm.DB) error {
			return migrate.Baseline(db, &RateLimitRecord{})
		},
	},
}

// MigrateRateLimitContext applies versioned rate-limit schema steps. Call only
// when the shared rate-limit store is enabled.
func MigrateRateLimitContext(ctx context.Context, db *gorm.DB) error {
	if db == nil {
		return goerror.Keyed(http.StatusInternalServerError, goerror.InternalError, nil)
	}
	return migrate.Run(ctx, db, "go-auth-ratelimit", rateLimitSteps)
}

// Migrate applies versioned go-auth schema steps. It is safe to call repeatedly
// and is the only migration entry point production should use.
func Migrate(db *gorm.DB) error {
	return MigrateContext(context.Background(), db)
}

// MigrateContext is Migrate with caller cancellation.
func MigrateContext(ctx context.Context, db *gorm.DB) error {
	if db == nil {
		return goerror.Keyed(http.StatusInternalServerError, goerror.InternalError, nil)
	}
	return migrate.Run(ctx, db, "go-auth", migrationSteps)
}
