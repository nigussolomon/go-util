package gopipe

import (
	"context"
	"crypto/tls"
	"errors"
	"net/http"

	goerror "github.com/nigussolomon/go-util/libs/go-error"
)

// AuthProvider authenticates outbound requests to the remote system and (for mTLS)
// supplies the client TLS config. Credential material is resolved from Secrets at
// use time and never retained beyond what is required to send the request.
type AuthProvider interface {
	// Authenticate mutates the outbound request to carry the required credentials.
	Authenticate(ctx context.Context, req *http.Request) error
	// Validate reports whether the provider has the material it needs.
	Validate(ctx context.Context) error
	// Refresh rotates any cached credential (e.g. an OAuth2 token).
	Refresh(ctx context.Context) error
}

// TLSConfigProvider is an OPTIONAL capability for mTLS providers. The REST
// connector type-asserts it; providers that do not implement it need no client
// certificate, keeping AuthProvider aligned with the three-method spec surface.
type TLSConfigProvider interface {
	TLSConfig(ctx context.Context) (*tls.Config, error)
}

// NewAuthProvider builds the auth provider named by cfg.Type. A nil cfg or empty
// type yields a no-op provider (open endpoints).
func NewAuthProvider(ctx context.Context, cfg *AuthConfig, secrets Secrets) (AuthProvider, error) {
	if cfg == nil || cfg.Type == "" {
		return noopAuth{}, nil
	}
	switch cfg.Type {
	case "basic":
		return newBasicProvider(ctx, cfg, secrets)
	case "bearer":
		return newBearerProvider(ctx, cfg, secrets)
	case "apikey":
		return newAPIKeyProvider(ctx, cfg, secrets)
	case "oauth2-client-credentials":
		return newOAuth2Provider(cfg, secrets)
	case "hmac":
		return newHMACProvider(cfg, secrets)
	case "mtls":
		return newMTLSProvider(cfg, secrets)
	default:
		return nil, goerror.Keyed(http.StatusBadRequest, PipeAuthFailed, map[string]any{
			"reason": "unknown auth type", "type": cfg.Type,
		})
	}
}

// noopAuth is used when no auth is configured; it performs no mutation.
type noopAuth struct{}

func (noopAuth) Authenticate(context.Context, *http.Request) error { return nil }
func (noopAuth) Validate(context.Context) error                    { return nil }
func (noopAuth) Refresh(context.Context) error                     { return nil }

var errAuthMissing = errors.New("auth credential not resolvable")
