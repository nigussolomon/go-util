// Package model defines the demo app's consumer-owned entities.
package model

import goauth "github.com/nigussolomon/go-util/libs/go-auth"

// User is the consumer-owned user model. Identity fields stay local; every
// optional column go-auth manages (tokens, OTP, reset, verification, lockout,
// status, direct permissions) comes from the library's embeddable UserFields.
type User struct {
	ID       uint   `gorm:"primaryKey" json:"id"`
	Email    string `gorm:"uniqueIndex" json:"email"`
	Phone    string `json:"phone,omitempty"`
	Name     string `json:"name,omitempty"`
	Password string `json:"-"`

	goauth.UserFields `gorm:"embedded"`
}
