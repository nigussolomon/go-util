package goauth

import "time"

// UserFields carries every optional column go-auth manages on a consumer user
// row. Embed it in your own user model with `gorm:"embedded"` so library
// upgrades add new columns without touching consumer code. The consumer still
// owns the identity fields (ID, email, phone, name, password), since those are
// application-specific.
//
// Example:
//
//	type User struct {
//	    ID       uint   `gorm:"primaryKey" json:"id"`
//	    Email    string `gorm:"uniqueIndex" json:"email"`
//	    Password string `json:"-"`
//	    goauth.UserFields `gorm:"embedded"`
//	}
type UserFields struct {
	// Single-session token nonces (bcrypt-hashed at rest).
	RefreshToken string `gorm:"column:refresh_token" json:"-"`
	AccessToken  string `gorm:"column:access_token" json:"-"`

	// OTP login.
	OTPCodeHash        string     `gorm:"column:otp_code_hash" json:"-"`
	OTPCodeExpiresAt   *time.Time `gorm:"column:otp_code_expires_at" json:"-"`
	OTPRequestAttempts int        `gorm:"column:otp_request_attempts" json:"-"`
	OTPLastSentAt      *time.Time `gorm:"column:otp_last_sent_at" json:"-"`
	OTPLockedUntil     *time.Time `gorm:"column:otp_locked_until" json:"-"`

	// Password reset.
	PasswordResetTokenHash       string     `gorm:"column:password_reset_token_hash" json:"-"`
	PasswordResetTokenExpiresAt  *time.Time `gorm:"column:password_reset_token_expires_at" json:"-"`
	PasswordResetAttempts        int        `gorm:"column:password_reset_attempts" json:"-"`
	PasswordResetLockedUntil     *time.Time `gorm:"column:password_reset_locked_until" json:"-"`
	PasswordResetLastRequestedAt *time.Time `gorm:"column:password_reset_last_requested_at" json:"-"`

	// Account verification.
	IsVerified                bool       `gorm:"column:is_verified" json:"-"`
	VerifiedAt                *time.Time `gorm:"column:verified_at" json:"-"`
	VerificationCodeHash      string     `gorm:"column:verification_code_hash" json:"-"`
	VerificationCodeExpiresAt *time.Time `gorm:"column:verification_code_expires_at" json:"-"`
	VerificationAttempts      int        `gorm:"column:verification_attempts" json:"-"`
	VerificationLastSentAt    *time.Time `gorm:"column:verification_last_sent_at" json:"-"`
	VerificationLockedUntil   *time.Time `gorm:"column:verification_locked_until" json:"-"`

	// Login lockout.
	LoginAttempts    int        `gorm:"column:login_attempts" json:"-"`
	LoginLockedUntil *time.Time `gorm:"column:login_locked_until" json:"-"`

	// MFA enrollment (email OTP step-up after password login).
	MFAEnabled bool `gorm:"column:mfa_enabled" json:"-"`

	// Direct permissions and active flag.
	IsActive    bool     `gorm:"column:is_active" json:"-"`
	Permissions []string `gorm:"column:permissions;type:jsonb;serializer:json" json:"-"`
}
