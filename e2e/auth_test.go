package e2e

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"
)

// A1: registration succeeds; with verification enabled it returns empty tokens
// (the caller must verify before logging in).
func TestA1_Register(t *testing.T) {
	email := uniqueEmail()
	code, m, _ := req(http.MethodPost, "/api/auth/register", "",
		fmt.Sprintf(`{"email":%q,"password":"Password123!"}`, email))
	if code != http.StatusCreated {
		t.Fatalf("register -> %d: %v", code, m)
	}
	data, _ := m["data"].(map[string]any)
	if data["accessToken"] != nil && data["accessToken"] != "" {
		t.Errorf("verification-enabled register must not issue tokens; got %#v", data)
	}
	markPass("A1")
}

// A2: invalid email -> 400 VALIDATION_FAILED.
func TestA2_RegisterValidation(t *testing.T) {
	code, m, _ := req(http.MethodPost, "/api/auth/register", "", `{"email":"nope","password":"Password123!"}`)
	assertErrShape(t, code, m, "VALIDATION_FAILED", http.StatusBadRequest)
	markPass("A2")
}

// A3: short password -> 400.
func TestA3_RegisterWeakPassword(t *testing.T) {
	code, m, _ := req(http.MethodPost, "/api/auth/register", "",
		fmt.Sprintf(`{"email":%q,"password":"short"}`, uniqueEmail()))
	assertErrShape(t, code, m, "VALIDATION_FAILED", http.StatusBadRequest)
	markPass("A3")
}

// A4: duplicate email -> 409/422 with a stable key.
func TestA4_RegisterDuplicate(t *testing.T) {
	email := uniqueEmail()
	req(http.MethodPost, "/api/auth/register", "", fmt.Sprintf(`{"email":%q,"password":"Password123!"}`, email))
	code, m, _ := req(http.MethodPost, "/api/auth/register", "", fmt.Sprintf(`{"email":%q,"password":"Password123!"}`, email))
	if code != http.StatusConflict && code != http.StatusUnprocessableEntity {
		t.Fatalf("duplicate register -> %d: %v", code, m)
	}
	if asErr(m).Code == "" {
		t.Errorf("expected stable error code")
	}
	markPass("A4")
}

// A5: admin login issues tokens.
func TestA5_Login(t *testing.T) {
	code, m, _ := req(http.MethodPost, "/api/auth/login", "", `{"email":"admin@example.com","password":"password123"}`)
	if code != http.StatusOK {
		t.Fatalf("login -> %d: %v", code, m)
	}
	data, _ := m["data"].(map[string]any)
	if data["accessToken"] == nil || data["accessToken"] == "" {
		t.Errorf("login did not return accessToken")
	}
	if data["refreshToken"] == nil || data["refreshToken"] == "" {
		t.Errorf("login did not return refreshToken")
	}
	markPass("A5")
}

// A6: wrong password -> 401 AUTH_INVALID_CREDENTIALS.
func TestA6_LoginWrongPassword(t *testing.T) {
	code, m, bodyA := req(http.MethodPost, "/api/auth/login", "", `{"email":"admin@example.com","password":"wrongpass"}`)
	assertErrShape(t, code, m, "AUTH_INVALID_CREDENTIALS", http.StatusUnauthorized)
	saveBody("A6", bodyA)
	markPass("A6")
}

// A7: unknown email returns the byte-identical body as A6 (anti-enumeration).
func TestA7_LoginAntiEnumeration(t *testing.T) {
	code, m, bodyB := req(http.MethodPost, "/api/auth/login", "", `{"email":"definitely-missing@example.com","password":"wrongpass"}`)
	assertErrShape(t, code, m, "AUTH_INVALID_CREDENTIALS", http.StatusUnauthorized)
	if loaded, ok := savedBodies["A6"]; ok {
		if normalizeJSON(loaded) != normalizeJSON(bodyB) {
			t.Errorf("login responses differ for unknown vs wrong-password (enumeration leak):\n%s\n%s", loaded, bodyB)
		}
	}
	markPass("A7")
}

// normalizeJSON strips volatile per-request fields (e.g. timestamp) so that two
// error bodies can be compared for anti-enumeration (they must be identical
// apart from the timestamp).
func normalizeJSON(b []byte) string {
	var m map[string]any
	if err := json.Unmarshal(b, &m); err != nil {
		return strings.Join(strings.Fields(string(b)), "")
	}
	delete(m, "timestamp")
	out, _ := json.Marshal(m)
	return string(out)
}

