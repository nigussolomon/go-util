package goauth

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"strings"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const (
	// maxRateLimitKeyBytes bounds work done on keys returned by custom
	// KeyGenerator functions before they are hashed.
	maxRateLimitKeyBytes = 4096
	defaultCleanupBatch  = 500
)

// RateLimitRecord is the default durable storage model for shared rate-limit
// counters. Keys are stored as SHA-256 digests; raw IPs and identifiers never
// reach the table.
type RateLimitRecord struct {
	KeyHash   string    `gorm:"primaryKey;size:64"`
	Counter   int64     `gorm:"column:counter;not null"`
	ExpiresAt time.Time `gorm:"index"`
	CreatedAt time.Time
	UpdatedAt time.Time
}

// TableName keeps the table stable across consumers and migrations.
func (RateLimitRecord) TableName() string { return "auth_rate_limit_counters" }

// MigrateRateLimit is a development-only convenience that creates the default
// shared-counter table with AutoMigrate. Production must use Migrate, which
// includes this table in the versioned baseline step.
func MigrateRateLimit(db *gorm.DB) error {
	if db == nil {
		return errors.New("goauth: DB is required")
	}
	return db.AutoMigrate(&RateLimitRecord{})
}

// GORMRateLimitStore is a shared RateLimitStore backed by the application's
// GORM database. It works across replicas that use the same database and adds
// no dependency beyond GORM, which go-auth already requires. The counter is a
// fixed window, matching the in-memory default; it does not claim strict
// sliding-window behavior.
type GORMRateLimitStore struct {
	DB  *gorm.DB
	Now func() time.Time
}

func (s GORMRateLimitStore) now() time.Time {
	if s.Now != nil {
		return s.Now().UTC()
	}
	return time.Now().UTC()
}

// Allow atomically increments the fixed-window counter for key and reports
// whether it is within limit. The upsert reads the resulting count back with
// RETURNING so concurrent callers cannot both observe the same value.
func (s GORMRateLimitStore) Allow(ctx context.Context, key string, limit int, ttl time.Duration) (bool, error) {
	if limit <= 0 || ttl <= 0 {
		return true, nil
	}
	if s.DB == nil {
		return false, errors.New("goauth: GORMRateLimitStore.DB is required")
	}
	key = strings.TrimSpace(key)
	if key == "" {
		return false, errors.New("goauth: rate limit key must not be empty")
	}
	if len(key) > maxRateLimitKeyBytes {
		key = key[:maxRateLimitKeyBytes]
	}
	digest := sha256.Sum256([]byte(key))
	keyHash := hex.EncodeToString(digest[:])
	now := s.now()
	expiresAt := now.Add(ttl)
	record := RateLimitRecord{
		KeyHash:   keyHash,
		Counter:   1,
		ExpiresAt: expiresAt,
		CreatedAt: now,
		UpdatedAt: now,
	}
	// PostgreSQL treats unqualified column names in DO UPDATE expressions as
	// ambiguous with the EXCLUDED row, so qualify them with the table name.
	table := RateLimitRecord{}.TableName()
	expired := clause.Column{Table: table, Name: "expires_at"}
	counter := clause.Column{Table: table, Name: "counter"}
	err := s.DB.WithContext(ctx).Clauses(
		clause.OnConflict{
			Columns: []clause.Column{{Name: "key_hash"}},
			DoUpdates: clause.Assignments(map[string]any{
				"counter":    gorm.Expr("CASE WHEN ? <= ? THEN 1 ELSE ? + 1 END", expired, now, counter),
				"expires_at": gorm.Expr("CASE WHEN ? <= ? THEN ? ELSE ? END", expired, now, expiresAt, expired),
				"updated_at": now,
			}),
		},
		clause.Returning{},
	).Create(&record).Error
	if err != nil {
		return false, err
	}
	return record.Counter <= int64(limit), nil
}

// CleanupExpiredRateLimits deletes up to batchSize expired counters and
// returns the number removed. It selects keys first so the delete is safe on
// both PostgreSQL and SQLite (which do not share DELETE ... LIMIT syntax).
func CleanupExpiredRateLimits(ctx context.Context, db *gorm.DB, batchSize int) (int64, error) {
	if db == nil {
		return 0, errors.New("goauth: DB is required")
	}
	if batchSize <= 0 {
		batchSize = defaultCleanupBatch
	}
	now := time.Now().UTC()
	var hashes []string
	if err := db.WithContext(ctx).Model(&RateLimitRecord{}).
		Where("expires_at <= ?", now).
		Limit(batchSize).
		Pluck("key_hash", &hashes).Error; err != nil {
		return 0, err
	}
	if len(hashes) == 0 {
		return 0, nil
	}
	result := db.WithContext(ctx).
		Where("key_hash IN ?", hashes).
		Where("expires_at <= ?", now).
		Delete(&RateLimitRecord{})
	return result.RowsAffected, result.Error
}
