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
// Each candidate is atomically claimed into StatusDeleting before deleting the
// stored object so a concurrent ConfirmUpload can never confirm an object that
// is being removed. If object inspection or deletion fails, the row is
// restored to its prior state so a later pass can retry. Both the candidate
// scan and the object deletion are bounded and honor context cancellation.
// Object keys and user IDs are not logged.
func CleanupAbandonedUploads(ctx context.Context, db *gorm.DB, store ObjectStore, ttl time.Duration, batchSize int) (CleanupResult, error) {
	var result CleanupResult
	if db == nil {
		return result, errors.New("gofile: DB is required")
	}
	if store == nil {
		return result, errors.New("gofile: ObjectStore is required")
	}
	if err := ctx.Err(); err != nil {
		return result, err
	}
	if ttl <= 0 {
		ttl = 24 * time.Hour
	}
	if batchSize <= 0 {
		batchSize = 100
	}

	cutoff := time.Now().UTC().Add(-ttl)
	var sessions []File
	err := db.WithContext(ctx).
		Where("status IN ? AND updated_at < ?", []string{StatusPending, StatusCompleting, StatusDeleting}, cutoff).
		Order("updated_at ASC").
		Limit(batchSize).
		Find(&sessions).Error
	if err != nil {
		return result, err
	}

	for _, session := range sessions {
		if err := ctx.Err(); err != nil {
			return result, err
		}
		claim := db.WithContext(ctx).Model(&File{}).
			Where("id = ? AND status = ? AND updated_at < ?", session.ID, session.Status, cutoff).
			Updates(map[string]any{"status": StatusDeleting, "updated_at": time.Now().UTC()})
		if claim.Error != nil {
			result.Errors++
			continue
		}
		if claim.RowsAffected != 1 {
			continue
		}
		restore := func() {
			restoreCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
			defer cancel()
			_ = db.WithContext(restoreCtx).Model(&File{}).
				Where("id = ? AND status = ?", session.ID, StatusDeleting).
				Updates(map[string]any{"status": session.Status, "updated_at": session.UpdatedAt}).Error
		}

		exists, _, err := store.ObjectInfo(ctx, session.Key)
		if err != nil {
			restore()
			result.Errors++
			continue
		}
		if exists {
			if err := store.DeleteObject(ctx, session.Key); err != nil {
				restore()
				result.Errors++
				continue
			}
			result.ObjectsDeleted++
		}
		deleted := db.WithContext(ctx).
			Where("id = ? AND status = ?", session.ID, StatusDeleting).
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
