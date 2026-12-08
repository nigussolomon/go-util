package gopipe

import (
	"context"
	"net/http"
	"strings"
)

// basicProvider authenticates with HTTP Basic. The password is resolved from
// AuthConfig.Ref on each use; the username may be inline or a "secret:NAME" ref.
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
	if _, err := p.secrets.Get(ctx, p.passRef); err != nil {
		return err
	}
	if strings.HasPrefix(p.username, "secret:") {
		if _, err := p.secrets.Get(ctx, p.username); err != nil {
			return err
		}
	}
	return nil
}

func (p *basicProvider) Authenticate(ctx context.Context, req *http.Request) error {
	pass, err := p.secrets.Get(ctx, p.passRef)
	if err != nil {
		return err
	}
	username := p.username
	if strings.HasPrefix(username, "secret:") {
		resolved, err := p.secrets.Get(ctx, username)
		if err != nil {
			return err
		}
		username = string(resolved)
	}
	req.SetBasicAuth(username, string(pass))
	return nil
}

func (p *basicProvider) Refresh(context.Context) error { return nil }
