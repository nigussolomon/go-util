package goauth

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/golang-jwt/jwt/v5"
	goerror "github.com/nigussolomon/go-util/libs/go-error"
	"golang.org/x/crypto/bcrypt"
)

// TokenClaims is the JWT payload. Nonce is stored as a keyed HMAC-SHA256 digest
// (legacy bcrypt hashes remain accepted on verify) either on the user row
// (single-session) or on a Session row (multi-session), enabling token rotation
// and logout invalidation. Sid is set only in multi-session mode and identifies
// the owning Session row.
type TokenClaims struct {
	UserID              string           `json:"uid"`
	Type                string           `json:"typ"` // "access" | "refresh" | "onboarding"
	Nonce               string           `json:"nonce"`
	Sid                 string           `json:"sid,omitempty"`
	Purpose             string           `json:"purp,omitempty"`
	Act                 string           `json:"act,omitempty"`
	Portal              string           `json:"portal,omitempty"`
	ImpersonationExpiry *jwt.NumericDate `json:"impexp,omitempty"`
	jwt.RegisteredClaims
}

// Tokens is the auth token pair returned to clients.
type Tokens struct {
	AccessToken  string `json:"accessToken"`
	RefreshToken string `json:"refreshToken"`
	TokenType    string `json:"tokenType"`
	ExpiresIn    int64  `json:"expiresIn"`
}

func (s *Service) issueTokens(user any) (Tokens, error) {
	if s.multiSession() {
		return s.issueSessionTokens(user)
	}

	userID := fmt.Sprint(s.schema.primaryKey(user))
	accessNonce, err := randomNonce()
	if err != nil {
		return Tokens{}, err
	}
	refreshNonce, err := randomNonce()
	if err != nil {
		return Tokens{}, err
	}

	tokens, err := s.signTokens(userID, accessNonce, refreshNonce, "")
	if err != nil {
		return Tokens{}, err
	}

	accessHash := s.hashNonce(accessNonce)
	refreshHash := s.hashNonce(refreshNonce)
	if err := s.schema.setString(user, s.accessGoName, accessHash); err != nil {
		return Tokens{}, err
	}
	if err := s.schema.setString(user, s.refreshGoName, refreshHash); err != nil {
		return Tokens{}, err
	}
	if err := s.db.Save(user).Error; err != nil {
		return Tokens{}, err
	}

	return tokens, nil
}

// signTokens builds and signs the access/refresh JWT pair for a user. sid is empty
// in single-session mode and the owning Session id (as a string) in multi-session
// mode.
func (s *Service) signTokens(userID, accessNonce, refreshNonce, sid string) (Tokens, error) {
	now := time.Now().UTC()
	accessClaims := TokenClaims{
		UserID: userID,
		Type:   "access",
		Nonce:  accessNonce,
		Sid:    sid,
		RegisteredClaims: jwt.RegisteredClaims{
			IssuedAt:  jwt.NewNumericDate(now),
			ExpiresAt: jwt.NewNumericDate(now.Add(s.opts.ExpiresIn)),
		},
	}
	refreshClaims := TokenClaims{
		UserID: userID,
		Type:   "refresh",
		Nonce:  refreshNonce,
		Sid:    sid,
		RegisteredClaims: jwt.RegisteredClaims{
			IssuedAt:  jwt.NewNumericDate(now),
			ExpiresAt: jwt.NewNumericDate(now.Add(s.opts.RefreshTokenExpiresIn)),
		},
	}

	accessToken, err := jwt.NewWithClaims(jwt.SigningMethodHS256, accessClaims).SignedString([]byte(s.opts.JWTSecret))
	if err != nil {
		return Tokens{}, err
	}
	refreshToken, err := jwt.NewWithClaims(jwt.SigningMethodHS256, refreshClaims).SignedString([]byte(s.opts.RefreshTokenSecret))
	if err != nil {
		return Tokens{}, err
	}

	return Tokens{
		AccessToken:  accessToken,
		RefreshToken: refreshToken,
		TokenType:    "Bearer",
		ExpiresIn:    int64(s.opts.ExpiresIn.Seconds()),
	}, nil
}

// issueSessionTokens creates a new Session row and signs a token pair bound to it.
func (s *Service) issueSessionTokens(user any) (Tokens, error) {
	userID := fmt.Sprint(s.schema.primaryKey(user))
	accessNonce, err := randomNonce()
	if err != nil {
		return Tokens{}, err
	}
	refreshNonce, err := randomNonce()
	if err != nil {
		return Tokens{}, err
	}
	accessHash := s.hashNonce(accessNonce)
	refreshHash := s.hashNonce(refreshNonce)

	now := time.Now().UTC()
	session := &Session{
		UserID:      userID,
		AccessHash:  accessHash,
		RefreshHash: refreshHash,
		ExpiresAt:   now.Add(s.opts.RefreshTokenExpiresIn),
		CreatedAt:   now,
	}
	// Opportunistic housekeeping: drop expired / long-revoked rows before adding
	// a new one so the sessions table cannot grow without bound.
	s.pruneSessions(userID)
	if err := s.db.Create(session).Error; err != nil {
		return Tokens{}, err
	}
	if err := s.enforceSessionLimit(userID); err != nil {
		return Tokens{}, err
	}

	return s.signTokens(userID, accessNonce, refreshNonce, fmt.Sprint(session.ID))
}