// A8: refresh rotates the pair and replays the old refresh token as invalid.
func TestA8_RefreshRotation(t *testing.T) {
	_, login, _ := req(http.MethodPost, "/api/auth/login", "", `{"email":"admin@example.com","password":"password123"}`)
	ld, _ := login["data"].(map[string]any)
	refresh := ld["refreshToken"].(string)

	code, refreshed, _ := req(http.MethodPost, "/api/auth/refresh", "",
		fmt.Sprintf(`{"refreshToken":%q}`, refresh))
	if code != http.StatusOK {
		t.Fatalf("refresh -> %d: %v", code, refreshed)
	}
	rd, _ := refreshed["data"].(map[string]any)
	if rd["accessToken"] == nil || rd["accessToken"] == "" {
		t.Errorf("refresh did not return a new access token")
	}

	// Replay the old refresh token: must be rejected.
	replay, _, _ := req(http.MethodPost, "/api/auth/refresh", "",
		fmt.Sprintf(`{"refreshToken":%q}`, refresh))
	if replay != http.StatusUnauthorized {
		t.Errorf("replayed refresh token -> %d, want 401", replay)
	}
	markPass("A8")
}

// A9: logout invalidates the session.
func TestA9_Logout(t *testing.T) {
	token := login("admin@example.com", "password123")
	code, _, _ := req(http.MethodPost, "/api/auth/logout", token, "")
	if code != http.StatusOK {
		t.Fatalf("logout -> %d", code)
	}
	after, _, _ := req(http.MethodGet, "/api/auth/me", token, "")
	if after != http.StatusUnauthorized {
		t.Errorf("post-logout /me -> %d, want 401 (session not invalidated)", after)
	}
	markPass("A9")
}

// A10: /me is sanitized (no secret fields).
func TestA10_MeSanitized(t *testing.T) {
	code, m, _ := req(http.MethodGet, "/api/auth/me", adminTok(), "")
	if code != http.StatusOK {
		t.Fatalf("/me -> %d: %v", code, m)
	}
	data, _ := m["data"].(map[string]any)
	if data["email"] == nil || data["email"] == "" {
		t.Errorf("/me missing email")
	}
	for _, secret := range []string{"password", "refreshToken", "accessToken", "refresh_token", "access_token"} {
		if _, present := data[secret]; present {
			t.Errorf("/me leaked secret field %q", secret)
		}
	}
	markPass("A10")
}

// A11: /me requires auth.
func TestA11_MeAuthRequired(t *testing.T) {
	code, m, _ := req(http.MethodGet, "/api/auth/me", "", "")
	assertErrShape(t, code, m, "AUTH_UNAUTHORIZED", http.StatusUnauthorized)
	markPass("A11")
}

// A12: /me/permissions reflects the assigned role permissions.
func TestA12_MePermissions(t *testing.T) {
	code, m, _ := req(http.MethodGet, "/api/auth/me/permissions", adminTok(), "")
	if code != http.StatusOK {
		t.Fatalf("/me/permissions -> %d: %v", code, m)
	}
	perms, ok := m["data"].([]any)
	if !ok {
		t.Fatalf("/me/permissions data not an array: %#v", m["data"])
	}
	has := map[string]bool{}
	for _, p := range perms {
		if s, ok := p.(string); ok {
			has[s] = true
		}
	}
	for _, want := range []string{"posts.read", "files.read", "profile.edit"} {
		if !has[want] {
			t.Errorf("/me/permissions missing %q (got %v)", want, perms)
		}
	}
	markPass("A12")
}

