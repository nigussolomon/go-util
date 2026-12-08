package gopipe

import (
	"context"
	"net/http"
	"testing"
)

func TestBasicAuthResolvesSecretUsername(t *testing.T) {
	secrets := fakeSecrets{
		"secret:BASIC_PASS": "pass-123",
		"secret:BASIC_USER": "demo-user",
	}
	provider, err := newBasicProvider(context.Background(), &AuthConfig{
		Type: "basic", Username: "secret:BASIC_USER", Ref: "secret:BASIC_PASS",
	}, secrets)
	if err != nil {
		t.Fatal(err)
	}
	if err := provider.Validate(context.Background()); err != nil {
		t.Fatalf("validate: %v", err)
	}
	req, _ := http.NewRequest(http.MethodGet, "http://example.com", nil)
	if err := provider.Authenticate(context.Background(), req); err != nil {
		t.Fatalf("authenticate: %v", err)
	}
	user, pass, ok := req.BasicAuth()
	if !ok || user != "demo-user" || pass != "pass-123" {
		t.Fatalf("basic auth = %q / %q (%v)", user, pass, ok)
	}
}

func TestBasicAuthInlineUsername(t *testing.T) {
	secrets := fakeSecrets{"secret:P": "pw"}
	provider, _ := newBasicProvider(context.Background(), &AuthConfig{
		Type: "basic", Username: "inline-user", Ref: "secret:P",
	}, secrets)
	req, _ := http.NewRequest(http.MethodGet, "http://example.com", nil)
	if err := provider.Authenticate(context.Background(), req); err != nil {
		t.Fatal(err)
	}
	u, p, _ := req.BasicAuth()
	if u != "inline-user" || p != "pw" {
		t.Fatalf("basic auth = %q / %q", u, p)
	}
}
