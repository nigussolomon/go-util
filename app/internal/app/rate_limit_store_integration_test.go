package app

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"testing"
	"time"

	goauth "github.com/nigussolomon/go-util/libs/go-auth"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

// TestGORMRateLimitStorePostgres verifies the atomic upsert and RETURNING path
// against the production database. The in-process library tests cover SQLite;
// this test is gated on the E2E database and is run by the e2e CI workflow.
func TestGORMRateLimitStorePostgres(t *testing.T) {
	dsn := os.Getenv("E2E_DB_DSN")
	if dsn == "" {
		t.Skip("E2E_DB_DSN is not set")
	}
	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := goauth.MigrateRateLimit(db); err != nil {
		t.Fatal(err)
	}

	key := fmt.Sprintf("e2e:rate-limit:%d", time.Now().UnixNano())
	digest := sha256.Sum256([]byte(key))
	keyHash := hex.EncodeToString(digest[:])
	t.Cleanup(func() {
		_ = db.Where("key_hash = ?", keyHash).Delete(&goauth.RateLimitRecord{}).Error
	})

	store := goauth.GORMRateLimitStore{DB: db}
	ctx := context.Background()
	for attempt := 1; attempt <= 3; attempt++ {
		allowed, err := store.Allow(ctx, key, 3, time.Minute)
		if err != nil || !allowed {
			t.Fatalf("attempt %d: allowed=%v err=%v", attempt, allowed, err)
		}
	}
	allowed, err := store.Allow(ctx, key, 3, time.Minute)
	if err != nil || allowed {
		t.Fatalf("attempt 4 must be denied: allowed=%v err=%v", allowed, err)
	}

	var row goauth.RateLimitRecord
	if err := db.Where("key_hash = ?", keyHash).First(&row).Error; err != nil {
		t.Fatal(err)
	}
	if row.Counter != 4 {
		t.Fatalf("counter = %d, want 4; RETURNING did not map the updated count", row.Counter)
	}
}
