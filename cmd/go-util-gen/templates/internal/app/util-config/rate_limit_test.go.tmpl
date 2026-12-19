package utilconfig

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	goauth "github.com/nigussolomon/go-util/libs/go-auth"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func TestRateLimitCleanupJobReclaimsExpiredRows(t *testing.T) {
	dsn := "file:" + filepath.Join(t.TempDir(), "cleanup.db") + "?_pragma=busy_timeout(5000)"
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := goauth.MigrateRateLimit(db); err != nil {
		t.Fatal(err)
	}
	past := time.Now().UTC().Add(-time.Hour)
	store := goauth.GORMRateLimitStore{DB: db, Now: func() time.Time { return past }}
	if _, err := store.Allow(context.Background(), "expired:key", 1, time.Minute); err != nil {
		t.Fatal(err)
	}

	job := StartRateLimitCleanup(db, 10*time.Millisecond, 10, nil)
	defer func() { _ = job.Close() }()

	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		var count int64
		if err := db.Model(&goauth.RateLimitRecord{}).Count(&count).Error; err != nil {
			t.Fatal(err)
		}
		if count == 0 {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("cleanup job did not reclaim the expired row")
}
