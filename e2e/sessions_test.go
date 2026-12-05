package e2e

import (
	"fmt"
	"net/http"
	"testing"
)

// multiReq targets the multi-session server (SESSION_MULTI=true).
func multiReq(method, path, token, body string) (int, map[string]any, []byte) {
	return do(multiURL, method, path, token, body)
}

// multiLogin logs a user into the multi-session server and returns the token pair.
func multiLogin(t *testing.T, email, password string) map[string]any {
	t.Helper()
	code, m, _ := multiReq(http.MethodPost, "/api/auth/login", "",
		fmt.Sprintf(`{"email":%q,"password":%q}`, email, password))
	if code != http.StatusOK {
		t.Fatalf("multi login %s -> %d: %v", email, code, m)
	}
	data, _ := m["data"].(map[string]any)
	return data
}

// multiMember registers + verifies a fresh user on the bulk server, then returns
// its credentials. The user is verified, so it can log into the multi server.
func multiMember(t *testing.T) (email, password string) {
	t.Helper()
	email = uniqueEmail()
	password = "Password123!"
	registerAndVerify(email, password)
	return email, password
}

// MS1: multi-session allows two concurrent logins; both access tokens work.
func TestMS1_MultiSessionConcurrent(t *testing.T) {
	email, pw := multiMember(t)
	a := multiLogin(t, email, pw)
	b := multiLogin(t, email, pw)

	for name, s := range map[string]map[string]any{"first": a, "second": b} {
		code, m, _ := multiReq(http.MethodGet, "/api/auth/me", s["accessToken"].(string), "")
		if code != http.StatusOK {
			t.Errorf("%s session /me -> %d, want 200: %v", name, code, m)
		}
	}
	markPass("MS1")
}

// MS2: refreshing one session rotates only it; the other session stays valid.
func TestMS2_MultiSessionRefreshIsolation(t *testing.T) {
	email, pw := multiMember(t)
	a := multiLogin(t, email, pw)
	b := multiLogin(t, email, pw)

	code, refreshed, _ := multiReq(http.MethodPost, "/api/auth/refresh", "",
		fmt.Sprintf(`{"refreshToken":%q}`, a["refreshToken"].(string)))
	if code != http.StatusOK {
		t.Fatalf("refresh session A -> %d: %v", code, refreshed)
	}
	// The old refresh token must now be rejected (rotation).
	replay, _, _ := multiReq(http.MethodPost, "/api/auth/refresh", "",
		fmt.Sprintf(`{"refreshToken":%q}`, a["refreshToken"].(string)))
	if replay != http.StatusUnauthorized {
		t.Errorf("replayed refresh token -> %d, want 401", replay)
	}
	// Session B is untouched by session A's refresh.
	if c, _, _ := multiReq(http.MethodGet, "/api/auth/me", b["accessToken"].(string), ""); c != http.StatusOK {
		t.Errorf("session B access token invalidated by A's refresh: %d", c)
	}
	if c, _, _ := multiReq(http.MethodPost, "/api/auth/refresh", "",
		fmt.Sprintf(`{"refreshToken":%q}`, b["refreshToken"].(string))); c != http.StatusOK {
		t.Errorf("session B refresh token invalidated by A's refresh: %d", c)
	}
	markPass("MS2")
}

// MS3: logging out one session revokes only that session.
func TestMS3_MultiSessionLogoutIsolation(t *testing.T) {
	email, pw := multiMember(t)
	a := multiLogin(t, email, pw)
	b := multiLogin(t, email, pw)

	code, m, _ := multiReq(http.MethodPost, "/api/auth/logout", a["accessToken"].(string), "")
	if code != http.StatusOK {
		t.Fatalf("logout session A -> %d: %v", code, m)
	}
	if c, _, _ := multiReq(http.MethodGet, "/api/auth/me", a["accessToken"].(string), ""); c != http.StatusUnauthorized {
		t.Errorf("session A still valid after logout: %d", c)
	}
	if c, _, _ := multiReq(http.MethodGet, "/api/auth/me", b["accessToken"].(string), ""); c != http.StatusOK {
		t.Errorf("session B invalidated by A's logout: %d", c)
	}
	markPass("MS3")
}

