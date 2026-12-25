package gopipe

import (
	"context"
	"fmt"
	"os"
	"strings"
)

// Secrets resolves credential/key references to in-memory material. Credential
// values are never stored, logged, or returned in errors — only the resolved
// bytes are handed to the consumer, which must use them immediately.
type Secrets interface {
	Get(ctx context.Context, ref string) ([]byte, error)
}

// NewSecrets returns a default Secrets implementation that resolves:
//   - "secret:NAME"  -> environment variable NAME (uppercased, "-" -> "_")
//   - "file:PATH"    -> contents of PATH
//   - bare NAME      -> environment variable NAME
func NewSecrets() Secrets { return envFileSecrets{} }

type envFileSecrets struct {
	AllowFileRefs bool
}

func (e envFileSecrets) Get(_ context.Context, ref string) ([]byte, error) {
	if v, ok := strings.CutPrefix(ref, "secret:"); ok {
		name := strings.ToUpper(strings.ReplaceAll(strings.TrimSpace(v), "-", "_"))
		val := os.Getenv(name)
		if val == "" {
			return nil, fmt.Errorf("secret %q not found in environment", ref)
		}
		return []byte(val), nil
	}
	if v, ok := strings.CutPrefix(ref, "file:"); ok {
		if !e.AllowFileRefs {
			return nil, fmt.Errorf("secret %q: file: references are disabled by default", ref)
		}
		data, err := os.ReadFile(strings.TrimSpace(v))
		if err != nil {
			return nil, fmt.Errorf("secret %q: %w", ref, err)
		}
		return data, nil
	}
	if val := os.Getenv(ref); val != "" {
		return []byte(val), nil
	}
	return nil, fmt.Errorf("secret %q not found", ref)
}

// redacted is the canonical placeholder for any secret value that would otherwise
// leak into logs, errors, or audit.
const redacted = "***"

// pipeScopedSecrets resolves "secret:NAME" from the pipe's own encrypted store,
// falling back to the root env/file resolver on a miss. Other ref forms are always
// passed through to the root resolver.
type pipeScopedSecrets struct {
	pipeID string
	store  *secretStore
	root   Secrets
}

func (p *pipeScopedSecrets) Get(ctx context.Context, ref string) ([]byte, error) {
	if name, ok := strings.CutPrefix(ref, "secret:"); ok && p.store != nil {
		if value, err := p.store.Get(p.pipeID, name); err == nil {
			return value, nil
		}
	}
	return p.root.Get(ctx, ref)
}
