package gopipe

import (
	"context"
	"net/http"
	"strings"
)

// apiKeyProvider attaches an API key (from AuthConfig.Ref) to a header or query
// param. Default header is X-API-Key.
type apiKeyProvider struct {
	keyRef  string
	header  string
	secrets Secrets
}

func newAPIKeyProvider(_ context.Context, cfg *AuthConfig, secrets Secrets) (*apiKeyProvider, error) {
	header := cfg.Header
	if header == "" {
		header = "X-API-Key"
	}
	return &apiKeyProvider{keyRef: cfg.Ref, header: header, secrets: secrets}, nil
}

func (p *apiKeyProvider) Validate(ctx context.Context) error {
	if p.keyRef == "" {
		return errAuthMissing
	}
	_, err := p.secrets.Get(ctx, p.keyRef)
	return err
}

func (p *apiKeyProvider) Authenticate(ctx context.Context, req *http.Request) error {
	key, err := p.secrets.Get(ctx, p.keyRef)
	if err != nil {
		return err
	}
	// Support a "query=Name" override (default is a header).
	if strings.HasPrefix(p.header, "query=") {
		q := req.URL.Query()
		q.Set(strings.TrimPrefix(p.header, "query="), string(key))
		req.URL.RawQuery = q.Encode()
		return nil
	}
	req.Header.Set(p.header, string(key))
	return nil
}

func (p *apiKeyProvider) Refresh(context.Context) error { return nil }
