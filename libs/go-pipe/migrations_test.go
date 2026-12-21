package gopipe

import (
	"context"
	"testing"
	"time"

	"github.com/glebarez/sqlite"
	migrate "github.com/nigussolomon/go-util/libs/go-migrate"
	"gorm.io/gorm"
)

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

func TestMigrateBaselineAndIdempotentRerun(t *testing.T) {
	db := openMigrationDB(t)
	if err := Migrate(db); err != nil {
		t.Fatal(err)
	}
	if err := Migrate(db); err != nil {
		t.Fatal(err)
	}
	for _, model := range []any{&pipeModel{}, &runModel{}, &Project{}, &pipeSecret{}, &identityMapRow{}, &quarantineRow{}, &migrate.Record{}} {
		if !db.Migrator().HasTable(model) {
			t.Fatalf("baseline did not create table for %T", model)
		}
	}
}

func TestMigrateAcceptsV0120ChecksumAndRejectsUnknown(t *testing.T) {
	db := openMigrationDB(t)
	if err := db.Migrator().CreateTable(&migrate.Record{}); err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&migrate.Record{
		Namespace: "go-pipe",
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
	rows, err := migrate.Applied(context.Background(), db, "go-pipe")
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
		Namespace: "go-pipe",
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
