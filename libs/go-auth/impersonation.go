package goauth

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/golang-jwt/jwt/v5"
	goerror "github.com/nigussolomon/go-util/libs/go-error"
)

// ImpersonationOptions configures admin impersonation. A non-nil block with a
// key enables the feature; routes stay hidden otherwise.
type ImpersonationOptions struct {
	Enabled      bool
	Key          string
	TTL          time.Duration
	AdminURL     string
	CookieDomain string
}

// Impersonation stores the admin's encrypted session while a user is being
// impersonated. Only ciphertext is persisted.
type Impersonation struct {
	ID              uint       `gorm:"primaryKey" json:"id"`
	ActorID         string     `gorm:"index" json:"-"`
	TargetID        string     `gorm:"index" json:"-"`
	Portal          string     `json:"portal"`
	EncryptedTokens string     `json:"-"`
	ExpiresAt       time.Time  `json:"-"`
	CreatedAt       time.Time  `json:"createdAt"`
	RevokedAt       *time.Time `json:"-"`
}

func (Impersonation) TableName() string { return "impersonations" }

type ImpersonationStatus struct {
	Active    bool   `json:"active"`
	ActorID   string `json:"actorId"`
	TargetID  string `json:"targetId"`
	Portal    string `json:"portal"`
	ExpiresAt string `json:"expiresAt"`
}

func (s *Service) impersonationEnabled() bool {
	return s.opts.Impersonation != nil && s.opts.Impersonation.Enabled &&
		s.opts.Impersonation.Key != ""
}

func (s *Service) impersonationTTL() time.Duration {
	if s.opts.Impersonation != nil && s.opts.Impersonation.TTL > 0 {
		return s.opts.Impersonation.TTL
	}
	return 15 * time.Minute
}

func (s *Service) impersonationKey() []byte {
	sum := sha256.Sum256([]byte(s.opts.Impersonation.Key))
	return sum[:]
}

func (s *Service) encryptTokens(tokens Tokens) (string, error) {
	block, err := aes.NewCipher(s.impersonationKey())
	if err != nil {
		return "", err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", err
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return "", err
	}
	plaintext := []byte(tokens.AccessToken + "\n" + tokens.RefreshToken)
	sealed := gcm.Seal(nonce, nonce, plaintext, nil)
	return base64.StdEncoding.EncodeToString(sealed), nil
}

func (s *Service) decryptTokens(encoded string) (Tokens, error) {
	data, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil {
		return Tokens{}, err
	}
	block, err := aes.NewCipher(s.impersonationKey())
	if err != nil {
		return Tokens{}, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return Tokens{}, err
	}
	if len(data) < gcm.NonceSize() {
		return Tokens{}, errors.New("goauth: invalid impersonation session")
	}
	plain, err := gcm.Open(nil, data[:gcm.NonceSize()], data[gcm.NonceSize():], nil)
	if err != nil {
		return Tokens{}, err
	}
	parts := strings.SplitN(string(plain), "\n", 2)
	if len(parts) != 2 {
		return Tokens{}, errors.New("goauth: invalid impersonation session")
	}
	return Tokens{AccessToken: parts[0], RefreshToken: parts[1], TokenType: "Bearer", ExpiresIn: 3600}, nil
}

func (s *Service) activeImpersonation(targetID string) (*Impersonation, error) {
	var row Impersonation
	err := s.db.Where("target_id = ? AND revoked_at IS NULL AND expires_at > ?",
		targetID, time.Now().UTC()).First(&row).Error
	if err != nil {
		return nil, err
	}
	return &row, nil
}

