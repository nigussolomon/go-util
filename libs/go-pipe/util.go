package gopipe

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"time"
)

// newID returns a random hex identifier (used for pipes, runs, audit records).
func newID() string {
	buf := make([]byte, 16)
	if _, err := rand.Read(buf); err != nil {
		return fmt.Sprintf("%d", time.Now().UnixNano())
	}
	return hex.EncodeToString(buf)
}

// hmacHex returns the hex HMAC-SHA256 of s under key. An empty key yields a plain
// SHA-256, which still obfuscates the value (used for identifier hashing).
func hmacHex(key []byte, s string) string {
	if len(key) == 0 {
		sum := sha256.Sum256([]byte(s))
		return hex.EncodeToString(sum[:])
	}
	mac := hmac.New(sha256.New, key)
	mac.Write([]byte(s))
	return hex.EncodeToString(mac.Sum(nil))
}
