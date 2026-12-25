package gobot

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	goerror "github.com/nigussolomon/go-util/libs/go-error"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const (
	statusPending    = "pending"
	statusProcessing = "processing"
	statusDone       = "done"
	statusFailed     = "failed"
	statusDiscarded  = "discarded"
)

// WorkItem is a durably queued update. Enqueue is idempotent by
// (BotID, UpdateID); duplicate deliveries never create a second item.
type WorkItem struct {
	ID       string
	BotID    string
	Channel  Channel
	UpdateID string
	Payload  []byte
	Attempts int
}

// QueueStatus is the bounded operational view of a bot's queue.
type QueueStatus struct {
	Pending    int64         `json:"pending"`
	Processing int64         `json:"processing"`
	Done       int64         `json:"done"`
	Failed     int64         `json:"failed"`
	Depth      int64         `json:"depth"`
	OldestAge  time.Duration `json:"oldestAgeNs"`
}

// UpdateItem is the redacted queue row shown to operators. Raw payloads are
// deliberately excluded: Telegram updates can contain personal data.
type UpdateItem struct {
	ID          string     `json:"id"`
	UpdateID    string     `json:"updateId"`
	Channel     Channel    `json:"channel"`
	Status      string     `json:"status"`
	Attempts    int        `json:"attempts"`
	LastError   string     `json:"lastError,omitempty"`
	AvailableAt time.Time  `json:"availableAt"`
	CreatedAt   time.Time  `json:"createdAt"`
	FinishedAt  *time.Time `json:"finishedAt,omitempty"`
}

// Queue is the durable update queue. Alternative backends must preserve
// idempotent enqueue and lease-based single ownership; they may not weaken
// deduplication.
type Queue interface {
	Enqueue(ctx context.Context, item WorkItem) (bool, error)
	Claim(ctx context.Context, limit int, lease time.Duration, workerID string) ([]WorkItem, error)
	Ack(ctx context.Context, id, owner string) error
	Requeue(ctx context.Context, id, owner string, delay time.Duration, attempts int, safeError string) error
	Fail(ctx context.Context, id, owner string, safeError string) error
	Status(ctx context.Context, botID string) (*QueueStatus, error)
	List(ctx context.Context, botID string, q UpdateQuery) ([]UpdateItem, int64, error)
	Retry(ctx context.Context, botID, updateID string) error
	Discard(ctx context.Context, botID, updateID string) error
	Purge(ctx context.Context, olderThan time.Duration) (int64, error)
}

type gormQueue struct {
	db *gorm.DB
}

// NewGORMQueue returns a durable Queue backed by the bot_updates table.
func NewGORMQueue(db *gorm.DB) Queue {
	return &gormQueue{db: db}
}

func (q *gormQueue) Enqueue(ctx context.Context, item WorkItem) (bool, error) {
	id := item.ID
	if id == "" {
		generated, err := randomID()
		if err != nil {
			return false, err
		}
		id = generated
	}
	now := time.Now().UTC()
	rec := updateRecord{
		ID:          id,
		BotID:       item.BotID,
		UpdateID:    item.UpdateID,
		Channel:     string(item.Channel),
		Payload:     cloneJSON(item.Payload),
		Status:      statusPending,
		AvailableAt: now,
		CreatedAt:   now,
	}
	res := q.db.WithContext(ctx).
		Clauses(clause.OnConflict{
			Columns:   []clause.Column{{Name: "bot_id"}, {Name: "update_id"}},
			DoNothing: true,
		}).
		Create(&rec)
	if res.Error != nil {
		return false, queueStoreError(res.Error)
	}
	return res.RowsAffected > 0, nil
}

