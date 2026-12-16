package gofile

import (
	"context"
	"errors"
	"time"

	"gorm.io/gorm"
)

// CleanupResult reports one bounded cleanup pass.
type CleanupResult struct {
	SessionsDeleted int64
	ObjectsDeleted  int64
	Errors          int64
}

// CleanupAbandonedUploads reclaims pending or stalled sessions older than ttl.
// It deletes the stored object before the metadata row and leaves the row in
// place when deletion fails, so a transient storage error is retried on a later
// pass. Both the candidate scan and the object deletion are bounded and honor
// context cancellation. Object keys and user IDs are not logged.
func CleanupAbandonedUploads(ctx context.Context, db *gorm.DB, store ObjectStore, ttl time.Duration, batchSize int) (CleanupResult, error) {
	var result CleanupResult
	if db == nil {
		return result, errors.New("gofile: DB is required")
	}
	if store == nil {
		return result, errors.New("gofile: ObjectStore is required")
	}
	if ttl <= 0 {
		ttl = 24 * time.Hour
	}
	if batchSize <= 0 {
		batchSize = 100
	}

	var sessions []File
	err := db.WithContext(ctx).
		Where("status IN ? AND updated_at < ?", []string{StatusPending, StatusCompleting}, time.Now().UTC().Add(-ttl)).
		Limit(batchSize).
		Find(&sessions).Error
	if err != nil {
		return result, err
	}

	for _, session := range sessions {
		exists, _, err := store.ObjectInfo(ctx, session.Key)
		if err != nil {
			result.Errors++
			continue
		}
		if exists {
			if err := store.DeleteObject(ctx, session.Key); err != nil {
				result.Errors++
				continue
			}
			result.ObjectsDeleted++
		}
		deleted := db.WithContext(ctx).
			Where("id = ? AND status IN ?", session.ID, []string{StatusPending, StatusCompleting}).
			Delete(&File{})
		if deleted.Error != nil {
			result.Errors++
			continue
		}
		if deleted.RowsAffected == 1 {
			result.SessionsDeleted++
		}
	}
	return result, nil
}
