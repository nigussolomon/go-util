package gobot

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	goerror "github.com/nigussolomon/go-util/libs/go-error"
	"gorm.io/gorm"
)

// Store persists bot registrations. The default implementation is GORM-backed;
// a durable store is required in production, with no process-local fallback.
type Store interface {
	Create(ctx context.Context, bot *Bot, tokenCipher []byte, secretHash []byte) error
	Get(ctx context.Context, id string) (*Bot, error)
	GetByRoute(ctx context.Context, channel Channel, slug string) (*Bot, error)
	List(ctx context.Context, q BotQuery) ([]Bot, int64, error)
	Update(ctx context.Context, bot *Bot) error
	Delete(ctx context.Context, id string) error
	TokenCipherText(ctx context.Context, id string) ([]byte, error)
	SecretHash(ctx context.Context, id string) ([]byte, error)
	SetSecretHash(ctx context.Context, id string, hash []byte) error
}

type botRecord struct {
	ID          string `gorm:"primaryKey;size:32"`
	Channel     string `gorm:"size:32;not null;uniqueIndex:idx_bot_route"`
	Name        string `gorm:"size:200;not null"`
	Slug        string `gorm:"size:32;not null;uniqueIndex:idx_bot_route"`
	TokenCipher []byte
	SecretHash  []byte
	Metadata    json.RawMessage
	Enabled     bool
	CreatedAt   time.Time
	UpdatedAt   time.Time
}

func (botRecord) TableName() string { return "bots" }

// updateRecord defines the queue table created by Migrate. The queue
// implementation that uses it arrives in Phase 2; defining the schema here
// keeps DeleteBot cascades and migration ownership in one place.
type updateRecord struct {
	ID          string `gorm:"primaryKey;size:32"`
	BotID       string `gorm:"size:32;not null;uniqueIndex:idx_bot_update;index:idx_bot_updates_bot_status_created,priority:1"`
	UpdateID    string `gorm:"size:128;not null;uniqueIndex:idx_bot_update"`
	Channel     string `gorm:"size:32;not null"`
	Payload     json.RawMessage
	Status      string     `gorm:"size:32;not null;index:idx_bot_updates_status_available,priority:1;index:idx_bot_updates_status_lease,priority:1;index:idx_bot_updates_bot_status_created,priority:2"`
	Attempts    int        `gorm:"not null"`
	LeaseOwner  string     `gorm:"size:64"`
	LeaseUntil  *time.Time `gorm:"index:idx_bot_updates_status_lease,priority:2"`
	AvailableAt time.Time  `gorm:"index:idx_bot_updates_status_available,priority:2"`
	LastError   string     `gorm:"size:512"`
	CreatedAt   time.Time  `gorm:"index:idx_bot_updates_bot_status_created,priority:3"`
	FinishedAt  *time.Time
}

func (updateRecord) TableName() string { return "bot_updates" }

// Migrate creates and updates go-bot's tables. It is additive: no existing row
// is rewritten or deleted.
func Migrate(db *gorm.DB) error {
	if db == nil {
		return goerror.Keyed(http.StatusInternalServerError, goerror.InternalError, nil)
	}
	return db.AutoMigrate(&botRecord{}, &updateRecord{})
}

type gormStore struct {
	db *gorm.DB
}

// NewGORMStore returns a durable Store backed by db. Call Migrate first.
func NewGORMStore(db *gorm.DB) Store {
	return &gormStore{db: db}
}

func (s *gormStore) Create(ctx context.Context, bot *Bot, tokenCipher []byte, secretHash []byte) error {
	now := time.Now().UTC()
	rec := botRecord{
		ID:          bot.ID,
		Channel:     string(bot.Channel),
		Name:        bot.Name,
		Slug:        bot.Slug,
		TokenCipher: tokenCipher,
		SecretHash:  secretHash,
		Metadata:    cloneJSON(bot.Metadata),
		Enabled:     bot.Enabled,
		CreatedAt:   now,
		UpdatedAt:   now,
	}
	if err := s.db.WithContext(ctx).Create(&rec).Error; err != nil {
		if errors.Is(err, gorm.ErrDuplicatedKey) || isDuplicate(err) {
			return goerror.Keyed(http.StatusConflict, goerror.BotSlugConflict, nil)
		}
		return storeError(err)
	}
	bot.CreatedAt, bot.UpdatedAt = now, now
	return nil
}

func (s *gormStore) Get(ctx context.Context, id string) (*Bot, error) {
	var rec botRecord
	if err := s.db.WithContext(ctx).Where("id = ?", id).First(&rec).Error; err != nil {
		return nil, storeError(err)
	}
	return rec.toBot(), nil
}

