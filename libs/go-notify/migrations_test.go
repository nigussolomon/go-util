package go_notify

import (
	"context"
	"testing"
	"time"

	"github.com/glebarez/sqlite"
	migrate "github.com/nigussolomon/go-util/libs/go-migrate"
	"gorm.io/gorm"
)

func migrationTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	// In-memory SQLite is per connection; migrations and assertions must share
	// the same connection.
	sqlDB.SetMaxOpenConns(1)
	return db
}

func TestMigrateBaselineCreatesAllTablesOnFreshDB(t *testing.T) {
	db := migrationTestDB(t)
	if err := Migrate(db); err != nil {
		t.Fatalf("Migrate: %v", err)
	}
	migrator := db.Migrator()
	for _, table := range []string{"device_tokens", "notifications", "schema_migrations"} {
		if !migrator.HasTable(table) {
			t.Errorf("expected table %q to be created by the baseline", table)
		}
	}
}

func TestMigrateBaselineIsNoOpOnExistingTables(t *testing.T) {
	db := migrationTestDB(t)
	if err := db.AutoMigrate(&DeviceToken{}, &Notification{}); err != nil {
		t.Fatalf("AutoMigrate: %v", err)
	}

	token := DeviceToken{ID: "tok-1", UserID: "user-1", Token: "reg-1", Platform: "web"}
	if err := db.Create(&token).Error; err != nil {
		t.Fatalf("seed device token: %v", err)
	}
	notification := Notification{ID: "notif-1", Channel: "push", Provider: "fcm", Status: "sent", EventID: "evt-1"}
	if err := db.Create(&notification).Error; err != nil {
		t.Fatalf("seed notification: %v", err)
	}

	if err := Migrate(db); err != nil {
		t.Fatalf("Migrate: %v", err)
	}

	var gotToken DeviceToken
	if err := db.Where("id = ?", "tok-1").First(&gotToken).Error; err != nil {
		t.Fatalf("read device token after Migrate: %v", err)
	}
	if gotToken.Token != "reg-1" || gotToken.UserID != "user-1" {
		t.Fatalf("device token data changed: %+v", gotToken)
	}

	var gotNotification Notification
	if err := db.Where("id = ?", "notif-1").First(&gotNotification).Error; err != nil {
		t.Fatalf("read notification after Migrate: %v", err)
	}
	if gotNotification.EventID != "evt-1" || gotNotification.Status != "sent" {
		t.Fatalf("notification data changed: %+v", gotNotification)
	}
}

func TestMigrateDoesNotRerunAppliedStep(t *testing.T) {
	db := migrationTestDB(t)
	if err := Migrate(db); err != nil {
		t.Fatalf("first Migrate: %v", err)
	}

	originalUp := migrationSteps[0].Up
	defer func() { migrationSteps[0].Up = originalUp }()
	calls := 0
	migrationSteps[0].Up = func(tx *gorm.DB) error {
		calls++
		return originalUp(tx)
	}

	if err := Migrate(db); err != nil {
		t.Fatalf("second Migrate: %v", err)
	}
	if calls != 0 {
		t.Fatalf("expected Up not to run again on a second Migrate, got %d calls", calls)
	}
}

func TestMigrationApplied(t *testing.T) {
	db := migrationTestDB(t)
	ctx := context.Background()

	rows, err := migrate.Applied(ctx, db, "go-notify")
	if err != nil {
		t.Fatalf("Applied before Migrate: %v", err)
	}
	if len(rows) != 0 {
		t.Fatalf("expected no applied migrations before Migrate, got %d", len(rows))
	}

	if err := Migrate(db); err != nil {
		t.Fatalf("Migrate: %v", err)
	}

	rows, err = migrate.Applied(ctx, db, "go-notify")
	if err != nil {
		t.Fatalf("Applied after Migrate: %v", err)
	}
	if len(rows) != 1 {
		t.Fatalf("expected exactly one applied migration, got %d", len(rows))
	}
	if rows[0].Version != 1 || rows[0].Name != "baseline" {
		t.Fatalf("unexpected applied migration: %+v", rows[0])
	}
}

func TestMigrateAcceptsV0120ChecksumAndRejectsUnknown(t *testing.T) {
	db := migrationTestDB(t)
	if err := db.Migrator().CreateTable(&migrate.Record{}); err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&migrate.Record{
		Namespace: "go-notify",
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
	rows, err := migrate.Applied(context.Background(), db, "go-notify")
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 || rows[0].Checksum != "d909ea46" {
		t.Fatalf("existing row modified: %+v", rows)
	}

	dbBad := migrationTestDB(t)
	if err := dbBad.Migrator().CreateTable(&migrate.Record{}); err != nil {
		t.Fatal(err)
	}
	if err := dbBad.Create(&migrate.Record{
		Namespace: "go-notify",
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
