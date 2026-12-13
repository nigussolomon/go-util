package goauth

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	goerror "github.com/nigussolomon/go-util/libs/go-error"
	"gorm.io/gorm"
)

type APIKeyWithRaw struct {
	ID        uint       `json:"id"`
	Name      string     `json:"name"`
	Prefix    string     `json:"prefix"`
	Key       string     `json:"key"`
	ExpiresAt *time.Time `json:"expiresAt,omitempty"`
}

// CreateAPIKeyDTO is the request body for creating an API key.
type CreateAPIKeyDTO struct {
	Name      string `json:"name" validate:"required" example:"ci-deploy-key"`
	RoleIDs   []uint `json:"roleIds" example:"1,2"`
	ExpiresAt string `json:"expiresAt" example:"2027-12-31T23:59:59Z"`
	// AllowedHosts matches the request Host only (not Origin/Referer/
	// X-Forwarded-Host), so a reverse proxy must preserve the public host.
	AllowedHosts []string `json:"allowedHosts" example:"example.com,*.example.org"`
}

// hashAPIKey returns the deterministic, indexed digest of a raw API key. API keys
// are high-entropy (≥256 bits from randomToken(48)), so a fast SHA-256 with the
// unique index on api_keys.key_hash is both cryptographically sufficient and O(1)
// to look up. bcrypt is reserved for low-entropy secrets (passwords, OTP, reset
// tokens), where its per-comparison cost is a feature rather than a DoS vector.
//
// For defense-in-depth the digest is keyed with HMAC-SHA256 using the service's
// JWT secret when one is configured, so a leaked database dump of key_hash values
// cannot be brute-forced or cross-checked against other services without the
// secret. When no secret is set it falls back to plain SHA-256 (still high-entropy
// and O(1)).
func (s *Service) apiKeyHMACKey() []byte {
	if s.opts.APIKeyHMACSecret != "" {
		return []byte(s.opts.APIKeyHMACSecret)
	}
	// Domain-separated derivation from JWTSecret so API key hashes are isolated
	// from JWT signing.
	sum := sha256.Sum256([]byte("goauth:api-key-hmac:" + s.opts.JWTSecret))
	return sum[:]
}

func (s *Service) hashAPIKey(raw string) string {
	mac := hmac.New(sha256.New, s.apiKeyHMACKey())
	mac.Write([]byte(raw))
	return hex.EncodeToString(mac.Sum(nil))
}

// validateAPIKey resolves a raw key to a sanitized AuthUser.
func (s *Service) validateAPIKey(c *gin.Context, raw string) (*AuthUser, error) {
	opts := s.opts.APIKey
	if opts == nil || !opts.Enabled || len(raw) < len(opts.KeyPrefix) || raw[:len(opts.KeyPrefix)] != opts.KeyPrefix {
		return nil, errInvalidToken
	}

	// O(1) lookup: the raw key is high-entropy, so SHA-256 hashing it and querying
	// the uniquely-indexed key_hash column selects exactly one candidate (if any).
	// This replaces the previous O(N) bcrypt-compare-over-all-keys scan, which was
	// a denial-of-service vector as the key count grew.
	var key APIKey
	if err := s.db.Where("key_hash = ? AND revoked_at IS NULL", s.hashAPIKey(raw)).First(&key).Error; err != nil {
		return nil, errInvalidToken
	}
	if key.ExpiresAt != nil && time.Now().After(*key.ExpiresAt) {
		return nil, errInvalidToken
	}
	if len(key.AllowedHosts) > 0 && !hostAllowed(c, key.AllowedHosts) {
		return nil, errInvalidToken
	}

	user, err := s.userByID(convertID(s.schema, key.UserID))
	if err != nil {
		return nil, errInvalidToken
	}
	if !s.isActive(user) {
		return nil, errInvalidToken
	}
	authUser := &AuthUser{
		ID:         convertID(s.schema, key.UserID),
		Identifier: s.schema.stringField(user, s.identifierGoName),
		Raw:        user,
	}
	var links []APIKeyRole
	if err := s.dbWithContext(c).Where("api_key_id = ?", key.ID).Preload("Role").Find(&links).Error; err != nil {
		return nil, errInvalidToken
	}
	// Least privilege: when an API key has assigned roles, derive permissions
	// exclusively from those roles rather than inheriting the creator's full
	// permission set. Only fall back to the creator's permissions when no roles
	// were scoped onto the key.
	if len(links) > 0 {
		for _, link := range links {
			if link.Role != nil {
				authUser.Permissions = appendUnique(authUser.Permissions, link.Role.Permissions...)
			}
		}
	} else {
		authUser.Permissions = s.ResolvePermissions(authUser)
	}
	return authUser, nil
}