// pruneSessions deletes expired and long-revoked sessions for one user. Revoked
// rows are kept for one refresh TTL as an audit trail, then removed.
func (s *Service) pruneSessions(userID string) {
	now := time.Now().UTC()
	revokedCutoff := now.Add(-s.opts.RefreshTokenExpiresIn)
	_ = s.db.Where("user_id = ? AND (expires_at < ? OR (revoked_at IS NOT NULL AND revoked_at < ?))",
		userID, now, revokedCutoff).Delete(&Session{}).Error
}

// PruneSessions deletes all expired and long-revoked sessions across every user.
// Intended for periodic maintenance (e.g. a cron job); returns the rows removed.
func (s *Service) PruneSessions() (int64, error) {
	now := time.Now().UTC()
	revokedCutoff := now.Add(-s.opts.RefreshTokenExpiresIn)
	result := s.db.Where("expires_at < ? OR (revoked_at IS NOT NULL AND revoked_at < ?)", now, revokedCutoff).Delete(&Session{})
	return result.RowsAffected, result.Error
}

// enforceSessionLimit revokes the oldest sessions beyond Session.MaxSessions (no-op
// when the limit is zero/unlimited).
func (s *Service) enforceSessionLimit(userID string) error {
	max := s.opts.Session.MaxSessions
	if max <= 0 {
		return nil
	}
	var count int64
	if err := s.db.Model(&Session{}).Where("user_id = ? AND revoked_at IS NULL", userID).Count(&count).Error; err != nil {
		return err
	}
	if count <= int64(max) {
		return nil
	}
	var excessIDs []uint
	if err := s.db.Model(&Session{}).
		Where("user_id = ? AND revoked_at IS NULL", userID).
		Order("id ASC").Limit(int(count-int64(max))).
		Pluck("id", &excessIDs).Error; err != nil {
		return err
	}
	if len(excessIDs) == 0 {
		return nil
	}
	now := time.Now().UTC()
	return s.db.Model(&Session{}).Where("id IN ?", excessIDs).Update("revoked_at", &now).Error
}

// validateToken verifies the signature, type, expiry, and the nonce stored on
// the user row (single-session) or Session row (multi-session). It returns the
// claims and the loaded user.
func (s *Service) validateToken(raw, expectedType string) (*TokenClaims, any, error) {
	claims, err := s.parseToken(raw, expectedType)
	if err != nil {
		return nil, nil, err
	}
	if s.multiSession() {
		return s.validateSessionToken(claims, expectedType)
	}

	user := s.schema.newUser()
	id := s.schema.convertID(claims.UserID)
	if err := s.db.Where(s.schema.pkDBName+" = ?", id).First(user).Error; err != nil {
		return nil, nil, err
	}
	if s.opts.Verification != nil && s.opts.Verification.Enabled {
		verifiedField, _, _, _, _, _, _ := s.verificationFields()
		if !s.schema.boolField(user, verifiedField) {
			return nil, nil, errInvalidToken
		}
	}
	if !s.isActive(user) {
		return nil, nil, errInvalidToken
	}

	fieldName := s.accessGoName
	if expectedType == "refresh" {
		fieldName = s.refreshGoName
	}
	storedHash := s.schema.stringField(user, fieldName)
	if storedHash == "" {
		return nil, nil, errInvalidToken
	}
	if !s.nonceMatches(storedHash, claims.Nonce) {
		return nil, nil, errInvalidToken
	}
	return claims, user, nil
}

// validateSessionToken validates a multi-session token against its Session row.
func (s *Service) validateSessionToken(claims *TokenClaims, expectedType string) (*TokenClaims, any, error) {
	if claims.Sid == "" {
		return nil, nil, errInvalidToken
	}
	sid, err := strconv.ParseUint(claims.Sid, 10, 64)
	if err != nil {
		return nil, nil, errInvalidToken
	}
	var session Session
	if err := s.db.Where("id = ? AND user_id = ?", uint(sid), claims.UserID).First(&session).Error; err != nil {
		return nil, nil, errInvalidToken
	}
	if session.RevokedAt != nil {
		return nil, nil, errInvalidToken
	}
	hash := session.AccessHash
	if expectedType == "refresh" {
		hash = session.RefreshHash
	}
	if hash == "" {
		return nil, nil, errInvalidToken
	}
	if !s.nonceMatches(hash, claims.Nonce) {
		return nil, nil, errInvalidToken
	}

	user := s.schema.newUser()
	id := s.schema.convertID(claims.UserID)
	if err := s.db.Where(s.schema.pkDBName+" = ?", id).First(user).Error; err != nil {
		return nil, nil, err
	}
	if s.opts.Verification != nil && s.opts.Verification.Enabled {
		verifiedField, _, _, _, _, _, _ := s.verificationFields()
		if !s.schema.boolField(user, verifiedField) {
			return nil, nil, errInvalidToken
		}
	}
	if !s.isActive(user) {
		return nil, nil, errInvalidToken
	}
	return claims, user, nil
}

