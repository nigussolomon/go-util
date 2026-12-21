package goauth

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
)

// TelegramOptions configures Telegram Mini App authentication.
// Bot credentials are resolved by the application through Verifier. go-auth
// never accepts or stores Telegram bot tokens.
type TelegramOptions struct {
	Verifier            TelegramVerifier
	InitDataTTLSeconds  int
	LinkTokenTTLSeconds int
}

// TelegramVerifier resolves the bot through go-bot and verifies Telegram Mini
// App initData. Implementations must bind verification to an enabled bot and
// decrypt the bot token only inside go-bot.
type TelegramVerifier interface {
	VerifyInitData(ctx context.Context, botID, initData string) (*TelegramIdentity, error)
}

// TelegramAccount links one verified Telegram identity to one consumer user.
// Raw initData and bot tokens are never persisted.
type TelegramAccount struct {
	ID             uint       `gorm:"primaryKey" json:"-"`
	UserID         string     `gorm:"index;uniqueIndex:idx_telegram_identity,priority:1;size:128" json:"-"`
	BotID          string     `gorm:"index;uniqueIndex:idx_telegram_identity,priority:2;size:128" json:"botId"`
	TelegramUserID string     `gorm:"uniqueIndex:idx_telegram_identity,priority:3;size:128" json:"telegramUserId"`
	Username       string     `gorm:"size:64" json:"username,omitempty"`
	FirstName      string     `gorm:"size:128" json:"firstName,omitempty"`
	LastName       string     `gorm:"size:128" json:"lastName,omitempty"`
	AuthDate       time.Time  `json:"authDate"`
	LinkedAt       time.Time  `json:"linkedAt"`
	RevokedAt      *time.Time `gorm:"index" json:"-"`
}

func (TelegramAccount) TableName() string { return "telegram_accounts" }

// TelegramIdentity is the verified subset of Telegram initData.
type TelegramIdentity struct {
	BotID          string
	TelegramUserID string
	Username       string
	FirstName      string
	LastName       string
	AuthDate       time.Time
}

type telegramLinkClaims struct {
	BotID          string `json:"botId"`
	TelegramUserID string `json:"telegramUserId"`
	Username       string `json:"username,omitempty"`
	FirstName      string `json:"firstName,omitempty"`
	LastName       string `json:"lastName,omitempty"`
	AuthDate       int64  `json:"authDate"`
	ExpiresAt      int64  `json:"exp"`
}

// SetTelegramVerifier enables Telegram Mini App auth after construction. This
// is used by applications that compose go-bot and go-auth without making
// go-auth import go-bot or receive plaintext bot tokens.
func (s *Service) SetTelegramVerifier(verifier TelegramVerifier, initTTL, linkTTL int) {
	if verifier == nil {
		s.opts.Telegram = nil
		return
	}
	if initTTL <= 0 {
		initTTL = 300
	}
	if linkTTL <= 0 {
		linkTTL = 300
	}
	s.opts.Telegram = &TelegramOptions{
		Verifier:            verifier,
		InitDataTTLSeconds:  initTTL,
		LinkTokenTTLSeconds: linkTTL,
	}
}

func (s *Service) telegramEnabled() bool {
	return s.opts.Telegram != nil && s.opts.Telegram.Verifier != nil
}

// VerifyTelegramInitData delegates credential resolution and HMAC verification
// to the application composition seam backed by go-bot. go-auth never accepts
// or stores Telegram bot tokens.
func (s *Service) VerifyTelegramInitData(ctx context.Context, botID, initData string) (*TelegramIdentity, error) {
	if !s.telegramEnabled() {
		return nil, errors.New("goauth: Telegram Mini App login is not configured")
	}
	if len(initData) == 0 || len(initData) > 16<<10 {
		return nil, errors.New("goauth: invalid Telegram initData")
	}
	if botID == "" {
		return nil, errors.New("goauth: botId is required")
	}
	return s.opts.Telegram.Verifier.VerifyInitData(ctx, botID, initData)
}

func (s *Service) createTelegramLinkToken(identity *TelegramIdentity) (string, error) {
	if identity == nil {
		return "", errors.New("goauth: missing Telegram identity")
	}
	ttl := s.opts.Telegram.LinkTokenTTLSeconds
	if ttl <= 0 {
		ttl = 300
	}
	claims := telegramLinkClaims{
		BotID:          identity.BotID,
		TelegramUserID: identity.TelegramUserID,
		Username:       identity.Username,
		FirstName:      identity.FirstName,
		LastName:       identity.LastName,
		AuthDate:       identity.AuthDate.Unix(),
		ExpiresAt:      time.Now().Add(time.Duration(ttl) * time.Second).Unix(),
	}
	payload, err := json.Marshal(claims)
	if err != nil {
		return "", err
	}
	body := base64.RawURLEncoding.EncodeToString(payload)
	mac := hmac.New(sha256.New, []byte(s.opts.JWTSecret))
	mac.Write([]byte(body))
	return body + "." + base64.RawURLEncoding.EncodeToString(mac.Sum(nil)), nil
}

func (s *Service) verifyTelegramLinkToken(token string) (*TelegramIdentity, error) {
	if token == "" {
		return nil, errors.New("goauth: missing Telegram link token")
	}
	parts := strings.Split(token, ".")
	if len(parts) != 2 {
		return nil, errors.New("goauth: invalid Telegram link token")
	}
	provided, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return nil, errors.New("goauth: invalid Telegram link token")
	}
	mac := hmac.New(sha256.New, []byte(s.opts.JWTSecret))
	mac.Write([]byte(parts[0]))
	if !hmac.Equal(provided, mac.Sum(nil)) {
		return nil, errors.New("goauth: invalid Telegram link token")
	}
	payload, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil {
		return nil, errors.New("goauth: invalid Telegram link token")
	}
	var claims telegramLinkClaims
	if err := json.Unmarshal(payload, &claims); err != nil {
		return nil, errors.New("goauth: invalid Telegram link token")
	}
	if claims.BotID == "" || claims.TelegramUserID == "" || claims.ExpiresAt < time.Now().Unix() {
		return nil, errors.New("goauth: expired Telegram link token")
	}
	return &TelegramIdentity{
		BotID:          claims.BotID,
		TelegramUserID: claims.TelegramUserID,
		Username:       claims.Username,
		FirstName:      claims.FirstName,
		LastName:       claims.LastName,
		AuthDate:       time.Unix(claims.AuthDate, 0).UTC(),
	}, nil
}

// findTelegramUser resolves a verified Telegram identity to a consumer user.
func (s *Service) findTelegramUser(ctx *gin.Context, botID, telegramUserID string) (any, error) {
	var account TelegramAccount
	db := s.dbWithContext(ctx)
	if err := db.Where("bot_id = ? AND telegram_user_id = ? AND revoked_at IS NULL", botID, telegramUserID).First(&account).Error; err != nil {
		return nil, err
	}
	user := s.schema.newUser()
	if err := db.Where(s.schema.pkDBName+" = ?", account.UserID).First(user).Error; err != nil {
		return nil, err
	}
	return user, nil
}
