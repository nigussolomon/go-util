package e2e

import (
	"fmt"
	"net/http"
	"testing"
)

// V3: with VERIFICATION_ENABLED=true, registration issues no tokens, the
// delivered code verifies the account, and login then succeeds.
func TestV3_VerifyFlow(t *testing.T) {
	email := uniqueEmail()
	password := "Password123!"

	code, m, _ := do(verifyURL, http.MethodPost, "/api/auth/register", "",
		fmt.Sprintf(`{"email":%q,"password":%q}`, email, password))
	if code != http.StatusCreated {
		t.Fatalf("register -> %d: %v", code, m)
	}
	if data, ok := m["data"].(map[string]any); ok {
		if token, _ := data["accessToken"].(string); token != "" {
			t.Fatalf("verification-enabled registration issued tokens: %#v", data)
		}
	}

	otp := lookupCode(email)
	vcode, vm, _ := do(verifyURL, http.MethodPost, "/api/auth/verify", "",
		fmt.Sprintf(`{"email":%q,"code":%q}`, email, otp))
	if vcode != http.StatusOK {
		t.Fatalf("verify -> %d: %v", vcode, vm)
	}

	lcode, lm, _ := do(verifyURL, http.MethodPost, "/api/auth/login", "",
		fmt.Sprintf(`{"email":%q,"password":%q}`, email, password))
	if lcode != http.StatusOK {
		t.Fatalf("login after verify -> %d: %v", lcode, lm)
	}
	markPass("V3")
}