// rotateSession issues a fresh access/refresh pair for an existing multi-session
// Session, keeping the same sid so the other sessions are unaffected. The update
// is a compare-and-swap on the refresh hash: a concurrent or replayed refresh
// using the same token cannot rotate twice.
func (s *Service) rotateSession(claims *TokenClaims) (Tokens, error) {
	sid, err := strconv.ParseUint(claims.Sid, 10, 64)
	if err != nil {
		return Tokens{}, errInvalidToken
	}
	var session Session
	if err := s.db.Where("id = ? AND user_id = ?", uint(sid), claims.UserID).First(&session).Error; err != nil {
		return Tokens{}, errInvalidToken
	}
	if session.RevokedAt != nil {
		return Tokens{}, errInvalidToken
	}
	// Re-verify the presented nonce against the hash we are about to swap. If a
	// validly signed refresh token fails nonce match on an active session, assume
	// token reuse/theft and revoke the session immediately.
	if !s.nonceMatches(session.RefreshHash, claims.Nonce) {
		now := time.Now().UTC()
		_ = s.db.Model(&Session{}).
			Where("id = ? AND user_id = ? AND revoked_at IS NULL", uint(sid), claims.UserID).
			Update("revoked_at", &now).Error
		return Tokens{}, errInvalidToken
	}

	accessNonce, err := randomNonce()
	if err != nil {
		return Tokens{}, err
	}
	refreshNonce, err := randomNonce()
	if err != nil {
		return Tokens{}, err
	}
	accessHash := s.hashNonce(accessNonce)
	refreshHash := s.hashNonce(refreshNonce)

	now := time.Now().UTC()
	result := s.db.Model(&Session{}).
		Where("id = ? AND user_id = ? AND refresh_hash = ? AND revoked_at IS NULL",
			uint(sid), claims.UserID, session.RefreshHash).
		Updates(map[string]any{
			"access_hash":  accessHash,
			"refresh_hash": refreshHash,
			"last_used_at": &now,
			"expires_at":   now.Add(s.opts.RefreshTokenExpiresIn),
		})
	if result.Error != nil {
		return Tokens{}, result.Error
	}
	if result.RowsAffected == 0 {
		// Another request rotated or revoked this session first.
		return Tokens{}, errInvalidToken
	}

	return s.signTokens(claims.UserID, accessNonce, refreshNonce, claims.Sid)
}

// rotateSingleSession is the compare-and-swap counterpart for single-session
// mode: it only overwrites the user-row nonces if the validated refresh hash is
// still current, so two concurrent refreshes of the same token cannot both win.
func (s *Service) rotateSingleSession(claims *TokenClaims, user any) (Tokens, error) {
	oldRefreshHash := s.schema.stringField(user, s.refreshGoName)
	if oldRefreshHash == "" {
		return Tokens{}, errInvalidToken
	}

	accessNonce, err := randomNonce()
	if err != nil {
		return Tokens{}, err
	}
	refreshNonce, err := randomNonce()
	if err != nil {
		return Tokens{}, err
	}
	accessHash := s.hashNonce(accessNonce)
	refreshHash := s.hashNonce(refreshNonce)
	tokens, err := s.signTokens(claims.UserID, accessNonce, refreshNonce, "")
	if err != nil {
		return Tokens{}, err
	}

	result := s.db.Model(s.schema.newUser()).
		Where(s.schema.pkDBName+" = ? AND "+s.schema.column(s.refreshGoName)+" = ?",
			s.schema.convertID(claims.UserID), oldRefreshHash).
		Updates(map[string]any{
			s.schema.column(s.accessGoName):  accessHash,
			s.schema.column(s.refreshGoName): refreshHash,
		})
	if result.Error != nil {
		return Tokens{}, result.Error
	}
	if result.RowsAffected == 0 {
		return Tokens{}, errInvalidToken
	}
	return tokens, nil
}

// multiSession reports whether multi-session mode is enabled.
func (s *Service) multiSession() bool {
	return s.opts.Session != nil && s.opts.Session.Multi
}

