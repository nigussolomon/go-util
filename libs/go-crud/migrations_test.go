package gocrud

import (
	"context"
	"testing"
	"time"

	"github.com/glebarez/sqlite"
	migrate "github.com/nigussolomon/go-util/libs/go-migrate"
	"gorm.io/gorm"
)

// baselineModels is the set of go-crud-owned tables the baseline step must
// create. Keep in sync with migrationSteps in migrations.go.
var baselineModels = []any{
	&AuditLog{},
	&ApprovalStatus{},
	&ApprovalModificationHistory{},
	&IdempotencyRecord{},
}

func openMigrationDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	sqlDB.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = sqlDB.Close() })
	return db
}

func TestMigrateBaselineCreatesAllTables(t *testing.T) {
	db := openMigrationDB(t)
	for _, model := range baselineModels {
		if db.Migrator().HasTable(model) {
			t.Fatalf("table %T unexpectedly exists on a fresh database", model)
		}
	}

	if err := Migrate(db); err != nil {
		t.Fatal(err)
	}
	for _, model := range baselineModels {
		if !db.Migrator().HasTable(model) {
			t.Fatalf("baseline did not create table %T", model)
		}
	}
	if !db.Migrator().HasTable(&migrate.Record{}) {
		t.Fatal("baseline did not create the migration tracking table")
	}
}

func TestMigrateBaselineOnExistingSchemaPreservesData(t *testing.T) {
	db := openMigrationDB(t)
	if err := db.AutoMigrate(baselineModels...); err != nil {
		t.Fatal(err)
	}
	existing := ApprovalStatus{Entity: "post", EntityID: "1", Status: "draft"}
	if err := db.Create(&existing).Error; err != nil {
		t.Fatal(err)
	}

	if err := Migrate(db); err != nil {
		t.Fatal(err)
	}

	var count int64
	if err := db.Model(&ApprovalStatus{}).Count(&count).Error; err != nil {
		t.Fatal(err)
	}
	if count != 1 {
		t.Fatalf("baseline changed existing data: approval count = %d, want 1", count)
	}
}

func TestMigrateSecondRunDoesNotReRunUp(t *testing.T) {
	db := openMigrationDB(t)
	calls := 0
	steps := []migrate.Step{{
		Version:     1,
		Name:        "baseline",
		Fingerprint: "v0.1.20",
		Up: func(tx *gorm.DB) error {
			calls++
			return migrate.Baseline(tx, baselineModels...)
		},
	}}
	if err := migrate.Run(context.Background(), db, "go-crud-test", steps); err != nil {
		t.Fatal(err)
	}
	if err := migrate.Run(context.Background(), db, "go-crud-test", steps); err != nil {
		t.Fatal(err)
	}
	if calls != 1 {
		t.Fatalf("Up ran %d times, want 1", calls)
	}
}

func TestMigrateAppliedReportsBaseline(t *testing.T) {
	db := openMigrationDB(t)
	if err := Migrate(db); err != nil {
		t.Fatal(err)
	}
	rows, err := migrate.Applied(context.Background(), db, "go-crud")
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 {
		t.Fatalf("applied rows = %+v, want exactly one", rows)
	}
	if rows[0].Version != 1 || rows[0].Name != "baseline" {
		t.Fatalf("applied row = %+v, want version 1 baseline", rows[0])
	}
}

func TestMigrateAcceptsV0120ChecksumAndRejectsUnknown(t *testing.T) {
	db := openMigrationDB(t)
	if err := db.Migrator().CreateTable(&migrate.Record{}); err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&migrate.Record{
		Namespace: "go-crud",
		Version:   1,
		Name:      "baseline",
		Checksum:  "d909ea46",
		AppliedAt: time.Now().UTC(),
	}).Error; err != nil {
		t.Fatal(err)
	}
	if err := Migrate(db); err != nil {
		t.Fatalf("Migrate on v0.1.20 checksum: %v", err)
	}
	if err := Migrate(db); err != nil {
		t.Fatalf("second Migrate on v0.1.20 checksum: %v", err)
	}
	rows, err := migrate.Applied(context.Background(), db, "go-crud")
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 || rows[0].Checksum != "d909ea46" {
		t.Fatalf("existing row modified: %+v", rows)
	}

	dbBad := openMigrationDB(t)
	if err := dbBad.Migrator().CreateTable(&migrate.Record{}); err != nil {
		t.Fatal(err)
	}
	if err := dbBad.Create(&migrate.Record{
		Namespace: "go-crud",
		Version:   1,
		Name:      "baseline",
		Checksum:  "deadbeef",
		AppliedAt: time.Now().UTC(),
	}).Error; err != nil {
		t.Fatal(err)
	}
	if err := Migrate(dbBad); err == nil {
		t.Fatal("expected unknown checksum to fail closed")
	}
}
