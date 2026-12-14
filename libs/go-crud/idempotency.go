package gocrud

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	goerror "github.com/nigussolomon/go-util/libs/go-error"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const (
	IdempotencyKeyHeader = "Idempotency-Key"

	idempotencyPending   = "pending"
	idempotencyCompleted = "completed"
)

// IdempotencyOptions configures idempotency for supported CRUD mutations.
// It is disabled when Store is nil. Required rejects requests without a key.
type IdempotencyOptions struct {
	Required         bool
	TTL              time.Duration
	PendingTTL       time.Duration
	MaxResponseBytes int
	Store            IdempotencyStore
}

// IdempotencyRequest is the durable identity of one mutation attempt.
type IdempotencyRequest struct {
	Scope          string
	Key            string
	RequestHash    string
	CreatedAt      time.Time
	ExpiresAt      time.Time
	LeaseExpiresAt time.Time
}

// IdempotencyReservation identifies a newly reserved mutation.
type IdempotencyReservation struct {
	Scope string
	Key   string
	Hash  string
}

// IdempotencyDecisionKind describes the result of reserving a key.
type IdempotencyDecisionKind string

const (
	IdempotencyNew        IdempotencyDecisionKind = "new"
	IdempotencyReplay     IdempotencyDecisionKind = "replay"
	IdempotencyConflict   IdempotencyDecisionKind = "conflict"
	IdempotencyInProgress IdempotencyDecisionKind = "in_progress"
)

// IdempotencyDecision is returned by a store before a mutation executes.
type IdempotencyDecision struct {
	Kind        IdempotencyDecisionKind
	Reservation IdempotencyReservation
	StatusCode  int
	Response    json.RawMessage
}

func idempotencyRequestReservation(request IdempotencyRequest) IdempotencyReservation {
	return IdempotencyReservation{
		Scope: request.Scope,
		Key:   request.Key,
		Hash:  request.RequestHash,
	}
}

// IdempotencyStore persists reservations and completed safe results. The DB
// argument is the active transaction, allowing reservation, mutation, and
// completion to commit atomically.
type IdempotencyStore interface {
	Begin(*gorm.DB, IdempotencyRequest) (IdempotencyDecision, error)
	Complete(*gorm.DB, IdempotencyReservation, int, []byte) error
}

// IdempotencyRecord is the default GORM storage model. Applications may use a
// different store when the table is provisioned by their migration system.
type IdempotencyRecord struct {
	Scope          string `gorm:"primaryKey;size:512"`
	Key            string `gorm:"primaryKey;size:128"`
	RequestHash    string `gorm:"size:64;not null"`
	Status         string `gorm:"size:32;not null;index"`
	ResponseStatus int    `gorm:"not null"`
	ResponseBody   []byte
	CreatedAt      time.Time `gorm:"index"`
	ExpiresAt      time.Time `gorm:"index"`
	LeaseExpiresAt *time.Time
	CompletedAt    *time.Time
}

// TableName keeps the table name stable across consumers and migrations.
func (IdempotencyRecord) TableName() string { return "idempotency_keys" }

// MigrateIdempotency creates the default storage table. Production consumers
// should prefer an explicit versioned migration.
func MigrateIdempotency(db *gorm.DB) error {
	return db.AutoMigrate(&IdempotencyRecord{})
}

// GORMIdempotencyStore is the default durable store for PostgreSQL and SQLite.
type GORMIdempotencyStore struct {
	Now func() time.Time
}

func (s GORMIdempotencyStore) now() time.Time {
	if s.Now != nil {
		return s.Now().UTC()
	}
	return time.Now().UTC()
}

// Begin atomically inserts a reservation or resolves an existing one.
func (s GORMIdempotencyStore) Begin(db *gorm.DB, request IdempotencyRequest) (IdempotencyDecision, error) {
	now := s.now()
	record := IdempotencyRecord{
		Scope:          request.Scope,
		Key:            request.Key,
		RequestHash:    request.RequestHash,
		Status:         idempotencyPending,
		CreatedAt:      now,
		ExpiresAt:      request.ExpiresAt,
		LeaseExpiresAt: &request.LeaseExpiresAt,
	}
	result := db.Clauses(clause.OnConflict{DoNothing: true}).Create(&record)
	if result.Error != nil {
		return IdempotencyDecision{}, result.Error
	}
	if result.RowsAffected == 1 {
		return IdempotencyDecision{
			Kind:        IdempotencyNew,
			Reservation: IdempotencyReservation{Scope: request.Scope, Key: request.Key, Hash: request.RequestHash},
		}, nil
	}

	var existing IdempotencyRecord
	if err := db.Where("scope = ? AND key = ?", request.Scope, request.Key).First(&existing).Error; err != nil {
		return IdempotencyDecision{}, err
	}
	if existing.ExpiresAt.Before(now) {
		updated := db.Model(&IdempotencyRecord{}).
			Where("scope = ? AND key = ? AND expires_at < ?", request.Scope, request.Key, now).
			Updates(map[string]any{
				"request_hash":     request.RequestHash,
				"status":           idempotencyPending,
				"response_status":  0,
				"response_body":    nil,
				"created_at":       now,
				"expires_at":       request.ExpiresAt,
				"lease_expires_at": request.LeaseExpiresAt,
				"completed_at":     nil,
			})
		if updated.Error != nil {
			return IdempotencyDecision{}, updated.Error
		}
		if updated.RowsAffected == 1 {
			return IdempotencyDecision{
				Kind:        IdempotencyNew,
				Reservation: IdempotencyReservation{Scope: request.Scope, Key: request.Key, Hash: request.RequestHash},
			}, nil
		}
	}
	if existing.RequestHash != request.RequestHash {
		return IdempotencyDecision{Kind: IdempotencyConflict}, nil
	}
	if existing.Status == idempotencyCompleted {
		return IdempotencyDecision{
			Kind:       IdempotencyReplay,
			StatusCode: existing.ResponseStatus,
			Response:   append(json.RawMessage(nil), existing.ResponseBody...),
		}, nil
	}
	return IdempotencyDecision{Kind: IdempotencyInProgress}, nil
}