// A13: change-password with wrong current fails; correct rotates credentials.
func TestA13_UpdatePassword(t *testing.T) {
	email := uniqueEmail()
	pw := "Password123!"
	registerAndVerify(email, pw)

	wrong, _, _ := req(http.MethodPost, "/api/auth/update-password", login(email, pw),
		fmt.Sprintf(`{"currentPassword":"nope","newPassword":"Password456!"}`))
	if wrong != http.StatusBadRequest && wrong != http.StatusUnauthorized {
		t.Errorf("update-password wrong current -> %d, want 4xx", wrong)
	}

	ok, _, _ := req(http.MethodPost, "/api/auth/update-password", login(email, pw),
		fmt.Sprintf(`{"currentPassword":%q,"newPassword":"Password456!"}`, pw))
	if ok != http.StatusOK {
		t.Errorf("update-password correct -> %d, want 200", ok)
	}
	oldCode, _, _ := req(http.MethodPost, "/api/auth/login", "",
		fmt.Sprintf(`{"email":%q,"password":%q}`, email, pw))
	if oldCode == http.StatusOK {
		t.Errorf("old password still logs in after change")
	}
	newCode, _, _ := req(http.MethodPost, "/api/auth/login", "",
		fmt.Sprintf(`{"email":%q,"password":"Password456!"}`, email))
	if newCode != http.StatusOK {
		t.Errorf("new password does not log in after change (-> %d)", newCode)
	}
	markPass("A13")
}

// A14: register -> (login before verify fails) -> verify -> (login succeeds).
func TestA14_VerifyFlow(t *testing.T) {
	email := uniqueEmail()
	pw := "Password123!"
	code, _, _ := req(http.MethodPost, "/api/auth/register", "",
		fmt.Sprintf(`{"email":%q,"password":%q}`, email, pw))
	if code != http.StatusCreated {
		t.Fatalf("register -> %d", code)
	}
	// Login before verification must fail.
	pre, m, _ := req(http.MethodPost, "/api/auth/login", "", fmt.Sprintf(`{"email":%q,"password":%q}`, email, pw))
	if pre != http.StatusUnauthorized || asErr(m).Code != "AUTH_INVALID_CREDENTIALS" {
		t.Errorf("pre-verify login -> %d/%s, want 401 AUTH_INVALID_CREDENTIALS", pre, asErr(m).Code)
	}
	// Verify with the delivered code.
	otp := lookupCode(email)
	vcode, vm, _ := req(http.MethodPost, "/api/auth/verify", "",
		fmt.Sprintf(`{"email":%q,"code":%q}`, email, otp))
	if vcode != http.StatusOK {
		t.Fatalf("verify -> %d: %v", vcode, vm)
	}
	if login(email, pw) == "" {
		t.Errorf("login after verify failed")
	}
	markPass("A14")
}

// O1: request an OTP for an existing (verified) user.
func TestO1_OTPRequest(t *testing.T) {
	code, m, _ := req(http.MethodPost, "/api/auth/otp/request", "", `{"email":"admin@example.com"}`)
	if code != http.StatusOK {
		t.Fatalf("otp/request -> %d: %v", code, m)
	}
	if lookupCode("admin@example.com") == "" {
		t.Errorf("no OTP code delivered for admin")
	}
	markPass("O1")
}

// O2: OTP login with a wrong code fails.
func TestO2_OTPWrongCode(t *testing.T) {
	req(http.MethodPost, "/api/auth/otp/request", "", `{"email":"admin@example.com"}`)
	code, m, _ := req(http.MethodPost, "/api/auth/otp/login", "", `{"email":"admin@example.com","otpCode":"000000"}`)
	assertErrShape(t, code, m, "AUTH_INVALID_CREDENTIALS", http.StatusUnauthorized)
	markPass("O2")
}

// O3: OTP login with the correct code succeeds, then single-use reuse fails.
func TestO3_OTPLogin(t *testing.T) {
	req(http.MethodPost, "/api/auth/otp/request", "", `{"email":"admin@example.com"}`)
	otp := lookupCode("admin@example.com")
	code, m, _ := req(http.MethodPost, "/api/auth/otp/login", "",
		fmt.Sprintf(`{"email":"admin@example.com","otpCode":%q}`, otp))
	if code != http.StatusOK {
		t.Fatalf("otp/login -> %d: %v", code, m)
	}
	reuse, rm, _ := req(http.MethodPost, "/api/auth/otp/login", "",
		fmt.Sprintf(`{"email":"admin@example.com","otpCode":%q}`, otp))
	if reuse == http.StatusOK {
		t.Errorf("otp reused but login succeeded (not single-use): %v", rm)
	}
	if asErr(rm).Code != "AUTH_OTP_INVALID" && asErr(rm).Code != "AUTH_INVALID_CREDENTIALS" {
		t.Errorf("otp reuse error code = %q", asErr(rm).Code)
	}
	markPass("O3")
}

