package utilconfig

import (
	"log/slog"
	"os"
	"sync"

	goauth "github.com/nigussolomon/go-util/libs/go-auth"
)

// NewCodeCapturer returns a per-instance, race-free code capturer that appends
// "<identifier>\t<code>" with 0o600 permissions when captureFile is configured
// (populated only in `-tags e2e` builds).
func NewCodeCapturer(captureFile string, logPlaintext bool) func(kind string, delivery goauth.OTPDelivery) error {
	var mu sync.Mutex
	return func(kind string, delivery goauth.OTPDelivery) error {
		if logPlaintext {
			slog.Info("demo auth code delivered", "kind", kind, "identifier", delivery.Identifier, "code", delivery.Code)
		}
		if captureFile == "" {
			return nil
		}
		mu.Lock()
		defer mu.Unlock()
		f, err := os.OpenFile(captureFile, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
		if err != nil {
			slog.Error("demo code capture write failed", "error", err)
			return nil
		}
		defer f.Close()
		if _, err := f.WriteString(delivery.Identifier + "\t" + delivery.Code + "\n"); err != nil {
			slog.Error("demo code capture write failed", "error", err)
		}
		return nil
	}
}