// revokeAllSessions marks every non-revoked session for the user as revoked.
func (s *Service) revokeAllSessions(userID string) error {
	now := time.Now().UTC()
	return s.db.Model(&Session{}).Where("user_id = ? AND revoked_at IS NULL", userID).Update("revoked_at", &now).Error
}

// revokeSession revokes the single session identified by sid for the user.
func (s *Service) revokeSession(userID, sid string) error {
	if sid == "" {
		return nil
	}
	id, err := strconv.ParseUint(sid, 10, 64)
	if err != nil {
		return nil
	}
	now := time.Now().UTC()
	return s.db.Model(&Session{}).Where("id = ? AND user_id = ?", uint(id), userID).Update("revoked_at", &now).Error
}

// invalidateAllSessions persists any pending user field changes (e.g. a new
// password) and invalidates every session. Single-session clears the user-row
// nonces; multi-session revokes all session rows.
func (s *Service) invalidateAllSessions(user any) error {
	if s.multiSession() {
		if err := s.db.Save(user).Error; err != nil {
			return err
		}
		return s.revokeAllSessions(fmt.Sprint(s.schema.primaryKey(user)))
	}
	return s.clearTokens(user)
}

func (s *Service) parseToken(raw, expectedType string) (*TokenClaims, error) {
	claims := &TokenClaims{}
	token, err := jwt.ParseWithClaims(raw, claims, func(token *jwt.Token) (any, error) {
		if _, ok := token.Method.(*jwt.SigningMethodHMAC); !ok {
			return nil, errors.New("unexpected signing method")
		}
		parsed, ok := token.Claims.(*TokenClaims)
		if !ok {
			return nil, errors.New("invalid claims")
		}
		if parsed.Type == "refresh" {
			return []byte(s.opts.RefreshTokenSecret), nil
		}
		return []byte(s.opts.JWTSecret), nil
	}, jwt.WithValidMethods([]string{"HS256"}), jwt.WithExpirationRequired())
	if err != nil || !token.Valid {
		return nil, errInvalidToken
	}
	if claims.Type != expectedType {
		return nil, errInvalidToken
	}
	return claims, nil
}

// clearTokens invalidates both sessions by clearing the stored nonce hashes.
func (s *Service) clearTokens(user any) error {
	if err := s.schema.setString(user, s.accessGoName, ""); err != nil {
		return err
	}
	if err := s.schema.setString(user, s.refreshGoName, ""); err != nil {
		return err
	}
	return s.db.Save(user).Error
}

var errInvalidToken = errors.New("invalid token")

func randomNonce() (string, error) {
	bytes := make([]byte, 32)
	if _, err := rand.Read(bytes); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(bytes), nil
}

func (s *Service) hashNonce(nonce string) string {
	return hashHighEntropyToken("goauth:nonce:"+s.opts.JWTSecret, nonce)
}

func (s *Service) nonceMatches(storedHash, nonce string) bool {
	if storedHash == "" {
		return false
	}
	if strings.HasPrefix(storedHash, "$2a$") || strings.HasPrefix(storedHash, "$2b$") || strings.HasPrefix(storedHash, "$2y$") {
		return bcrypt.CompareHashAndPassword([]byte(storedHash), []byte(nonce)) == nil
	}
	expected := s.hashNonce(nonce)
	return subtle.ConstantTimeCompare([]byte(storedHash), []byte(expected)) == 1
}

func hashPassword(password string) (string, error) {
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		if errors.Is(err, bcrypt.ErrPasswordTooLong) {
			return "", goerror.Keyed(http.StatusBadRequest, goerror.ValidationFailed, nil)
		}
		return "", err
	}
	return string(hash), nil
}

func checkPassword(hash, password string) bool {
	return bcrypt.CompareHashAndPassword([]byte(hash), []byte(password)) == nil
}

// dummyPasswordHash is a precomputed bcrypt hash used to equalize the cost of a
// login attempt for an unknown or unverified identifier, so timing cannot reveal
// whether an account exists (user-enumeration defense). It is computed once at
// package init; if bcrypt somehow fails to produce it we simply skip the equalizer.
var dummyPasswordHash = func() string {
	hash, err := bcrypt.GenerateFromPassword([]byte("goauth-timing-equalizer"), bcrypt.DefaultCost)
	if err != nil {
		return ""
	}
	return string(hash)
}()

// equalizeLoginTiming burns one bcrypt comparison regardless of outcome, so the
// unknown-identifier and unverified-identifier fast paths take ~as long as a real
// password comparison. This removes the timing oracle that otherwise distinguishes
// "user not found" (µs) from "wrong password" (~100ms).
func equalizeLoginTiming(password string) {
	if dummyPasswordHash == "" {
		return
	}
	_ = bcrypt.CompareHashAndPassword([]byte(dummyPasswordHash), []byte(password))
}
