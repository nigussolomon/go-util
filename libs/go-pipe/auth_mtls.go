package gopipe

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"net/http"
)

// mtlsProvider supplies a client certificate for mTLS connections. Authentication
// happens at the TLS layer, so Authenticate is a no-op; the REST connector applies
// the returned TLS config to its http.Client transport.
type mtlsProvider struct {
	certRef string
	keyRef  string
	caRef   string
	secrets Secrets
}

func newMTLSProvider(cfg *AuthConfig, secrets Secrets) (*mtlsProvider, error) {
	if cfg.CertRef == "" || cfg.KeyRef == "" {
		return nil, errAuthMissing
	}
	return &mtlsProvider{certRef: cfg.CertRef, keyRef: cfg.KeyRef, caRef: cfg.CARef, secrets: secrets}, nil
}

func (p *mtlsProvider) Validate(ctx context.Context) error {
	if _, err := p.secrets.Get(ctx, p.certRef); err != nil {
		return err
	}
	if _, err := p.secrets.Get(ctx, p.keyRef); err != nil {
		return err
	}
	return nil
}

func (p *mtlsProvider) Authenticate(context.Context, *http.Request) error { return nil }

func (p *mtlsProvider) Refresh(context.Context) error { return nil }

func (p *mtlsProvider) TLSConfig(ctx context.Context) (*tls.Config, error) {
	certPEM, err := p.secrets.Get(ctx, p.certRef)
	if err != nil {
		return nil, err
	}
	keyPEM, err := p.secrets.Get(ctx, p.keyRef)
	if err != nil {
		return nil, err
	}
	cert, err := tls.X509KeyPair(certPEM, keyPEM)
	if err != nil {
		return nil, err
	}
	cfg := &tls.Config{
		Certificates: []tls.Certificate{cert},
		MinVersion:   tls.VersionTLS12,
	}
	if p.caRef != "" {
		caPEM, err := p.secrets.Get(ctx, p.caRef)
		if err != nil {
			return nil, err
		}
		pool := x509.NewCertPool()
		if !pool.AppendCertsFromPEM(caPEM) {
			return nil, errAuthMissing
		}
		cfg.RootCAs = pool
	}
	return cfg, nil
}
