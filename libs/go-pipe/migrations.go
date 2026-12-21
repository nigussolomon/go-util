package gopipe

import (
	"context"

	migrate "github.com/nigussolomon/go-util/libs/go-migrate"
	"gorm.io/gorm"
)

// migrationSteps is the schema authority for go-pipe's durable control plane.
// Per-pipe landing tables are data-plane artifacts created at runtime from a
// pipe definition; they are deliberately not part of this list.
var migrationSteps = []migrate.Step{
	{
		Version:              1,
		Name:                 "baseline",
		Fingerprint:          "v0.1.21",
		AcceptedFingerprints: []string{"v0.1.19", "v0.1.20"},
		Up: func(db *gorm.DB) error {
			return migrate.Baseline(db,
				&pipeModel{}, &runModel{}, &Project{},
				&pipeSecret{}, &identityMapRow{}, &quarantineRow{},
			)
		},
	},
}

// Migrate applies versioned go-pipe schema steps. It is safe to call repeatedly.
func Migrate(db *gorm.DB) error { return MigrateContext(context.Background(), db) }

// MigrateContext is Migrate with caller cancellation.
func MigrateContext(ctx context.Context, db *gorm.DB) error {
	return migrate.Run(ctx, db, "go-pipe", migrationSteps)
}

// AutoMigrate is a development convenience for additive schema changes only.
// Production must use Migrate; new columns require a versioned step.
func AutoMigrate(db *gorm.DB) error {
	return db.AutoMigrate(&pipeModel{}, &runModel{}, &Project{},
		&pipeSecret{}, &identityMapRow{}, &quarantineRow{})
}
