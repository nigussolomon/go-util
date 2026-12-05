package gocrud

import (
	"crypto/rand"
	"fmt"
	"log"
	"time"

	"github.com/gin-gonic/gin"
	goaudit "github.com/nigussolomon/go-audit"
	goerror "github.com/nigussolomon/go-error"
	"gorm.io/gorm"
)

// AuditLog is the persistent audit trail row. Request/response/client/before/
// after evidence lives in Details; the indexed columns stay queryable.
type AuditLog struct {
	ID        string          `gorm:"primaryKey;size:36" json:"id"`
	TenantID  string          `json:"tenantId,omitempty"`
	Action    string          `json:"action"`
	Entity    string          `json:"entity"`
	EntityID  string          `json:"entityId,omitempty"`
	UserID    string          `gorm:"index" json:"userId,omitempty"`
	Metadata  map[string]any  `gorm:"type:jsonb;serializer:json" json:"metadata,omitempty"`
	IP        string          `json:"ip,omitempty"`
	UserAgent string          `json:"userAgent,omitempty"`
	RequestID string          `gorm:"index" json:"requestId,omitempty"`
	Status    int             `gorm:"index" json:"status,omitempty"`
	Details   goaudit.Details `gorm:"type:jsonb;serializer:json" json:"details,omitempty"`
	CreatedAt time.Time       `gorm:"index" json:"createdAt"`
}

func (AuditLog) TableName() string { return "audit_logs" }

// AuditLogQuery filters the audit trail.
type AuditLogQuery struct {
	Entity    string `form:"entity"`
	UserID    string `form:"user_id"`
	StartDate string `form:"start_date"`
	EndDate   string `form:"end_date"`
	Page      int    `form:"page"`
	Limit     int    `form:"limit"`
}

// LogOptions carries optional audit context.
type LogOptions struct {
	UserID    string
	TenantID  string
	IP        string
	UserAgent string
	Metadata  map[string]any
}

// AuditService writes and queries persistent audit logs.
type AuditService struct {
	db *gorm.DB
}

func NewAuditService(db *gorm.DB) *AuditService {
	return &AuditService{db: db}
}

func (a *AuditService) LogEntityAction(action, entity, entityID string, opts LogOptions) error {
	record := AuditLog{
		ID:        newUUID(),
		Action:    action,
		Entity:    entity,
		EntityID:  entityID,
		UserID:    opts.UserID,
		TenantID:  opts.TenantID,
		IP:        opts.IP,
		UserAgent: opts.UserAgent,
		Metadata:  opts.Metadata,
		CreatedAt: time.Now().UTC(),
	}
	return a.db.Create(&record).Error
}

// Write persists a full go-audit Record (request, response, client, before/after).
// AuditService implements goaudit.Sink, so the capture middleware can use it.
func (a *AuditService) Write(record goaudit.Record) error {
	row := AuditLog{
		ID:        record.ID,
		TenantID:  record.TenantID,
		Action:    record.Action,
		Entity:    record.Entity,
		EntityID:  record.EntityID,
		UserID:    record.UserID,
		IP:        record.IP,
		UserAgent: record.UserAgent,
		RequestID: record.RequestID,
		Status:    record.Status,
		Details:   record.Details,
		Metadata: map[string]any{
			"method":   record.Details.Request.Method,
			"path":     record.Details.Request.Path,
			"duration": record.Duration.String(),
		},
		CreatedAt: record.Timestamp,
	}
	if row.ID == "" {
		row.ID = newUUID()
	}
	if row.CreatedAt.IsZero() {
		row.CreatedAt = time.Now().UTC()
	}
	return a.db.Create(&row).Error
}

// PruneAuditLogs deletes audit rows older than retention. Intended for periodic
// maintenance (e.g. a cron job); returns the number of rows removed. A non-positive
// retention is a no-op so callers cannot accidentally wipe the whole trail.
func (a *AuditService) PruneAuditLogs(retention time.Duration) (int64, error) {
	if retention <= 0 {
		return 0, nil
	}
	cutoff := time.Now().UTC().Add(-retention)
	result := a.db.Where("created_at < ?", cutoff).Delete(&AuditLog{})
	return result.RowsAffected, result.Error
}