func (q *gormQueue) Claim(ctx context.Context, limit int, lease time.Duration, workerID string) ([]WorkItem, error) {
	if limit <= 0 {
		limit = 1
	}
	now := time.Now().UTC()
	leaseUntil := now.Add(lease)
	var claimed []WorkItem
	err := q.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		// Reclaim leases abandoned by crashed workers.
		if tx.Dialector.Name() != "sqlite" {
			var expiredIDs []string
			if err := tx.Model(&updateRecord{}).
				Select("id").
				Where("status = ? AND lease_until IS NOT NULL AND lease_until <= ?", statusProcessing, now).
				Limit(256).
				Clauses(clause.Locking{Strength: "UPDATE", Options: "SKIP LOCKED"}).
				Pluck("id", &expiredIDs).Error; err != nil {
				return err
			}
			if len(expiredIDs) > 0 {
				if err := tx.Model(&updateRecord{}).
					Where("id IN ?", expiredIDs).
					Updates(map[string]any{"status": statusPending, "lease_owner": "", "lease_until": nil}).Error; err != nil {
					return err
				}
			}
		} else {
			if err := tx.Model(&updateRecord{}).
				Where("status = ? AND lease_until IS NOT NULL AND lease_until <= ?", statusProcessing, now).
				Updates(map[string]any{"status": statusPending, "lease_owner": "", "lease_until": nil}).Error; err != nil {
				return err
			}
		}
		var rows []updateRecord
		query := tx.Model(&updateRecord{}).
			Where("status = ? AND available_at <= ?", statusPending, now).
			Order("available_at ASC").Limit(limit)
		// SQLite is test-only and single-writer; FOR UPDATE is unavailable there.
		if tx.Dialector.Name() != "sqlite" {
			query = query.Clauses(clause.Locking{Strength: "UPDATE", Options: "SKIP LOCKED"})
		}
		if err := query.Find(&rows).Error; err != nil {
			return err
		}
		if len(rows) == 0 {
			return nil
		}
		ids := make([]string, len(rows))
		for i := range rows {
			ids[i] = rows[i].ID
		}
		if err := tx.Model(&updateRecord{}).
			Where("id IN ?", ids).
			Updates(map[string]any{
				"status":      statusProcessing,
				"lease_owner": workerID,
				"lease_until": &leaseUntil,
				"attempts":    gorm.Expr("attempts + 1"),
			}).Error; err != nil {
			return err
		}
		for i := range rows {
			claimed = append(claimed, WorkItem{
				ID:       rows[i].ID,
				BotID:    rows[i].BotID,
				Channel:  Channel(rows[i].Channel),
				UpdateID: rows[i].UpdateID,
				Payload:  cloneJSON(rows[i].Payload),
				Attempts: rows[i].Attempts + 1,
			})
		}
		return nil
	})
	if err != nil {
		return nil, queueStoreError(err)
	}
	return claimed, nil
}

func (q *gormQueue) Ack(ctx context.Context, id, owner string) error {
	now := time.Now().UTC()
	res := q.db.WithContext(ctx).Model(&updateRecord{}).
		Where("id = ? AND status = ? AND lease_owner = ?", id, statusProcessing, owner).
		Updates(map[string]any{
			"status": statusDone, "finished_at": now,
			"lease_owner": "", "lease_until": nil,
		})
	return queueRows(res.Error, res.RowsAffected)
}

func (q *gormQueue) Requeue(ctx context.Context, id, owner string, delay time.Duration, attempts int, safeError string) error {
	res := q.db.WithContext(ctx).Model(&updateRecord{}).
		Where("id = ? AND status = ? AND lease_owner = ?", id, statusProcessing, owner).
		Updates(map[string]any{
			"status": statusPending, "available_at": time.Now().UTC().Add(delay),
			"attempts": attempts, "last_error": safeError,
			"lease_owner": "", "lease_until": nil,
		})
	return queueRows(res.Error, res.RowsAffected)
}

func (q *gormQueue) Fail(ctx context.Context, id, owner string, safeError string) error {
	now := time.Now().UTC()
	res := q.db.WithContext(ctx).Model(&updateRecord{}).
		Where("id = ? AND status = ? AND lease_owner = ?", id, statusProcessing, owner).
		Updates(map[string]any{
			"status": statusFailed, "finished_at": now, "last_error": safeError,
			"lease_owner": "", "lease_until": nil,
		})
	return queueRows(res.Error, res.RowsAffected)
}

func (q *gormQueue) Status(ctx context.Context, botID string) (*QueueStatus, error) {
	var rows []struct {
		Status string
		Count  int64
	}
	if err := q.db.WithContext(ctx).Model(&updateRecord{}).
		Select("status, count(*) as count").Where("bot_id = ?", botID).
		Group("status").Scan(&rows).Error; err != nil {
		return nil, queueStoreError(err)
	}
	result := &QueueStatus{}
	for _, row := range rows {
		switch row.Status {
		case statusPending:
			result.Pending = row.Count
		case statusProcessing:
			result.Processing = row.Count
		case statusDone:
			result.Done = row.Count
		case statusFailed:
			result.Failed = row.Count
		}
	}
	result.Depth = result.Pending + result.Processing

	var oldest updateRecord
	err := q.db.WithContext(ctx).
		Where("bot_id = ? AND status IN ?", botID, []string{statusPending, statusProcessing}).
		Order("created_at ASC").Limit(1).First(&oldest).Error
	if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, queueStoreError(err)
	}
	if err == nil {
		result.OldestAge = time.Since(oldest.CreatedAt)
		if result.OldestAge < 0 {
			result.OldestAge = 0
		}
	}
	return result, nil
}

