// Package model defines the demo app's consumer-owned entities.
package model

import "time"

// User carries every optional column used by go-auth's features.
type User struct {
	ID                           uint       `gorm:"primaryKey" json:"id"`
	Email                        string     `gorm:"uniqueIndex" json:"email"`
	Phone                        string     `json:"phone,omitempty"`
	Name                         string     `json:"name,omitempty"`
	Password                     string     `json:"-"`
	RefreshToken                 string     `json:"-"`
	AccessToken                  string     `json:"-"`
	OTPCodeHash                  string     `json:"-"`
	OTPCodeExpiresAt             *time.Time `json:"-"`
	OTPRequestAttempts           int        `json:"-"`
	OTPLastSentAt                *time.Time `json:"-"`
	OTPLockedUntil               *time.Time `json:"-"`
	PasswordResetTokenHash       string     `json:"-"`
	PasswordResetTokenExpiresAt  *time.Time `json:"-"`
	PasswordResetAttempts        int        `json:"-"`
	PasswordResetLockedUntil     *time.Time `json:"-"`
	PasswordResetLastRequestedAt *time.Time `json:"-"`
	LoginAttempts                int        `json:"-"`
	LoginLockedUntil             *time.Time `json:"-"`
	IsVerified                   bool       `json:"-"`
	VerifiedAt                   *time.Time `json:"-"`
	VerificationCodeHash         string     `json:"-"`
	VerificationCodeExpiresAt    *time.Time `json:"-"`
	VerificationAttempts         int        `json:"-"`
	VerificationLastSentAt       *time.Time `json:"-"`
	VerificationLockedUntil      *time.Time `json:"-"`
	IsActive                     bool       `json:"-"`
	Permissions                  []string   `gorm:"type:jsonb;serializer:json" json:"-"`
}