// R1: password-reset request is anti-enumerating (existing and unknown -> identical 200).
func TestR1_ResetRequest(t *testing.T) {
	member := registerAndVerify(uniqueEmail(), "Password123!")
	memberEmail := memberEmailOf(t, member)
	knownCode, _, bodyKnown := req(http.MethodPost, "/api/auth/password-reset/request", "", fmt.Sprintf(`{"email":%q}`, memberEmail))
	unknownCode, _, bodyUnknown := req(http.MethodPost, "/api/auth/password-reset/request", "", `{"email":"nobody-here@example.com"}`)
	if knownCode != http.StatusOK || unknownCode != http.StatusOK {
		t.Fatalf("reset request -> %d / %d", knownCode, unknownCode)
	}
	if normalizeJSON(bodyKnown) != normalizeJSON(bodyUnknown) {
		t.Errorf("reset-request bodies differ (enumeration leak):\n%s\n%s", bodyKnown, bodyUnknown)
	}
	markPass("R1")
}

// R2: reset with a captured token rotates the password.
func TestR2_ResetPassword(t *testing.T) {
	email := uniqueEmail()
	pw := "Password123!"
	registerAndVerify(email, pw)
	req(http.MethodPost, "/api/auth/password-reset/request", "", fmt.Sprintf(`{"email":%q}`, email))
	token := lookupCode(email)
	code, m, _ := req(http.MethodPost, "/api/auth/password-reset/reset", "",
		fmt.Sprintf(`{"token":%q,"newPassword":"BrandNew123!"}`, token))
	if code != http.StatusOK {
		t.Fatalf("reset -> %d: %v", code, m)
	}
	oldCode, _, _ := req(http.MethodPost, "/api/auth/login", "",
		fmt.Sprintf(`{"email":%q,"password":%q}`, email, pw))
	if oldCode == http.StatusOK {
		t.Errorf("old password still works after reset")
	}
	newCode, _, _ := req(http.MethodPost, "/api/auth/login", "",
		fmt.Sprintf(`{"email":%q,"password":"BrandNew123!"}`, email))
	if newCode != http.StatusOK {
		t.Errorf("new password does not work after reset (-> %d)", newCode)
	}
	markPass("R2")
}

// V1: verify with a wrong code fails.
func TestV1_VerifyWrongCode(t *testing.T) {
	email := uniqueEmail()
	req(http.MethodPost, "/api/auth/register", "", fmt.Sprintf(`{"email":%q,"password":"Password123!"}`, email))
	code, m, _ := req(http.MethodPost, "/api/auth/verify", "", fmt.Sprintf(`{"email":%q,"code":"000000"}`, email))
	if code != http.StatusBadRequest && code != http.StatusUnauthorized {
		t.Fatalf("verify wrong code -> %d: %v", code, m)
	}
	markPass("V1")
}

// V2: resend verification delivers a fresh code.
func TestV2_VerifyResend(t *testing.T) {
	email := uniqueEmail()
	req(http.MethodPost, "/api/auth/register", "", fmt.Sprintf(`{"email":%q,"password":"Password123!"}`, email))
	code, m, _ := req(http.MethodPost, "/api/auth/verify/resend", "", fmt.Sprintf(`{"email":%q}`, email))
	if code != http.StatusOK {
		t.Fatalf("verify/resend -> %d: %v", code, m)
	}
	if lookupCode(email) == "" {
		t.Errorf("no verification code delivered after resend")
	}
	markPass("V2")
}

// --- helpers local to auth scenarios ---

var savedBodies = map[string][]byte{}

func saveBody(id string, body []byte) { savedBodies[id] = body }

// memberEmailOf recovers the email of a member given its token (via /me). The
// demo exposes the email as `identifier` (the login identifier) and, when
// configured, as `email`; we accept either.
func memberEmailOf(t *testing.T, token string) string {
	t.Helper()
	_, m, _ := req(http.MethodGet, "/api/auth/me", token, "")
	data, _ := m["data"].(map[string]any)
	if data == nil {
		t.Fatalf("could not read member email: %v", m)
	}
	if e, ok := data["email"].(string); ok && e != "" {
		return e
	}
	if id, ok := data["identifier"].(string); ok && id != "" {
		return id
	}
	t.Fatalf("could not read member email from /me: %v", m)
	return ""
}
