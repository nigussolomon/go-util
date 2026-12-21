package config

import (
	"context"

	migrate "github.com/nigussolomon/go-util/libs/go-migrate"
	"gorm.io/gorm"

	"github.com/nigussolomon/go-util-demo/internal/model"
)

// appSteps is the schema authority for the application's own tables. Library
// tables are owned by their respective libraries and migrated separately.
//
// Do not change Fingerprint on an already-published step when upgrading
// go-util libraries or regenerating the project; publish a new Version step
// for subsequent schema changes.
var appSteps = []migrate.Step{
	{
		Version:              1,
		Name:                 "baseline",
		Fingerprint:          "v0.1.21",
		AcceptedFingerprints: []string{"v0.1.19", "v0.1.20"},
		Up: func(db *gorm.DB) error {
			models := []any{&model.User{}}
			models = append(models, &model.Post{})
			if err := migrate.Baseline(db, models...); err != nil {
				return err
			}
			return baselineGeneratedModules(db)
		},
	},
}

// MigrateApp applies versioned application schema steps.
func MigrateApp(ctx context.Context, db *gorm.DB) error {
	return migrate.Run(ctx, db, "go-util-demo", appSteps)
}