func (a *AuditService) FindAll(query AuditLogQuery) (ListResult[AuditLog], error) {
	if query.Page <= 0 {
		query.Page = 1
	}
	if query.Limit <= 0 {
		query.Limit = 20
	}
	db := a.db.Model(&AuditLog{})
	if query.Entity != "" {
		db = db.Where("entity = ?", query.Entity)
	}
	if query.UserID != "" {
		db = db.Where("user_id = ?", query.UserID)
	}
	if query.StartDate != "" {
		db = db.Where("created_at >= ?", query.StartDate)
	}
	if query.EndDate != "" {
		db = db.Where("created_at <= ?", query.EndDate)
	}

	var total int64
	if err := db.Session(&gorm.Session{}).Count(&total).Error; err != nil {
		return ListResult[AuditLog]{}, err
	}
	var records []AuditLog
	if err := db.Order("created_at DESC").
		Offset((query.Page - 1) * query.Limit).Limit(query.Limit).Find(&records).Error; err != nil {
		return ListResult[AuditLog]{}, err
	}
	meta := PaginationMeta{Page: query.Page, Limit: query.Limit, Total: total,
		TotalPages: int((total + int64(query.Limit) - 1) / int64(query.Limit))}
	return ListResult[AuditLog]{Data: records, Meta: meta}, nil
}

// AuditEvent is emitted for each audited operation.
type AuditEvent struct {
	Action    string
	Entity    string
	EntityID  string
	UserID    string
	IP        string
	UserAgent string
	TenantID  string
	Timestamp time.Time
	Metadata  map[string]any
	Before    any
	After     any
}

// AuditEventHandler receives audit events.
type AuditEventHandler interface {
	Handle(AuditEvent) error
}

// EventBus is a minimal in-process event dispatcher.
type EventBus struct {
	handlers []AuditEventHandler
}

func NewEventBus() *EventBus { return &EventBus{} }

func (bus *EventBus) Register(handler AuditEventHandler) {
	bus.handlers = append(bus.handlers, handler)
}

func (bus *EventBus) Publish(event AuditEvent) {
	for _, handler := range bus.handlers {
		if err := handler.Handle(event); err != nil {
			log.Printf("gocrud: audit handler error: %v", err)
		}
	}
}

// ConsoleHandler logs audit events to stdout.
type ConsoleHandler struct{}

func (ConsoleHandler) Handle(event AuditEvent) error {
	log.Printf("crud.%s.%s entity=%s id=%s user=%s", event.Entity, event.Action, event.Entity, event.EntityID, event.UserID)
	return nil
}

func (s *Service[E, C, U]) audit(c *gin.Context, action, entity, entityID string, before, after any) {
	if entity == "" {
		entity = entityName[E]()
	}
	opts := LogOptions{}
	metadata := map[string]any{}
	if c != nil && c.Request != nil {
		opts.IP = c.ClientIP()
		opts.UserAgent = c.GetHeader("User-Agent")
		metadata["method"] = c.Request.Method
		metadata["path"] = c.Request.URL.Path
		if user := s.currentUser(c); user != nil {
			opts.UserID = fmt.Sprint(user.ID)
		}
	}
	opts.Metadata = metadata

	// With go-audit middleware installed, hand off a mutation: the middleware
	// enriches it with request/response/client evidence and persists one combined
	// record after the response is written. Otherwise keep the legacy direct write.
	if c != nil && goaudit.Observed(c) {
		goaudit.Observe(c, goaudit.Mutation{
			Action: action, Entity: entity, EntityID: entityID,
			UserID: opts.UserID, Before: before, After: after,
		})
	} else if s.opts.AuditService != nil {
		if err := s.opts.AuditService.LogEntityAction(action, entity, entityID, opts); err != nil {
			log.Printf("gocrud: audit write failed: %v", err)
		}
	}
	s.events.Publish(AuditEvent{
		Action:    action,
		Entity:    entity,
		EntityID:  entityID,
		UserID:    opts.UserID,
		IP:        opts.IP,
		UserAgent: opts.UserAgent,
		Timestamp: time.Now().UTC(),
		Metadata:  metadata,
		Before:    before,
		After:     after,
	})
}

func (s *Service[E, C, U]) RegisterAuditHandler(handler AuditEventHandler) {
	s.events.Register(handler)
}

func (s *Service[E, C, U]) findAuditLogs(query AuditLogQuery) (ListResult[AuditLog], error) {
	if s.opts.AuditService == nil {
		return ListResult[AuditLog]{}, goerror.Keyed(404, goerror.NotFound, nil)
	}
	// Scope the audit trail to this service's entity so a GET /auditlogs for one
	// resource never leaks mutations recorded for a different resource.
	query.Entity = entityName[E]()
	return s.opts.AuditService.FindAll(query)
}

func newUUID() string {
	bytes := make([]byte, 16)
	if _, err := rand.Read(bytes); err != nil {
		return fmt.Sprintf("%d", time.Now().UnixNano())
	}
	bytes[6] = (bytes[6] & 0x0f) | 0x40
	bytes[8] = (bytes[8] & 0x3f) | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", bytes[0:4], bytes[4:6], bytes[6:8], bytes[8:10], bytes[10:16])
}
