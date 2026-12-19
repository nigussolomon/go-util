package goauth

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const (
	oauthStateCookie      = "gopipe_oauth_state"
	oauthStateTTL         = 600
	maxOAuthResponseBytes = 1 << 20
)

var oauthHTTPClient = &http.Client{Timeout: 10 * time.Second}

// GoogleOptions configures Google OIDC sign-in. Empty credentials disable the
// provider, so generated projects can ship with placeholders.
type GoogleOptions struct {
	ClientID     string
	ClientSecret string
	RedirectURL  string
	ClientURL    string
	Scopes       []string
}

type OAuthOptions struct {
	Google *GoogleOptions
}

// OAuthAccount links a provider identity to a consumer user. Only the provider
// identifier is stored — no provider access/refresh tokens are persisted.
type OAuthAccount struct {
	ID             uint      `gorm:"primaryKey" json:"id"`
	UserID         string    `gorm:"index;uniqueIndex:idx_provider_identity" json:"-"`
	Provider       string    `gorm:"uniqueIndex:idx_provider_identity" json:"provider"`
	ProviderUserID string    `gorm:"uniqueIndex:idx_provider_identity" json:"-"`
	Email          string    `json:"email"`
	CreatedAt      time.Time `json:"createdAt"`
}

func (OAuthAccount) TableName() string { return "oauth_accounts" }

type OAuthConnection struct {
	Provider string `json:"provider"`
	Email    string `json:"email"`
}

type googleTokenResponse struct {
	AccessToken string `json:"access_token"`
	TokenType   string `json:"token_type"`
	ExpiresIn   int    `json:"expires_in"`
}

type googleUserInfo struct {
	ID            string `json:"id"`
	Email         string `json:"email"`
	VerifiedEmail bool   `json:"verified_email"`
	Name          string `json:"name"`
}

func (s *Service) googleEnabled() bool {
	return s.opts.OAuth != nil && s.opts.OAuth.Google != nil &&
		s.opts.OAuth.Google.ClientID != "" && s.opts.OAuth.Google.ClientSecret != ""
}

func (s *Service) googleScopes() []string {
	scopes := s.opts.OAuth.Google.Scopes
	if len(scopes) == 0 {
		return []string{"openid", "email", "profile"}
	}
	return scopes
}

func (s *Service) googleAuthURL(state string) string {
	opts := s.opts.OAuth.Google
	query := url.Values{}
	query.Set("client_id", opts.ClientID)
	query.Set("redirect_uri", opts.RedirectURL)
	query.Set("response_type", "code")
	query.Set("scope", strings.Join(s.googleScopes(), " "))
	query.Set("state", state)
	query.Set("access_type", "online")
	return "https://accounts.google.com/o/oauth2/v2/auth?" + query.Encode()
}

func (s *Service) exchangeGoogleCode(ctx context.Context, code string) (string, error) {
	opts := s.opts.OAuth.Google
	form := url.Values{}
	form.Set("client_id", opts.ClientID)
	form.Set("client_secret", opts.ClientSecret)
	form.Set("code", code)
	form.Set("grant_type", "authorization_code")
	form.Set("redirect_uri", opts.RedirectURL)

	req, err := http.NewRequestWithContext(ctx, http.MethodPost,
		"https://oauth2.googleapis.com/token", strings.NewReader(form.Encode()))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	response, err := oauthHTTPClient.Do(req)
	if err != nil {
		return "", err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return "", fmt.Errorf("goauth: google token exchange returned %d", response.StatusCode)
	}
	var result googleTokenResponse
	if err := json.NewDecoder(io.LimitReader(response.Body, maxOAuthResponseBytes)).Decode(&result); err != nil {
		return "", err
	}
	if result.AccessToken == "" {
		return "", fmt.Errorf("goauth: google token exchange returned no access token")
	}
	return result.AccessToken, nil
}

func (s *Service) googleUser(ctx context.Context, accessToken string) (googleUserInfo, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet,
		"https://www.googleapis.com/oauth2/v2/userinfo", nil)
	if err != nil {
		return googleUserInfo{}, err
	}
	req.Header.Set("Authorization", "Bearer "+accessToken)
	response, err := oauthHTTPClient.Do(req)
	if err != nil {
		return googleUserInfo{}, err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return googleUserInfo{}, fmt.Errorf("goauth: google userinfo returned %d", response.StatusCode)
	}
	var info googleUserInfo
	if err := json.NewDecoder(io.LimitReader(response.Body, maxOAuthResponseBytes)).Decode(&info); err != nil {
		return googleUserInfo{}, err
	}
	return info, nil
}

// linkOAuthUser finds a user by the verified provider email, or creates a
// plain unprivileged user when none exists. It never assigns admin roles.
func (s *Service) linkOAuthUser(info googleUserInfo) (any, error) {
	user, err := s.findByIdentifier(info.Email)
	if err != nil {
		user = s.schema.newUser()
		if err := s.schema.setString(user, s.identifierGoName, info.Email); err != nil {
			return nil, err
		}
		password, err := randomToken(48)
		if err != nil {
			return nil, err
		}
		hash, err := hashPassword(password)
		if err != nil {
			return nil, err
		}
		if err := s.schema.setString(user, s.passkeyGoName, hash); err != nil {
			return nil, err
		}
		if name, ok := s.schema.resolve("Name"); ok {
			_ = s.schema.setString(user, name, info.Name)
		}
		verifiedField := "is_verified"
		if s.opts.Verification != nil && s.opts.Verification.VerifiedField != "" {
			verifiedField = s.opts.Verification.VerifiedField
		}
		if resolved, ok := s.schema.resolve(verifiedField); ok {
			_ = s.schema.setBool(user, resolved, true)
		}
		activeField := "is_active"
		if s.opts.UserManagement != nil && s.opts.UserManagement.ActiveField != "" {
			activeField = s.opts.UserManagement.ActiveField
		}
		if resolved, ok := s.schema.resolve(activeField); ok {
			_ = s.schema.setBool(user, resolved, true)
		}
		if err := s.db.Create(user).Error; err != nil {
			return nil, err
		}
	}
	userID := fmt.Sprint(s.schema.primaryKey(user))
	account := OAuthAccount{
		UserID: userID, Provider: "google", ProviderUserID: info.ID, Email: info.Email,
	}
	var existing OAuthAccount
	err = s.db.Where("provider = ? AND provider_user_id = ?", "google", info.ID).First(&existing).Error
	if err == nil {
		account.ID = existing.ID
		return user, s.db.Save(&account).Error
	}
	return user, s.db.Create(&account).Error
}

func (s *Service) OAuthConnections(userID string) []OAuthConnection {
	var rows []OAuthAccount
	connections := []OAuthConnection{}
	if err := s.db.Where("user_id = ?", userID).Find(&rows).Error; err != nil {
		return connections
	}
	for _, row := range rows {
		connections = append(connections, OAuthConnection{Provider: row.Provider, Email: row.Email})
	}
	return connections
}

func (s *Service) UnlinkOAuth(userID, provider string) error {
	return s.db.Where("user_id = ? AND provider = ?", userID, provider).Delete(&OAuthAccount{}).Error
}
