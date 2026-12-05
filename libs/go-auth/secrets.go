package goauth

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"math/big"

	"golang.org/x/crypto/bcrypt"
)

func generateCode(length int) (string, error) {
	if length < 4 {
		length = 6
	}
	code := ""
	for index := 0; index < length; index++ {
		value, err := rand.Int(rand.Reader, big.NewInt(10))
		if err != nil {
			return "", err
		}
		code += fmt.Sprint(value.Int64())
	}
	return code, nil
}

func randomToken(length int) (string, error) {
	if length < 16 {
		length = 64
	}
	// bcrypt accepts at most 72 bytes; treat length as a character count.
	if length > 72 {
		length = 72
	}
	byteLength := (length*3 + 3) / 4
	bytes := make([]byte, byteLength)
	if _, err := rand.Read(bytes); err != nil {
		return "", err
	}
	token := base64.RawURLEncoding.EncodeToString(bytes)
	if len(token) > length {
		token = token[:length]
	}
	return token, nil
}

func hashSecret(value string) (string, error) {
	hash, err := bcrypt.GenerateFromPassword([]byte(value), bcrypt.MinCost)
	if err != nil {
		return "", err
	}
	return string(hash), nil
}

func secretMatches(hash, value string) bool {
	return hash != "" && bcrypt.CompareHashAndPassword([]byte(hash), []byte(value)) == nil
}

// hashHighEntropyToken digests a high-entropy token (password-reset tokens, API
// keys) with keyed HMAC-SHA256 when a secret is configured, falling back to plain
// SHA-256. This yields an O(1), index-friendly lookup and remains brute-force
// resistant even if the database is leaked — appropriate for high-entropy secrets
// where bcrypt's per-comparison cost would be a denial-of-service vector at scale.
// Low-entropy secrets (passwords, OTP, verification/onboarding codes) must keep
// bcrypt via hashSecret/secretMatches instead.
func hashHighEntropyToken(secret, raw string) string {
	if secret != "" {
		mac := hmac.New(sha256.New, []byte(secret))
		mac.Write([]byte(raw))
		return hex.EncodeToString(mac.Sum(nil))
	}
	sum := sha256.Sum256([]byte(raw))
	return hex.EncodeToString(sum[:])
}

func deliveryContext(opts map[string]any, identifier string, user any, build func(DeliveryContext) map[string]any) map[string]any {
	for key, value := range opts {
		if value == nil {
			delete(opts, key)
		}
	}
	if build != nil {
		for key, value := range build(DeliveryContext{Identifier: identifier, User: user}) {
			opts[key] = value
		}
	}
	return opts
}
