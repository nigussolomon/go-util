package gopipe

import (
	"context"
	"net/http"
)

// bearerProvider attaches a static bearer token from AuthConfig.Ref.
type bearerProvider struct {
	tokenRef string
	secrets  Secrets
}

func newBearerProvider(_ context.Context, cfg *AuthConfig, secrets Secrets) (*bearerProvider, error) {
	return &bearerProvider{tokenRef: cfg.Ref, secrets: secrets}, nil
}

func (p *bearerProvider) Validate(ctx context.Context) error {
	if p.tokenRef == "" {
		return errAuthMissing
	}
	_, err := p.secrets.Get(ctx, p.tokenRef)
	return err
}

func (p *bearerProvider) Authenticate(ctx context.Context, req *http.Request) error {
	tok, err := p.secrets.Get(ctx, p.tokenRef)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+string(tok))
	return nil
}

func (p *bearerProvider) Refresh(context.Context) error { return nil }