func (s GORMIdempotencyStore) Complete(db *gorm.DB, reservation IdempotencyReservation, status int, response []byte) error {
	now := s.now()
	result := db.Model(&IdempotencyRecord{}).
		Where("scope = ? AND key = ? AND request_hash = ? AND status = ?", reservation.Scope, reservation.Key, reservation.Hash, idempotencyPending).
		Updates(map[string]any{
			"status":          idempotencyCompleted,
			"response_status": status,
			"response_body":   response,
			"completed_at":    now,
		})
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected != 1 {
		return errors.New("idempotency reservation was not pending")
	}
	return nil
}

func (o IdempotencyOptions) defaults() IdempotencyOptions {
	if o.TTL <= 0 {
		o.TTL = 24 * time.Hour
	}
	if o.PendingTTL <= 0 {
		o.PendingTTL = 5 * time.Minute
	}
	if o.MaxResponseBytes <= 0 {
		o.MaxResponseBytes = 4 << 20
	}
	return o
}

func (s *Service[E, C, U]) idempotencyRequest(c *gin.Context, body []byte) (IdempotencyRequest, bool, error) {
	options := s.opts.Idempotency.defaults()
	key := ""
	if c != nil && c.Request != nil {
		key = strings.TrimSpace(c.GetHeader(IdempotencyKeyHeader))
	}
	if key == "" {
		if options.Required {
			return IdempotencyRequest{}, false, goerror.Keyed(http.StatusBadRequest, goerror.IdempotencyKeyRequired, nil)
		}
		return IdempotencyRequest{}, false, nil
	}
	if len(key) > 128 || strings.IndexFunc(key, func(r rune) bool {
		return r < 0x21 || r > 0x7e
	}) >= 0 {
		return IdempotencyRequest{}, false, goerror.Keyed(http.StatusBadRequest, goerror.IdempotencyInvalidKey, nil)
	}
	if options.Store == nil {
		return IdempotencyRequest{}, false, goerror.Keyed(http.StatusServiceUnavailable, goerror.IdempotencyStoreUnavailable, nil)
	}

	scope := "anonymous"
	if c != nil {
		if user := s.currentUser(c); user != nil {
			scope = fmt.Sprint(user.ID)
			if user.TenantID != nil {
				scope = fmt.Sprint(user.TenantID) + ":" + scope
			}
		}
	}
	route := "unknown"
	method := http.MethodPost
	if c != nil && c.Request != nil {
		if c.FullPath() != "" {
			route = c.FullPath()
		} else if c.Request.URL != nil {
			route = c.Request.URL.Path
		}
		method = c.Request.Method
	}
	body = canonicalIdempotencyJSON(body)
	digest := sha256.Sum256([]byte(method + "\x00" + route + "\x00" + scope + "\x00" + string(body)))
	now := time.Now().UTC()
	return IdempotencyRequest{
		Scope:          scope + "\x00" + method + "\x00" + route,
		Key:            key,
		RequestHash:    hex.EncodeToString(digest[:]),
		CreatedAt:      now,
		ExpiresAt:      now.Add(options.TTL),
		LeaseExpiresAt: now.Add(options.PendingTTL),
	}, true, nil
}

func canonicalIdempotencyJSON(body []byte) []byte {
	body = []byte(strings.TrimSpace(string(body)))
	if len(body) == 0 || !json.Valid(body) {
		return body
	}
	var value any
	if err := json.Unmarshal(body, &value); err != nil {
		return body
	}
	canonical, err := json.Marshal(value)
	if err != nil {
		return body
	}
	return canonical
}

func (s *Service[E, C, U]) idempotencyError(decision IdempotencyDecision) error {
	switch decision.Kind {
	case IdempotencyConflict:
		return goerror.Keyed(http.StatusConflict, goerror.IdempotencyConflict, nil)
	case IdempotencyInProgress:
		return goerror.Keyed(http.StatusTooEarly, goerror.IdempotencyInProgress, nil)
	default:
		return nil
	}
}
