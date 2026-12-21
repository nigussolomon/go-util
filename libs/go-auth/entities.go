package goauth

import (
	"time"

	"gorm.io/gorm"
)

// Role is a library-owned role with a list of permission strings.
// Role types control where a role may be used:
//   - system: administrative users, may carry admin.access
//   - user:   regular user assignments, never admin.access
//   - api:    API keys only, never assigned to users
type RoleType string

const (
	RoleTypeSystem RoleType = "system"
	RoleTypeUser   RoleType = "user"
	RoleTypeAPI    RoleType = "api"
)

func NormalizeRoleType(value string) RoleType {
	switch RoleType(value) {
	case RoleTypeSystem, RoleTypeAPI:
		return RoleType(value)
	default:
		return RoleTypeUser
	}
}

type Role struct {
	ID          uint     `gorm:"primaryKey" json:"id"`
	Name        string   `gorm:"uniqueIndex" json:"name"`
	Description string   `json:"description"`
	Permissions []string `gorm:"type:jsonb;serializer:json" json:"permissions"`
	Type        string   `gorm:"index;default:user" json:"type"`
}

func (Role) TableName() string { return "roles" }

// UserRole links a consumer user (stored as a string id for portability) to a role.
type UserRole struct {
	ID     uint   `gorm:"primaryKey" json:"id"`
	UserID string `gorm:"index;uniqueIndex:idx_user_role" json:"userId"`
	RoleID uint   `gorm:"uniqueIndex:idx_user_role" json:"roleId"`
	Role   *Role  `gorm:"foreignKey:RoleID" json:"role,omitempty"`
}

func (UserRole) TableName() string { return "user_roles" }

// APIKey stores only a SHA-256 digest of the raw key (key_hash, uniquely
// indexed); the raw key is returned once at creation and never persisted.
type APIKey struct {
	ID           uint       `gorm:"primaryKey" json:"id"`
	UserID       string     `gorm:"index" json:"userId"`
	Name         string     `json:"name"`
	KeyHash      string     `gorm:"uniqueIndex" json:"-"`
	Prefix       string     `json:"prefix"`
	ExpiresAt    *time.Time `json:"expiresAt,omitempty"`
	AllowedHosts []string   `gorm:"column:allowed_hosts;type:jsonb;serializer:json" json:"allowedHosts,omitempty"`
	RevokedAt    *time.Time `json:"-"`
	CreatedAt    time.Time  `json:"createdAt"`
}

func (APIKey) TableName() string { return "api_keys" }

type APIKeyRole struct {
	ID       uint  `gorm:"primaryKey"`
	APIKeyID uint  `gorm:"uniqueIndex:idx_key_role"`
	RoleID   uint  `gorm:"uniqueIndex:idx_key_role"`
	Role     *Role `gorm:"foreignKey:RoleID"`
}

func (APIKeyRole) TableName() string { return "api_key_roles" }

// OnboardingAttempt holds OTP state for a not-yet-created user.
type OnboardingAttempt struct {
	ID          uint           `gorm:"primaryKey" json:"id"`
	Identifier  string         `gorm:"index" json:"identifier"`
	CodeHash    string         `json:"-"`
	ExpiresAt   time.Time      `json:"expiresAt"`
	Attempts    int            `json:"-"`
	LockedUntil *time.Time     `json:"-"`
	ConsumedAt  *time.Time     `json:"consumedAt,omitempty"`
	Metadata    map[string]any `gorm:"type:jsonb;serializer:json" json:"metadata,omitempty"`
	CreatedAt   time.Time      `json:"createdAt"`
}

func (OnboardingAttempt) TableName() string { return "onboarding_attempts" }

// Session is a library-owned auth session used only in multi-session mode. Each
// session owns an access nonce and a refresh nonce (stored as keyed HMAC-SHA256
// digests; legacy bcrypt hashes remain accepted on verify), letting a user hold
// several concurrent sessions. Single-session mode keeps the nonce hashes on the
// consumer user row (see tokens.go) and does not use this table.
type Session struct {
	ID          uint       `gorm:"primaryKey" json:"id"`
	UserID      string     `gorm:"index" json:"userId"`
	AccessHash  string     `json:"-"`
	RefreshHash string     `json:"-"`
	ExpiresAt   time.Time  `gorm:"index" json:"expiresAt"`
	RevokedAt   *time.Time `gorm:"index" json:"-"`
	LastUsedAt  *time.Time `json:"-"`
	CreatedAt   time.Time  `json:"createdAt"`
}

func (Session) TableName() string { return "sessions" }

// AutoMigrate is a development convenience for additive schema changes only.
// It creates the library-owned tables; the consumer's user table is migrated by
// the application. Production must use Migrate: new columns that need to exist
// in production require a new versioned step, not a struct edit alone.
func AutoMigrate(db *gorm.DB) error {
	return db.AutoMigrate(&Role{}, &UserRole{}, &APIKey{}, &APIKeyRole{}, &OnboardingAttempt{}, &Session{}, &SecurityAnswer{}, &OAuthAccount{}, &TelegramAccount{}, &Impersonation{})
}
