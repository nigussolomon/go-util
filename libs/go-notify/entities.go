package go_notify

import (
	"crypto/rand"
	"encoding/hex"
	"time"

	"gorm.io/gorm"
)

// DeviceToken is a registered FCM registration token owned by a user.
type DeviceToken struct {
	ID         string     `gorm:"primaryKey;size:36" json:"id"`
	UserID     string     `gorm:"index" json:"userId"`
	Token      string     `gorm:"uniqueIndex" json:"token"`
	Platform   string     `gorm:"size:16;default:web" json:"platform"`
	DeviceID   *string    `json:"deviceId,omitempty"`
	LastUsedAt *time.Time `json:"lastUsedAt,omitempty"`
	CreatedAt  time.Time  `json:"createdAt"`
	UpdatedAt  time.Time  `json:"updatedAt"`
}

func (DeviceToken) TableName() string { return "device_tokens" }

// Notification is a persisted delivery attempt (push or email).
type Notification struct {
	ID             string         `gorm:"primaryKey;size:36" json:"id"`
	UserID         *string        `gorm:"index;index:idx_notifications_user_created,priority:1" json:"userId,omitempty"`
	Channel        string         `gorm:"size:16" json:"channel"`
	Provider       string         `gorm:"size:16" json:"provider"`
	Status         string         `gorm:"size:16;index;default:sent" json:"status"`
	EventID        string         `gorm:"size:128" json:"-"`
	DedupeKey      *string        `gorm:"size:128;uniqueIndex" json:"-"`
	PayloadHash    string         `gorm:"size:64" json:"-"`
	AttemptCount   int            `gorm:"default:0" json:"-"`
	NextAttemptAt  *time.Time     `gorm:"index" json:"-"`
	LeaseOwner     *string        `gorm:"size:64" json:"-"`
	LeaseExpiresAt *time.Time     `gorm:"index" json:"-"`
	ResultJSON     []byte         `gorm:"type:text" json:"-"`
	Title          string         `json:"title,omitempty"`
	Body           string         `gorm:"type:text" json:"body,omitempty"`
	Subject        string         `json:"subject,omitempty"`
	To             string         `json:"to,omitempty"`
	Error          string         `gorm:"type:text" json:"error,omitempty"`
	Metadata       map[string]any `gorm:"type:jsonb;serializer:json" json:"metadata,omitempty"`
	SentAt         time.Time      `gorm:"index" json:"sentAt"`
	CreatedAt      time.Time      `gorm:"index:idx_notifications_user_created,priority:2" json:"createdAt"`
}

func (Notification) TableName() string { return "notifications" }

// Migrate creates the library-owned tables.
func Migrate(db *gorm.DB) error {
	return db.AutoMigrate(&DeviceToken{}, &Notification{})
}

func newUUID() string {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		// crypto/rand failure is fatal for token generation; fall back to a
		// time-derived value so callers never receive an empty ID.
		return hex.EncodeToString([]byte(time.Now().Format("20060102150405.000000000")))
	}
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	return hex.EncodeToString(b[:4]) + "-" + hex.EncodeToString(b[4:6]) + "-" +
		hex.EncodeToString(b[6:8]) + "-" + hex.EncodeToString(b[8:10]) + "-" + hex.EncodeToString(b[10:])
}
