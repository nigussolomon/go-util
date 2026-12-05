package e2e

import (
	"fmt"
	"net/http"
	"testing"
)

// OB1: an admin (agent) starts onboarding for a fresh invitee; a code is delivered.
func TestOB1_OnboardingStart(t *testing.T) {
	email := uniqueEmail()
	code, m, _ := req(http.MethodPost, "/api/auth/onboarding/start", adminTok(),
		fmt.Sprintf(`{"email":%q}`, email))
	if code != http.StatusOK {
		t.Fatalf("onboarding/start -> %d: %v", code, m)
	}
	if lookupCode(email) == "" {
		t.Errorf("no onboarding code delivered for %s", email)
	}
	markPass("OB1")
}

// OB2: completing onboarding with the delivered code yields a single-use token.
func TestOB2_OnboardingComplete(t *testing.T) {
	email := uniqueEmail()
	req(http.MethodPost, "/api/auth/onboarding/start", adminTok(), fmt.Sprintf(`{"email":%q}`, email))
	otp := lookupCode(email)
	code, m, _ := req(http.MethodPost, "/api/auth/onboarding/complete", adminTok(),
		fmt.Sprintf(`{"email":%q,"code":%q}`, email, otp))
	if code != http.StatusOK {
		t.Fatalf("onboarding/complete -> %d: %v", code, m)
	}
	token, ok := m["data"].(map[string]any)["onboardingToken"].(string)
	if !ok || token == "" {
		t.Fatalf("onboarding token missing: %#v", m["data"])
	}
	markPass("OB2")
}

// OB3: an invitee redeems the onboarding token to create a verified account.
func TestOB3_OnboardingUser(t *testing.T) {
	email := uniqueEmail()
	req(http.MethodPost, "/api/auth/onboarding/start", adminTok(), fmt.Sprintf(`{"email":%q}`, email))
	otp := lookupCode(email)
	_, cm, _ := req(http.MethodPost, "/api/auth/onboarding/complete", adminTok(),
		fmt.Sprintf(`{"email":%q,"code":%q}`, email, otp))
	onboardToken := cm["data"].(map[string]any)["onboardingToken"].(string)

	code, m, _ := reqWithToken(onboardToken, http.MethodPost, "/api/auth/onboarding/user",
		fmt.Sprintf(`{"email":%q}`, email))
	if code != http.StatusCreated {
		t.Fatalf("onboarding/user -> %d: %v", code, m)
	}
	data, ok := m["data"].(map[string]any)
	if !ok || data["accessToken"] == nil || data["accessToken"] == "" {
		t.Fatalf("onboarding/user did not return tokens: %#v", m["data"])
	}
	// The freshly onboarded user can authenticate with the issued access token.
	me, _, _ := req(http.MethodGet, "/api/auth/me", data["accessToken"].(string), "")
	if me != http.StatusOK {
		t.Errorf("onboarded user /me -> %d", me)
	}
	markPass("OB3")
}

// reqWithToken issues a request authenticated by a raw bearer token (used for the
// single-purpose onboarding token, which is not a normal access token).
func reqWithToken(token, method, path, body string) (int, map[string]any, []byte) {
	return do(baseURL, method, path, token, body)
}
