package gopipe

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"crypto/sha512"
	"encoding/hex"
	"io"
	"net/http"
	"strings"
	"time"
)

// hmacProvider signs each request with an HMAC over a canonical string and adds
// timestamp + nonce headers for replay protection (common requirement on bank and
// government APIs). The secret comes from AuthConfig.Ref.
type hmacProvider struct {
	secretRef  string
	algorithm  string
	signHeader string
	secrets    Secrets
}

func newHMACProvider(cfg *AuthConfig, secrets Secrets) (*hmacProvider, error) {
	if cfg.Ref == "" {
		return nil, errAuthMissing
	}
	algo := strings.ToLower(cfg.Algorithm)
	if algo == "" {
		algo = "sha256"
	}
	signHeader := cfg.SignHeader
	if signHeader == "" {
		signHeader = "X-Signature"
	}
	return &hmacProvider{secretRef: cfg.Ref, algorithm: algo, signHeader: signHeader, secrets: secrets}, nil
}

func (p *hmacProvider) Validate(ctx context.Context) error {
	if p.secretRef == "" {
		return errAuthMissing
	}
	_, err := p.secrets.Get(ctx, p.secretRef)
	return err
}

func (p *hmacProvider) Authenticate(ctx context.Context, req *http.Request) error {
	secret, err := p.secrets.Get(ctx, p.secretRef)
	if err != nil {
		return err
	}

	// Read and restore the body so we can include a hash in the signature.
	var body []byte
	if req.Body != nil {
		body, _ = io.ReadAll(req.Body)
		req.Body = io.NopCloser(strings.NewReader(string(body)))
	}

	timestamp := time.Now().UTC().Format(time.RFC3339)
	nonce := newID()

	canonical := strings.Join([]string{
		req.Method,
		req.URL.Path,
		timestamp,
		nonce,
		hex.EncodeToString(sha256Sum(body)),
	}, "\n")

	var mac []byte
	switch p.algorithm {
	case "sha512":
		h := hmac.New(sha512.New, secret)
		h.Write([]byte(canonical))
		mac = h.Sum(nil)
	default:
		h := hmac.New(sha256.New, secret)
		h.Write([]byte(canonical))
		mac = h.Sum(nil)
	}

	req.Header.Set("X-Timestamp", timestamp)
	req.Header.Set("X-Nonce", nonce)
	req.Header.Set(p.signHeader, hex.EncodeToString(mac))
	return nil
}

func (p *hmacProvider) Refresh(context.Context) error { return nil }

// sha256Sum returns the SHA-256 of b as a byte slice (helper for canonical signing).
func sha256Sum(b []byte) []byte {
	sum := sha256.Sum256(b)
	return sum[:]
}
