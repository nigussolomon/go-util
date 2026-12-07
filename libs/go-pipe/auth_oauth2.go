package gopipe

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

// oauth2Provider implements the client-credentials grant: it fetches a token from
// TokenURL using client id/secret and caches it until shortly before expiry, then
// refreshes. Token material is resolved from Secrets via refs.
type oauth2Provider struct {
	clientID        string
	clientSecretRef string
	tokenURL        string
	scope           string

	secrets Secrets

	mu         sync.Mutex
	token      string
	expiresAt  time.Time
	httpClient *http.Client
}

type oauth2TokenResponse struct {
	AccessToken string `json:"access_token"`
	TokenType   string `json:"token_type"`
	ExpiresIn   int    `json:"expires_in"`
}

func newOAuth2Provider(cfg *AuthConfig, secrets Secrets) (*oauth2Provider, error) {
	if cfg.TokenURL == "" || cfg.ClientID == "" || cfg.ClientSecretRef == "" {
		return nil, errAuthMissing
	}
	return &oauth2Provider{
		clientID:        cfg.ClientID,
		clientSecretRef: cfg.ClientSecretRef,
		tokenURL:        cfg.TokenURL,
		scope:           cfg.Scope,
		secrets:         secrets,
		httpClient:      &http.Client{Timeout: 15 * time.Second},
	}, nil
}

func (p *oauth2Provider) Validate(ctx context.Context) error {
	if _, err := p.secrets.Get(ctx, p.clientSecretRef); err != nil {
		return err
	}
	return nil
}

func (p *oauth2Provider) Authenticate(ctx context.Context, req *http.Request) error {
	tok, err := p.obtainToken(ctx)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+tok)
	return nil
}

func (p *oauth2Provider) Refresh(ctx context.Context) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.fetchLocked(ctx)
}

// obtainToken returns a valid cached token or fetches a new one.
func (p *oauth2Provider) obtainToken(ctx context.Context) (string, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.token != "" && time.Now().Before(p.expiresAt.Add(-30*time.Second)) {
		return p.token, nil
	}
	if err := p.fetchLocked(ctx); err != nil {
		return "", err
	}
	return p.token, nil
}

func (p *oauth2Provider) fetchLocked(ctx context.Context) error {
	secret, err := p.secrets.Get(ctx, p.clientSecretRef)
	if err != nil {
		return err
	}
	form := url.Values{}
	form.Set("grant_type", "client_credentials")
	form.Set("client_id", p.clientID)
	form.Set("client_secret", string(secret))
	if p.scope != "" {
		form.Set("scope", p.scope)
	}
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, p.tokenURL, strings.NewReader(form.Encode()))
	if err != nil {
		return err
	}
	httpReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := p.httpClient.Do(httpReq)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("oauth2 token endpoint returned %d", resp.StatusCode)
	}
	var tr oauth2TokenResponse
	if err := json.NewDecoder(resp.Body).Decode(&tr); err != nil {
		return err
	}
	if tr.AccessToken == "" {
		return fmt.Errorf("oauth2 token response missing access_token")
	}
	p.token = tr.AccessToken
	expiry := time.Duration(tr.ExpiresIn) * time.Second
	if expiry == 0 {
		expiry = time.Hour
	}
	p.expiresAt = time.Now().Add(expiry)
	return nil
}