// MS5: logout-all invalidates every session of the caller.
func TestMS5_LogoutAll(t *testing.T) {
	email, pw := multiMember(t)
	a := multiLogin(t, email, pw)
	b := multiLogin(t, email, pw)

	code, m, _ := multiReq(http.MethodPost, "/api/auth/logout-all", a["accessToken"].(string), "")
	if code != http.StatusOK {
		t.Fatalf("logout-all -> %d: %v", code, m)
	}
	for name, s := range map[string]map[string]any{"first": a, "second": b} {
		if c, _, _ := multiReq(http.MethodGet, "/api/auth/me", s["accessToken"].(string), ""); c != http.StatusUnauthorized {
			t.Errorf("%s session still valid after logout-all: %d", name, c)
		}
	}
	markPass("MS5")
}

// userIDFromMe returns the current user's id via /me (a string).
func userIDFromMe(t *testing.T, token string) string {
	t.Helper()
	_, m, _ := req(http.MethodGet, "/api/auth/me", token, "")
	data, _ := m["data"].(map[string]any)
	if data == nil {
		t.Fatalf("could not read /me: %v", m)
	}
	return fmt.Sprint(data["id"])
}

// MS6: an admin can list a user's sessions; nonce hashes are never exposed.
func TestMS6_ListUserSessions(t *testing.T) {
	email, pw := multiMember(t)
	multiLogin(t, email, pw)
	multiLogin(t, email, pw)
	uid := userIDFromMe(t, login(email, pw))

	code, m, _ := req(http.MethodGet, "/api/auth/users/"+uid+"/sessions", adminTok(), "")
	if code != http.StatusOK {
		t.Fatalf("list sessions -> %d: %v", code, m)
	}
	arr, ok := m["data"].([]any)
	if !ok || len(arr) != 2 {
		t.Fatalf("sessions data = %#v, want 2 entries", m["data"])
	}
	for _, item := range arr {
		view, _ := item.(map[string]any)
		for _, secret := range []string{"accessHash", "refreshHash", "nonce"} {
			if _, present := view[secret]; present {
				t.Errorf("session view leaked %q: %#v", secret, view)
			}
		}
		if view["userId"] != uid || view["id"] == nil {
			t.Errorf("unexpected session view: %#v", view)
		}
	}
	markPass("MS6")
}

// MS7: an admin can revoke one session; the target token dies, others survive,
// and a repeat revoke is a clean 404.
func TestMS7_RevokeUserSession(t *testing.T) {
	email, pw := multiMember(t)
	multiLogin(t, email, pw)
	second := multiLogin(t, email, pw)
	uid := userIDFromMe(t, login(email, pw))

	_, lm, _ := req(http.MethodGet, "/api/auth/users/"+uid+"/sessions", adminTok(), "")
	arr, ok := lm["data"].([]any)
	if !ok || len(arr) != 2 {
		t.Fatalf("sessions data = %#v, want 2 entries", lm["data"])
	}
	// Newest session is first (ORDER BY id DESC) and belongs to the second login.
	sid := fmt.Sprint(arr[0].(map[string]any)["id"])
	code, m, _ := req(http.MethodDelete, "/api/auth/users/"+uid+"/sessions/"+sid, adminTok(), "")
	if code != http.StatusOK {
		t.Fatalf("revoke session -> %d: %v", code, m)
	}
	if c, _, _ := multiReq(http.MethodGet, "/api/auth/me", second["accessToken"].(string), ""); c != http.StatusUnauthorized {
		t.Errorf("revoked session still valid: %d", c)
	}
	// Repeating the revoke (now already revoked) returns 404.
	if c, _, _ := req(http.MethodDelete, "/api/auth/users/"+uid+"/sessions/"+sid, adminTok(), ""); c != http.StatusNotFound {
		t.Errorf("repeat revoke -> %d, want 404", c)
	}
	markPass("MS7")
}

// MS4: exceeding SESSION_MAX revokes the oldest session, keeping the newest.
func TestMS4_MultiSessionMaxSessions(t *testing.T) {
	email, pw := multiMember(t)
	s1 := multiLogin(t, email, pw)
	s2 := multiLogin(t, email, pw)
	s3 := multiLogin(t, email, pw)
	s4 := multiLogin(t, email, pw) // SESSION_MAX=3 on the multi server

	if c, _, _ := multiReq(http.MethodGet, "/api/auth/me", s1["accessToken"].(string), ""); c != http.StatusUnauthorized {
		t.Errorf("oldest session survived the cap: %d, want 401", c)
	}
	for name, s := range map[string]map[string]any{"s2": s2, "s3": s3, "s4": s4} {
		if c, _, _ := multiReq(http.MethodGet, "/api/auth/me", s["accessToken"].(string), ""); c != http.StatusOK {
			t.Errorf("%s invalid after cap enforcement: %d", name, c)
		}
	}
	markPass("MS4")
}
