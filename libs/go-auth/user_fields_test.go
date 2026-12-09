package goauth

import (
	"testing"

	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func TestUserFieldsAreResolvedFromEmbeddedModel(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(&User{}); err != nil {
		t.Fatal(err)
	}
	schema, err := newUserSchema(db, User{})
	if err != nil {
		t.Fatal(err)
	}

	// Every field go-auth writes must resolve on a consumer model that embeds
	// UserFields, using either the Go name or the snake_case fallback.
	for _, want := range []string{
		"RefreshToken", "AccessToken",
		"OTPCodeHash", "OTPCodeExpiresAt", "OTPRequestAttempts", "OTPLastSentAt", "OTPLockedUntil",
		"PasswordResetTokenHash", "PasswordResetTokenExpiresAt", "PasswordResetAttempts",
		"PasswordResetLockedUntil", "PasswordResetLastRequestedAt",
		"IsVerified", "VerifiedAt", "VerificationCodeHash", "VerificationCodeExpiresAt",
		"VerificationAttempts", "VerificationLastSentAt", "VerificationLockedUntil",
		"LoginAttempts", "LoginLockedUntil", "IsActive", "Permissions",
	} {
		if _, ok := schema.resolve(want); !ok {
			t.Errorf("embedded UserFields field %q did not resolve", want)
		}
	}

	// The snake_case fallbacks go-auth uses internally must also resolve.
	for _, fallback := range []string{
		"otp_code_hash", "password_reset_token_hash", "verification_code_hash",
		"login_attempts", "is_active", "permissions",
	} {
		if _, ok := schema.resolve(fallback); !ok {
			t.Errorf("fallback %q did not resolve on embedded UserFields", fallback)
		}
	}
}