func (s *Service) CreateAPIKey(c *gin.Context) (*APIKeyWithRaw, error) {
	body, err := readBody(c)
	if err != nil {
		return nil, err
	}
	var dto CreateAPIKeyDTO
	_ = json.Unmarshal(body, &dto)
	authUser, err := userFromContext(c)
	if err != nil {
		return nil, err
	}
	if dto.Name == "" {
		return nil, goerror.Keyed(http.StatusBadRequest, goerror.ValidationFailed, nil)
	}

	secret, err := randomToken(48)
	if err != nil {
		return nil, err
	}
	raw := s.opts.APIKey.KeyPrefix + secret
	keyHash := s.hashAPIKey(raw)

	record := &APIKey{
		UserID:       fmt.Sprint(authUser.ID),
		Name:         dto.Name,
		KeyHash:      keyHash,
		Prefix:       s.opts.APIKey.KeyPrefix,
		AllowedHosts: normalizeAllowedHosts(dto.AllowedHosts),
		CreatedAt:    time.Now().UTC(),
	}
	if dto.ExpiresAt != "" {
		parsed, err := time.Parse(time.RFC3339, dto.ExpiresAt)
		if err != nil || !parsed.After(time.Now().UTC()) {
			return nil, goerror.Keyed(http.StatusBadRequest, goerror.ValidationFailed, nil)
		}
		record.ExpiresAt = &parsed
	}
	err = s.dbWithContext(c).Transaction(func(tx *gorm.DB) error {
		if err := tx.Create(record).Error; err != nil {
			return err
		}
		for _, roleID := range dto.RoleIDs {
			if err := s.roleOfType(tx, roleID, RoleTypeAPI); err != nil {
				return err
			}
			if err := tx.Create(&APIKeyRole{APIKeyID: record.ID, RoleID: roleID}).Error; err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}

	return &APIKeyWithRaw{
		ID: record.ID, Name: record.Name, Prefix: record.Prefix,
		Key: raw, ExpiresAt: record.ExpiresAt,
	}, nil
}

func (s *Service) ListAPIKeys(userID any) ([]APIKey, error) {
	var keys []APIKey
	err := s.db.Where("user_id = ? AND revoked_at IS NULL", fmt.Sprint(userID)).
		Order("id DESC").Find(&keys).Error
	return keys, err
}

func (s *Service) RevokeAPIKey(userID, keyID any) error {
	now := time.Now().UTC()
	result := s.db.Model(&APIKey{}).
		Where("id = ? AND user_id = ?", uintID(keyID), fmt.Sprint(userID)).
		Update("revoked_at", now)
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected == 0 {
		return goerror.Keyed(http.StatusNotFound, goerror.NotFound, nil)
	}
	return nil
}

func (s *Service) AssignRoleToAPIKey(keyID, roleID any) error {
	if err := s.ValidateAPIKeyRole(roleID); err != nil {
		return err
	}
	return s.db.Where("api_key_id = ? AND role_id = ?", uintID(keyID), uintID(roleID)).
		FirstOrCreate(&APIKeyRole{APIKeyID: uintID(keyID), RoleID: uintID(roleID)}).Error
}

func (s *Service) RemoveRoleFromAPIKey(keyID, roleID any) error {
	return s.db.Where("api_key_id = ? AND role_id = ?", uintID(keyID), uintID(roleID)).
		Delete(&APIKeyRole{}).Error
}

func appendUnique(target []string, values ...string) []string {
	for _, value := range values {
		found := false
		for _, existing := range target {
			if existing == value {
				found = true
			}
		}
		if !found {
			target = append(target, value)
		}
	}
	return target
}

// normalizeAllowedHosts keeps only safe host patterns. A nil/empty list means
// the key is unrestricted.
func normalizeAllowedHosts(values []string) []string {
	result := []string{}
	seen := map[string]bool{}
	for _, value := range values {
		host := strings.ToLower(strings.TrimSpace(value))
		host = strings.TrimSuffix(host, "/")
		if strings.Contains(host, "://") {
			parsed, err := url.Parse(host)
			if err == nil {
				host = parsed.Hostname()
			}
		}
		if h, _, err := net.SplitHostPort(host); err == nil {
			host = h
		}
		if host == "" || seen[host] || strings.ContainsAny(host, "?&@ ") {
			continue
		}
		seen[host] = true
		result = append(result, host)
	}
	return result
}

// hostAllowed matches the request's target host against the key's allowed
// patterns. It deliberately uses only the Host header (the address the request
// was actually sent to) and ignores Origin/Referer/X-Forwarded-Host, which are
// client-controlled and trivially spoofed. This is a coarse, best-effort
// restriction: a caller that can reach the allowed host can still use the key,
// so treat it as defense-in-depth rather than a security boundary.
func hostAllowed(c *gin.Context, allowed []string) bool {
	if c == nil || c.Request == nil {
		return false
	}
	host := c.Request.Host
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	host = strings.ToLower(host)
	if host == "" {
		return false
	}
	for _, pattern := range allowed {
		if pattern == host {
			return true
		}
		if strings.HasPrefix(pattern, "*.") && strings.HasSuffix(host, strings.TrimPrefix(pattern, "*")) {
			return true
		}
	}
	return false
}

// RotateAPIKey replaces a key's secret while preserving its metadata. The new
// raw secret is returned once and is never persisted.
func (s *Service) RotateAPIKey(userID, keyID any) (*APIKeyWithRaw, error) {
	var key APIKey
	if err := s.db.Where("id = ? AND user_id = ? AND revoked_at IS NULL",
		keyID, fmt.Sprint(userID)).First(&key).Error; err != nil {
		return nil, err
	}
	secret, err := randomToken(48)
	if err != nil {
		return nil, err
	}
	raw := s.opts.APIKey.KeyPrefix + secret
	if err := s.db.Model(&APIKey{}).Where("id = ?", key.ID).
		Update("key_hash", s.hashAPIKey(raw)).Error; err != nil {
		return nil, err
	}
	return &APIKeyWithRaw{
		ID: key.ID, Name: key.Name, Prefix: key.Prefix,
		Key: raw, ExpiresAt: key.ExpiresAt,
	}, nil
}
