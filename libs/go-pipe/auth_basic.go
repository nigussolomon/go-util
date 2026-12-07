package gopipe

import (
	"context"
	"net/http"
)

// basicProvider authenticates with HTTP Basic. The password is resolved from
// AuthConfig.Ref on each use; the username may be inline.
type basicProvider struct {
	username string
	passRef  string
	secrets  Secrets
}

func newBasicProvider(_ context.Context, cfg *AuthConfig, secrets Secrets) (*basicProvider, error) {
	return &basicProvider{username: cfg.Username, passRef: cfg.Ref, secrets: secrets}, nil
}

func (p *basicProvider) Validate(ctx context.Context) error {
	if p.passRef == "" {
		return errAuthMissing
	}
	_, err := p.secrets.Get(ctx, p.passRef)
	return err
}

func (p *basicProvider) Authenticate(ctx context.Context, req *http.Request) error {
	pass, err := p.secrets.Get(ctx, p.passRef)
	if err != nil {
		return err
	}
	req.SetBasicAuth(p.username, string(pass))
	return nil
}

func (p *basicProvider) Refresh(context.Context) error { return nil }
