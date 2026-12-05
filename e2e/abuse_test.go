package e2e

import (
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
)

// freshAbuse boots a rate-limit + lockout ENABLED server on a unique port so each
// abuse scenario exercises a clean, isolated limiter/lockout window.
func freshAbuse(t *testing.T) (string, func()) {
	t.Helper()
	port := int(atomic.AddInt32(&abusePortCounter, 1)) + 19000
	logPath := filepath.Join(os.TempDir(), fmt.Sprintf("go-util-e2e-abuse-%d-%d.log", os.Getpid(), port))
	url, stop := startServer(port, false, logPath)
	return url, stop
}

var abusePortCounter int32

// L1: the per-IP login rate limit eventually blocks even a valid credential.
func TestL1_LoginRateLimit(t *testing.T) {
	url, stop := freshAbuse(t)
	defer stop()

	member := registerAndVerify(uniqueEmail(), "Password123!")

	// 11 failed logins from non-existent accounts (no per-account lockout, since
	// the accounts do not exist) consume the 10/60s per-IP login budget.
	for i := 0; i < 11; i++ {
		code, _, _ := do(url, http.MethodPost, "/api/auth/login", "",
			fmt.Sprintf(`{"email":%q,"password":"wrong"}`, uniqueEmail()))
		if code != http.StatusUnauthorized {
			t.Fatalf("warmup login %d -> %d, want 401", i, code)
		}
	}
	// The next (valid) login is rate-limited: the limiter blocks before creds are checked.
	code, _, _ := do(url, http.MethodPost, "/api/auth/login", "",
		fmt.Sprintf(`{"email":%q,"password":"Password123!"}`, memberEmailOf(t, member)))
	if code != http.StatusUnauthorized {
		t.Fatalf("rate-limited valid login -> %d, want 401 (limit not enforced)", code)
	}
	markPass("L1")
}

// L2: OTP-request rate limit blocks after the per-IP budget is exceeded.
func TestL2_OTPRequestRateLimit(t *testing.T) {
	url, stop := freshAbuse(t)
	defer stop()

	for i := 0; i < 3; i++ {
		code, _, _ := do(url, http.MethodPost, "/api/auth/otp/request", "", `{"email":"admin@example.com"}`)
		if code != http.StatusOK {
			t.Fatalf("otp/request %d -> %d, want 200", i, code)
		}
	}
	// 4th within the 3/60s window is blocked (generic 401, anti-enumeration).
	code, _, _ := do(url, http.MethodPost, "/api/auth/otp/request", "", `{"email":"admin@example.com"}`)
	if code != http.StatusUnauthorized {
		t.Fatalf("rate-limited otp/request -> %d, want 401", code)
	}
	markPass("L2")
}

// L3: repeated failed logins for a real account lock it out (valid login rejected).
func TestL3_LoginLockout(t *testing.T) {
	url, stop := freshAbuse(t)
	defer stop()

	member := registerAndVerify(uniqueEmail(), "Password123!")
	email := memberEmailOf(t, member)

	for i := 0; i < 5; i++ {
		code, _, _ := do(url, http.MethodPost, "/api/auth/login", "",
			fmt.Sprintf(`{"email":%q,"password":"definitely-wrong"}`, email))
		if code != http.StatusUnauthorized {
			t.Fatalf("failed login %d -> %d, want 401", i, code)
		}
	}
	// After exhausting attempts the account is locked; even the correct password fails.
	code, _, _ := do(url, http.MethodPost, "/api/auth/login", "",
		fmt.Sprintf(`{"email":%q,"password":"Password123!"}`, email))
	if code != http.StatusUnauthorized {
		t.Fatalf("post-lockout valid login -> %d, want 401 (lockout not enforced)", code)
	}
	markPass("L3")
}

// L4: the registration rate limit blocks after the per-IP budget is exceeded.
func TestL4_RegisterRateLimit(t *testing.T) {
	url, stop := freshAbuse(t)
	defer stop()

	for i := 0; i < 5; i++ {
		code, _, _ := do(url, http.MethodPost, "/api/auth/register", "",
			fmt.Sprintf(`{"email":%q,"password":"Password123!"}`, uniqueEmail()))
		if code != http.StatusCreated {
			t.Fatalf("register %d -> %d, want 201", i, code)
		}
	}
	// 6th within the 5/3600s window is blocked.
	code, _, _ := do(url, http.MethodPost, "/api/auth/register", "",
		fmt.Sprintf(`{"email":%q,"password":"Password123!"}`, uniqueEmail()))
	if code != http.StatusUnauthorized {
		t.Fatalf("rate-limited register -> %d, want 401", code)
	}
	markPass("L4")
}