// signImpersonationTokens mints a short-lived token for the target carrying
// the actor, portal and expiry claims. It never calls issueTokens, so the
// target's own session and MFA state are untouched.
func (s *Service) signImpersonationTokens(target any, actorID, portal, recordID string) (Tokens, error) {
	now := time.Now().UTC()
	expires := now.Add(s.impersonationTTL())
	nonce, err := randomNonce()
	if err != nil {
		return Tokens{}, err
	}
	claims := TokenClaims{
		UserID:              fmt.Sprint(s.schema.primaryKey(target)),
		Type:                "access",
		Nonce:               nonce,
		Sid:                 recordID,
		Act:                 actorID,
		Portal:              portal,
		ImpersonationExpiry: jwt.NewNumericDate(expires),
		RegisteredClaims: jwt.RegisteredClaims{
			IssuedAt:  jwt.NewNumericDate(now),
			ExpiresAt: jwt.NewNumericDate(expires),
		},
	}
	signed, err := jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString([]byte(s.opts.JWTSecret))
	if err != nil {
		return Tokens{}, err
	}
	return Tokens{AccessToken: signed, RefreshToken: "", TokenType: "Bearer", ExpiresIn: int64(s.impersonationTTL().Seconds())}, nil
}

// impersonationAuth resolves an impersonation token into a read-only AuthUser.
func (s *Service) impersonationAuth(raw string) (*AuthUser, bool) {
	if !s.impersonationEnabled() {
		return nil, false
	}
	claims, err := s.parseToken(raw, "access")
	if err != nil || claims.Act == "" || claims.Portal == "" {
		return nil, false
	}
	if claims.ImpersonationExpiry == nil || time.Now().After(claims.ImpersonationExpiry.Time) {
		return nil, false
	}
	var record Impersonation
	if err := s.db.First(&record, claims.Sid).Error; err != nil ||
		record.RevokedAt != nil || record.ActorID != claims.Act ||
		record.TargetID != claims.UserID ||
		record.Portal != claims.Portal || time.Now().After(record.ExpiresAt) {
		return nil, false
	}
	user := s.schema.newUser()
	if err := s.db.First(user, s.schema.pkDBName+" = ?", convertID(s.schema, claims.UserID)).Error; err != nil {
		return nil, false
	}
	if !s.isActive(user) {
		return nil, false
	}
	auth := &AuthUser{
		ID:             convertID(s.schema, claims.UserID),
		Identifier:     s.schema.stringField(user, s.identifierGoName),
		SessionID:      claims.Sid,
		Raw:            user,
		ImpersonatedBy: claims.Act,
		Portal:         claims.Portal,
	}
	resolved := s.ResolvePermissions(auth)
	auth.Permissions = readOnlyPermissions(resolved)
	return auth, true
}

func readOnlyPermissions(permissions []string) []string {
	result := []string{}
	for _, permission := range permissions {
		if permission == "admin.access" {
			continue
		}
		lower := strings.ToLower(permission)
		if strings.HasSuffix(lower, ".read") || strings.HasSuffix(lower, ".list") ||
			strings.HasSuffix(lower, ".view") {
			result = append(result, permission)
		}
	}
	return result
}

// Guard enforces the read-only and portal boundary for impersonated requests.
func (s *Service) Guard() gin.HandlerFunc {
	return func(c *gin.Context) {
		if s.allowImpersonated(c, CurrentUser(c)) {
			c.Next()
		}
	}
}

// allowImpersonated reports whether a request from an impersonated session is
// permitted, aborting with 403 when it is not.
func (s *Service) allowImpersonated(c *gin.Context, user *AuthUser) bool {
	if user == nil || user.ImpersonatedBy == "" {
		return true
	}
	if c.Request.Method != http.MethodGet && c.Request.Method != http.MethodHead &&
		!(c.Request.Method == http.MethodPost && strings.HasSuffix(c.Request.URL.Path, "/auth/impersonate/stop")) {
		c.Error(goerror.Keyed(http.StatusForbidden, goerror.AuthPermissionDenied, nil))
		c.Abort()
		return false
	}
	if expected := c.GetHeader("X-Portal-Id"); expected != "" && expected != user.Portal {
		c.Error(goerror.Keyed(http.StatusForbidden, goerror.AuthPermissionDenied, nil))
		c.Abort()
		return false
	}
	return true
}

// portalAllowsRoleType maps portals to the role types that may enter them.
// API roles never access a portal.
func portalAllowsRoleType(portal string, roleType RoleType) bool {
	if roleType == RoleTypeAPI {
		return false
	}
	switch portal {
	case "admin":
		return roleType == RoleTypeSystem
	case "web":
		return roleType == RoleTypeUser
	default:
		return false
	}
}
