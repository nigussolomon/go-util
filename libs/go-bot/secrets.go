package gobot

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"regexp"
)

const (
	slugBytes   = 18 // base64.RawURLEncoding -> 24 characters
	secretBytes = 32
)

var slugPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{24}$`)

// fillRandom fills b from the system random source. Failure is fatal for any
// security-sensitive value; there is no process-local or time-based fallback.
func fillRandom(b []byte) error {
	if _, err := rand.Read(b); err != nil {
		return fmt.Errorf("%w: %v", errRandomSource, err)
	}
	return nil
}

// newSlug generates a globally unique routing key using crypto/rand.
func newSlug() (string, error) {
	buf := make([]byte, slugBytes)
	if err := fillRandom(buf); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(buf), nil
}

// newSecret generates a webhook secret shown to the operator exactly once.
func newSecret() (string, error) {
	buf := make([]byte, secretBytes)
	if err := fillRandom(buf); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(buf), nil
}

// hashSecret hashes a webhook secret for storage. The hash is only ever used
// for constant-time comparison, never to call Telegram.
func hashSecret(secret string) []byte {
	sum := sha256.Sum256([]byte(secret))
	return sum[:]
}

// secureEqual compares two secret hashes in constant time.
func secureEqual(a, b []byte) bool {
	return hmac.Equal(a, b)
}

// HashSecret exposes the storage hash format for adapters that verify request
// headers. Callers must never persist or log the plaintext secret.
func HashSecret(secret string) []byte {
	return hashSecret(secret)
}

// SecureEqual exposes constant-time hash comparison for channel adapters.
func SecureEqual(a, b []byte) bool {
	return secureEqual(a, b)
}

// ValidSlug validates the routing-key format before any store lookup.
func ValidSlug(slug string) bool {
	return slugPattern.MatchString(slug)
}

// randomID returns a random hex identifier for bot and update rows.
func randomID() (string, error) {
	buf := make([]byte, 16)
	if err := fillRandom(buf); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(buf), nil
}

// errRandomSource is returned when the system random source fails. Such a
// failure must never fall back to time-based or process-local identifiers.
var errRandomSource = errors.New("gobot: secure random source unavailable")
