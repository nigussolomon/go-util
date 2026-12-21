package gocrud

import (
	"context"
	"net/http"

	goerror "github.com/nigussolomon/go-util/libs/go-error"
	migrate "github.com/nigussolomon/go-util/libs/go-migrate"
	"gorm.io/gorm"
)

// migrationSteps is the complete schema authority for go-crud. Version 1 is a
// baseline: it creates the library-owned tables on a fresh database and records
// the version on a database that already has them, without touching existing
// data.
var migrationSteps = []migrate.Step{
	{
		Version:              1,
		Name:                 "baseline",
		Fingerprint:          "v0.1.21",
		AcceptedFingerprints: []string{"v0.1.19", "v0.1.20"},
		Up: func(db *gorm.DB) error {
			return migrate.Baseline(db, &AuditLog{}, &ApprovalStatus{}, &ApprovalModificationHistory{}, &IdempotencyRecord{})
		},
	},
}

// Migrate applies versioned go-crud schema steps. It is safe to call repeatedly
// and is the only migration entry point production should use.
func Migrate(db *gorm.DB) error {
	return MigrateContext(context.Background(), db)
}

// MigrateContext is Migrate with caller cancellation.
func MigrateContext(ctx context.Context, db *gorm.DB) error {
	if db == nil {
		return goerror.Keyed(http.StatusInternalServerError, goerror.InternalError, nil)
	}
	return migrate.Run(ctx, db, "go-crud", migrationSteps)
}

// AutoMigrate is a development convenience for additive schema changes only.
// Production must use Migrate; new columns require a versioned step.
func AutoMigrate(db *gorm.DB) error {
	if db == nil {
		return goerror.Keyed(http.StatusInternalServerError, goerror.InternalError, nil)
	}
	return db.AutoMigrate(&AuditLog{}, &ApprovalStatus{}, &ApprovalModificationHistory{}, &IdempotencyRecord{})
}