func (s *gormStore) GetByRoute(ctx context.Context, channel Channel, slug string) (*Bot, error) {
	var rec botRecord
	if err := s.db.WithContext(ctx).
		Where("channel = ? AND slug = ?", string(channel), slug).
		First(&rec).Error; err != nil {
		return nil, storeError(err)
	}
	return rec.toBot(), nil
}

func (s *gormStore) List(ctx context.Context, q BotQuery) ([]Bot, int64, error) {
	limit, offset := normalizePage(q.Limit, q.Offset)
	tx := s.db.WithContext(ctx).Model(&botRecord{})
	if q.Channel != "" && ValidChannel(q.Channel) {
		tx = tx.Where("channel = ?", string(q.Channel))
	}
	if q.Enabled != nil {
		tx = tx.Where("enabled = ?", *q.Enabled)
	}
	var total int64
	if err := tx.Count(&total).Error; err != nil {
		return nil, 0, storeError(err)
	}
	var records []botRecord
	if err := tx.Order("created_at DESC").Limit(limit).Offset(offset).Find(&records).Error; err != nil {
		return nil, 0, storeError(err)
	}
	bots := make([]Bot, 0, len(records))
	for _, rec := range records {
		bots = append(bots, *rec.toBot())
	}
	return bots, total, nil
}

func (s *gormStore) Update(ctx context.Context, bot *Bot) error {
	now := time.Now().UTC()
	res := s.db.WithContext(ctx).Model(&botRecord{}).Where("id = ?", bot.ID).
		Updates(map[string]any{
			"name":       bot.Name,
			"metadata":   cloneJSON(bot.Metadata),
			"enabled":    bot.Enabled,
			"updated_at": now,
		})
	if res.Error != nil {
		return storeError(res.Error)
	}
	if res.RowsAffected == 0 {
		return notFound()
	}
	bot.UpdatedAt = now
	return nil
}

func (s *gormStore) Delete(ctx context.Context, id string) error {
	return s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("bot_id = ?", id).Delete(&updateRecord{}).Error; err != nil {
			return storeError(err)
		}
		res := tx.Delete(&botRecord{}, "id = ?", id)
		if res.Error != nil {
			return storeError(res.Error)
		}
		if res.RowsAffected == 0 {
			return notFound()
		}
		return nil
	})
}

func (s *gormStore) TokenCipherText(ctx context.Context, id string) ([]byte, error) {
	var rec botRecord
	if err := s.db.WithContext(ctx).Select("token_cipher").Where("id = ?", id).First(&rec).Error; err != nil {
		return nil, storeError(err)
	}
	return append([]byte(nil), rec.TokenCipher...), nil
}

func (s *gormStore) SecretHash(ctx context.Context, id string) ([]byte, error) {
	var rec botRecord
	if err := s.db.WithContext(ctx).Select("secret_hash").Where("id = ?", id).First(&rec).Error; err != nil {
		return nil, storeError(err)
	}
	return append([]byte(nil), rec.SecretHash...), nil
}

func (s *gormStore) SetSecretHash(ctx context.Context, id string, hash []byte) error {
	res := s.db.WithContext(ctx).Model(&botRecord{}).Where("id = ?", id).
		Updates(map[string]any{"secret_hash": hash, "updated_at": time.Now().UTC()})
	if res.Error != nil {
		return storeError(res.Error)
	}
	if res.RowsAffected == 0 {
		return notFound()
	}
	return nil
}

func (r *botRecord) toBot() *Bot {
	return &Bot{
		ID:        r.ID,
		Channel:   Channel(r.Channel),
		Name:      r.Name,
		Slug:      r.Slug,
		Metadata:  cloneJSON(r.Metadata),
		Enabled:   r.Enabled,
		CreatedAt: r.CreatedAt,
		UpdatedAt: r.UpdatedAt,
	}
}

func cloneJSON(raw json.RawMessage) json.RawMessage {
	if len(raw) == 0 {
		return nil
	}
	return append(json.RawMessage(nil), raw...)
}

func normalizePage(limit, offset int) (int, int) {
	if limit <= 0 {
		limit = 50
	}
	if limit > 200 {
		limit = 200
	}
	if offset < 0 {
		offset = 0
	}
	return limit, offset
}

func notFound() error {
	return goerror.Keyed(http.StatusNotFound, goerror.NotFound, nil)
}

func storeError(err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return notFound()
	}
	if errors.Is(err, gorm.ErrDuplicatedKey) || strings.Contains(strings.ToLower(err.Error()), "unique") {
		return goerror.Keyed(http.StatusConflict, goerror.DBDuplicateEntry, nil)
	}
	return goerror.Keyed(http.StatusInternalServerError, goerror.DBQueryFailed, nil)
}