func (q *gormQueue) List(ctx context.Context, botID string, query UpdateQuery) ([]UpdateItem, int64, error) {
	limit, offset := normalizePage(query.Limit, query.Offset)
	tx := q.db.WithContext(ctx).Model(&updateRecord{}).Where("bot_id = ?", botID)
	if query.Status != "" {
		tx = tx.Where("status = ?", query.Status)
	}
	var total int64
	if err := tx.Count(&total).Error; err != nil {
		return nil, 0, queueStoreError(err)
	}
	var records []updateRecord
	if err := tx.Order("created_at DESC").Limit(limit).Offset(offset).Find(&records).Error; err != nil {
		return nil, 0, queueStoreError(err)
	}
	items := make([]UpdateItem, 0, len(records))
	for _, rec := range records {
		items = append(items, UpdateItem{
			ID: rec.ID, UpdateID: rec.UpdateID, Channel: Channel(rec.Channel),
			Status: rec.Status, Attempts: rec.Attempts, LastError: rec.LastError,
			AvailableAt: rec.AvailableAt, CreatedAt: rec.CreatedAt, FinishedAt: rec.FinishedAt,
		})
	}
	return items, total, nil
}

func (q *gormQueue) Retry(ctx context.Context, botID, updateID string) error {
	res := q.db.WithContext(ctx).Model(&updateRecord{}).
		Where("bot_id = ? AND update_id = ? AND status = ?", botID, updateID, statusFailed).
		Updates(map[string]any{
			"status": statusPending, "available_at": time.Now().UTC(),
			"attempts": 0, "last_error": "", "finished_at": nil,
			"lease_owner": "", "lease_until": nil,
		})
	if res.Error != nil {
		return queueStoreError(res.Error)
	}
	if res.RowsAffected == 0 {
		return q.transitionError(ctx, botID, updateID)
	}
	return nil
}

func (q *gormQueue) Discard(ctx context.Context, botID, updateID string) error {
	res := q.db.WithContext(ctx).Model(&updateRecord{}).
		Where("bot_id = ? AND update_id = ? AND status = ?", botID, updateID, statusFailed).
		Updates(map[string]any{
			"status": statusDiscarded, "last_error": "discarded by operator",
			"finished_at": time.Now().UTC(), "lease_owner": "", "lease_until": nil,
		})
	if res.Error != nil {
		return queueStoreError(res.Error)
	}
	if res.RowsAffected == 0 {
		return q.transitionError(ctx, botID, updateID)
	}
	return nil
}

func (q *gormQueue) Purge(ctx context.Context, olderThan time.Duration) (int64, error) {
	if olderThan < 0 {
		return 0, invalid("olderThan cannot be negative")
	}
	cutoff := time.Now().UTC().Add(-olderThan)
	res := q.db.WithContext(ctx).
		Where("status IN ? AND ((finished_at IS NOT NULL AND finished_at <= ?) OR (finished_at IS NULL AND created_at <= ?))",
			[]string{statusDone, statusFailed, statusDiscarded}, cutoff, cutoff).
		Delete(&updateRecord{})
	if res.Error != nil {
		return 0, queueStoreError(res.Error)
	}
	return res.RowsAffected, nil
}

func (q *gormQueue) transitionError(ctx context.Context, botID, updateID string) error {
	var count int64
	if err := q.db.WithContext(ctx).Model(&updateRecord{}).
		Where("bot_id = ? AND update_id = ?", botID, updateID).
		Count(&count).Error; err != nil {
		return queueStoreError(err)
	}
	if count == 0 {
		return goerror.Keyed(http.StatusNotFound, goerror.BotUpdateNotFound, nil)
	}
	return goerror.Keyed(http.StatusConflict, goerror.BotInvalidTransition, nil)
}

func isDuplicate(err error) bool {
	return err != nil && (strings.Contains(strings.ToLower(err.Error()), "unique") ||
		strings.Contains(strings.ToLower(err.Error()), "duplicate"))
}

func queueStoreError(err error) error {
	if err == nil {
		return nil
	}
	return goerror.Keyed(http.StatusServiceUnavailable, goerror.BotQueueUnavailable, nil)
}

func queueRows(err error, affected int64) error {
	if err != nil {
		return queueStoreError(err)
	}
	if affected == 0 {
		return goerror.Keyed(http.StatusConflict, goerror.BotInvalidTransition, nil)
	}
	return nil
}
