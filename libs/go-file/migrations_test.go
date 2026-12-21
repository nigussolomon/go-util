package gofile

import (
	"context"
	"testing"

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

func TestMigrateBaselineCreatesTablesOnFreshDB(t *testing.T) {
	db := openMigrationDB(t)
	if err := Migrate(db); err != nil {
		t.Fatal(err)
	}
	if !db.Migrator().HasTable(&File{}) {
		t.Fatal("baseline did not create the files table")
	}
	if !db.Migrator().HasTable(&Attachment{}) {
		t.Fatal("baseline did not create the attachments table")
	}
}

func TestMigrateBaselineOnExistingTablesPreservesData(t *testing.T) {
	db := openMigrationDB(t)
	if err := db.AutoMigrate(&File{}, &Attachment{}); err != nil {
		t.Fatal(err)
	}
	file := File{
		ID:           "file-1",
		OriginalName: "photo.jpg",
		StoredName:   "stored.jpg",
		Bucket:       "bucket",
		Key:          "uploads/stored.jpg",
	}
	if err := db.Create(&file).Error; err != nil {
		t.Fatal(err)
	}
	if err := Migrate(db); err != nil {
		t.Fatal(err)
	}
	var count int64
	if err := db.Model(&File{}).Count(&count).Error; err != nil {
		t.Fatal(err)
	}
	if count != 1 {
		t.Fatalf("baseline changed existing data: count = %d", count)
	}
	var got File
	if err := db.First(&got, "id = ?", file.ID).Error; err != nil {
		t.Fatal(err)
	}
	if got.OriginalName != file.OriginalName {
		t.Fatalf("existing row changed: got %q, want %q", got.OriginalName, file.OriginalName)
	}
}

func TestMigrateDoesNotRerunAppliedBaseline(t *testing.T) {
	db := openMigrationDB(t)
	steps := append([]migrate.Step(nil), migrationSteps...)
	calls := 0
	steps[0].Up = func(tx *gorm.DB) error {
		calls++
		return migrationSteps[0].Up(tx)
	}
	ctx := context.Background()
	if err := migrate.Run(ctx, db, "go-file", steps); err != nil {
		t.Fatal(err)
	}
	if calls != 1 {
		t.Fatalf("first run Up calls = %d, want 1", calls)
	}
	if err := migrate.Run(ctx, db, "go-file", steps); err != nil {
		t.Fatal(err)
	}
	if calls != 1 {
		t.Fatalf("second run re-ran Up: calls = %d, want 1", calls)
	}
}

func TestAppliedReturnsBaselineVersion(t *testing.T) {
	db := openMigrationDB(t)
	if err := Migrate(db); err != nil {
		t.Fatal(err)
	}
	rows, err := migrate.Applied(context.Background(), db, "go-file")
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 {
		t.Fatalf("applied rows = %+v, want 1 row", rows)
	}
	if rows[0].Version != 1 || rows[0].Name != "baseline" || rows[0].Namespace != "go-file" {
		t.Fatalf("applied row = %+v, want version 1 baseline in go-file namespace", rows[0])
	}
}
