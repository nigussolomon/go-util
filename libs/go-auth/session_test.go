package goauth

import (
	"net/http"
	"testing"
	"time"
)

// TestSingleSessionIsDefault locks the default behavior: without Session options,
// logging in again invalidates the previous token pair (single-session).
func TestSingleSessionIsDefault(t *testing.T) {
	service := newTestService(t, authTestDB(t), nil)
	first := registerTestUser(t, service)

	second, err := service.Login(bodyContext(http.MethodPost, "/auth/login",
		`{"email":"user@example.com","password":"password123"}`))
	if err != nil {
		t.Fatal(err)
	}

	if _, _, err := service.validateToken(first.AccessToken, "access"); err == nil {
		t.Fatal("first session still valid after a second login (single-session default violated)")
	}
	if _, _, err := service.validateToken(second.AccessToken, "access"); err != nil {
		t.Fatalf("second session invalid: %v", err)
	}
}

// TestMultiSessionConcurrentLogins verifies that two logins produce two valid,
// independent sessions when Multi is enabled.
func TestMultiSessionConcurrentLogins(t *testing.T) {
	service := newTestService(t, authTestDB(t), func(o *Options) {
		o.Session = &SessionOptions{Multi: true}
	})
	registerTestUser(t, service)

	first, err := service.Login(bodyContext(http.MethodPost, "/auth/login",
		`{"email":"user@example.com","password":"password123"}`))
	if err != nil {
		t.Fatal(err)
	}
	second, err := service.Login(bodyContext(http.MethodPost, "/auth/login",
		`{"email":"user@example.com","password":"password123"}`))
	if err != nil {
		t.Fatal(err)
	}

	for name, token := range map[string]string{"first": first.AccessToken, "second": second.AccessToken} {
		if _, _, err := service.validateToken(token, "access"); err != nil {
			t.Fatalf("%s session invalid: %v", name, err)
		}
	}
}

// TestMultiSessionRefreshIsolation verifies that refreshing one session rotates
// only that session and leaves the other intact.
func TestMultiSessionRefreshIsolation(t *testing.T) {
	service := newTestService(t, authTestDB(t), func(o *Options) {
		o.Session = &SessionOptions{Multi: true}
	})
	registerTestUser(t, service)
	login := `{"email":"user@example.com","password":"password123"}`

	first, err := service.Login(bodyContext(http.MethodPost, "/auth/login", login))
	if err != nil {
		t.Fatal(err)
	}
	second, err := service.Login(bodyContext(http.MethodPost, "/auth/login", login))
	if err != nil {
		t.Fatal(err)
	}

	refreshed, err := service.Refresh(bodyContext(http.MethodPost, "/auth/refresh",
		`{"refreshToken":"`+first.RefreshToken+`"}`))
	if err != nil {
		t.Fatal(err)
	}
	if refreshed.AccessToken == first.AccessToken {
		t.Fatal("refresh did not rotate the access token")
	}
	if _, _, err := service.validateToken(first.RefreshToken, "refresh"); err == nil {
		t.Fatal("replayed refresh token still valid after rotation")
	}

	// The other session must be untouched.
	if _, _, err := service.validateToken(second.AccessToken, "access"); err != nil {
		t.Fatalf("unrelated session was invalidated by another session's refresh: %v", err)
	}
	if _, _, err := service.validateToken(second.RefreshToken, "refresh"); err != nil {
		t.Fatalf("unrelated refresh token was invalidated by another session's refresh: %v", err)
	}
}

// TestMultiSessionLogoutIsolation verifies that logging out one session revokes
// only that session.
func TestMultiSessionLogoutIsolation(t *testing.T) {
	service := newTestService(t, authTestDB(t), func(o *Options) {
		o.Session = &SessionOptions{Multi: true}
	})
	registerTestUser(t, service)
	login := `{"email":"user@example.com","password":"password123"}`

	first, err := service.Login(bodyContext(http.MethodPost, "/auth/login", login))
	if err != nil {
		t.Fatal(err)
	}
	second, err := service.Login(bodyContext(http.MethodPost, "/auth/login", login))
	if err != nil {
		t.Fatal(err)
	}

	firstClaims, _, err := service.validateToken(first.AccessToken, "access")
	if err != nil {
		t.Fatal(err)
	}
	logoutCtx := bodyContext(http.MethodPost, "/auth/logout", "")
	SetCurrentUser(logoutCtx, &AuthUser{ID: firstClaims.UserID, SessionID: firstClaims.Sid})
	if err := service.Logout(logoutCtx); err != nil {
		t.Fatal(err)
	}

	if _, _, err := service.validateToken(first.AccessToken, "access"); err == nil {
		t.Fatal("logged-out session still valid")
	}
	if _, _, err := service.validateToken(second.AccessToken, "access"); err != nil {
		t.Fatalf("logout of one session invalidated another: %v", err)
	}
}

// TestMultiSessionMaxSessions verifies that exceeding MaxSessions revokes the
// oldest sessions.
func TestMultiSessionMaxSessions(t *testing.T) {
	service := newTestService(t, authTestDB(t), func(o *Options) {
		o.Session = &SessionOptions{Multi: true, MaxSessions: 2}
	})
	first := registerTestUser(t, service)
	login := `{"email":"user@example.com","password":"password123"}`

	second, err := service.Login(bodyContext(http.MethodPost, "/auth/login", login))
	if err != nil {
		t.Fatal(err)
	}
	third, err := service.Login(bodyContext(http.MethodPost, "/auth/login", login))
	if err != nil {
		t.Fatal(err)
	}

	// The oldest (first) must have been revoked once the cap was exceeded.
	if _, _, err := service.validateToken(first.AccessToken, "access"); err == nil {
		t.Fatal("oldest session survived MaxSessions cap")
	}
	if _, _, err := service.validateToken(second.AccessToken, "access"); err != nil {
		t.Fatalf("second session unexpectedly revoked: %v", err)
	}
	if _, _, err := service.validateToken(third.AccessToken, "access"); err != nil {
		t.Fatalf("third session unexpectedly revoked: %v", err)
	}
}

// TestMultiSessionConcurrentRefreshOnlyOneWins verifies the compare-and-swap
// hardening: two simultaneous refreshes of the same token can only succeed once.
func TestMultiSessionConcurrentRefreshOnlyOneWins(t *testing.T) {
	db := authTestDB(t)
	if sqlDB, err := db.DB(); err == nil {
		sqlDB.SetMaxOpenConns(1) // make SQLite deterministic under goroutines
	}
	service := newTestService(t, db, func(o *Options) {
		o.Session = &SessionOptions{Multi: true}
	})
	registerTestUser(t, service)
	tokens, err := service.Login(bodyContext(http.MethodPost, "/auth/login",
		`{"email":"user@example.com","password":"password123"}`))
	if err != nil {
		t.Fatal(err)
	}

	start := make(chan struct{})
	results := make(chan error, 2)
	for i := 0; i < 2; i++ {
		go func() {
			<-start
			_, err := service.Refresh(bodyContext(http.MethodPost, "/auth/refresh",
				`{"refreshToken":"`+tokens.RefreshToken+`"}`))
			results <- err
		}()
	}
	close(start)

	successes := 0
	for i := 0; i < 2; i++ {
		if err := <-results; err == nil {
			successes++
		}
	}
	if successes != 1 {
		t.Fatalf("expected exactly one successful refresh, got %d", successes)
	}
}

// TestMultiSessionLogoutAllRevokesAll verifies the logout-all endpoint behavior.
func TestMultiSessionLogoutAllRevokesAll(t *testing.T) {
	service := newTestService(t, authTestDB(t), func(o *Options) {
		o.Session = &SessionOptions{Multi: true}
	})
	registerTestUser(t, service)
	login := `{"email":"user@example.com","password":"password123"}`
	first, err := service.Login(bodyContext(http.MethodPost, "/auth/login", login))
	if err != nil {
		t.Fatal(err)
	}
	second, err := service.Login(bodyContext(http.MethodPost, "/auth/login", login))
	if err != nil {
		t.Fatal(err)
	}

	claims, _, err := service.validateToken(first.AccessToken, "access")
	if err != nil {
		t.Fatal(err)
	}
	ctx := bodyContext(http.MethodPost, "/auth/logout-all", "")
	SetCurrentUser(ctx, &AuthUser{ID: claims.UserID, SessionID: claims.Sid})
	if err := service.LogoutAll(ctx); err != nil {
		t.Fatal(err)
	}
	for name, token := range map[string]string{"first": first.AccessToken, "second": second.AccessToken} {
		if _, _, err := service.validateToken(token, "access"); err == nil {
			t.Fatalf("%s session survived logout-all", name)
		}
	}
}

// TestSessionAdminListAndRevoke verifies the admin session listing/revocation
// methods and that nonce hashes are never exposed.
func TestSessionAdminListAndRevoke(t *testing.T) {
	service := newTestService(t, authTestDB(t), func(o *Options) {
		o.Session = &SessionOptions{Multi: true}
	})
	registerTestUser(t, service)
	login := `{"email":"user@example.com","password":"password123"}`
	first, err := service.Login(bodyContext(http.MethodPost, "/auth/login", login))
	if err != nil {
		t.Fatal(err)
	}
	second, err := service.Login(bodyContext(http.MethodPost, "/auth/login", login))
	if err != nil {
		t.Fatal(err)
	}

	claims, _, err := service.validateToken(first.AccessToken, "access")
	if err != nil {
		t.Fatal(err)
	}
	userID := claims.UserID

	views, err := service.ListUserSessions(userID)
	if err != nil {
		t.Fatal(err)
	}
	// Register created one session and the two logins created two more.
	if len(views) != 3 {
		t.Fatalf("session count = %d, want 3", len(views))
	}
	for _, view := range views {
		// Sanitized view must not carry hashes (they are absent from SessionView).
		if view.ID == "" || view.UserID != userID {
			t.Fatalf("unexpected session view: %#v", view)
		}
	}

	// Revoke the first session via the admin path.
	firstClaims, _, err := service.validateToken(first.AccessToken, "access")
	if err != nil {
		t.Fatal(err)
	}
	if err := service.RevokeUserSession(userID, firstClaims.Sid); err != nil {
		t.Fatal(err)
	}
	if _, _, err := service.validateToken(first.AccessToken, "access"); err == nil {
		t.Fatal("revoked session still valid")
	}
	if _, _, err := service.validateToken(second.AccessToken, "access"); err != nil {
		t.Fatalf("admin revoke affected the wrong session: %v", err)
	}
	// Revoking again (or a foreign id) must be a clean 404.
	if err := service.RevokeUserSession(userID, firstClaims.Sid); err == nil {
		t.Fatal("double revoke should fail")
	}
	if err := service.RevokeUserSession(userID, "999999"); err == nil {
		t.Fatal("revoking a nonexistent session should fail")
	}
}

// TestPruneSessions verifies expired and long-revoked session rows are removed.
func TestPruneSessions(t *testing.T) {
	service := newTestService(t, authTestDB(t), func(o *Options) {
		o.Session = &SessionOptions{Multi: true}
	})
	registerTestUser(t, service)
	login := `{"email":"user@example.com","password":"password123"}`
	if _, err := service.Login(bodyContext(http.MethodPost, "/auth/login", login)); err != nil {
		t.Fatal(err)
	}

	// Make the session expired and long-revoked.
	old := time.Now().UTC().Add(-48 * time.Hour)
	if err := service.db.Model(&Session{}).Where("1=1").Updates(map[string]any{
		"expires_at": old, "revoked_at": &old,
	}).Error; err != nil {
		t.Fatal(err)
	}
	removed, err := service.PruneSessions()
	if err != nil {
		t.Fatal(err)
	}
	// Register + login created two sessions; both were expired/revoked.
	if removed != 2 {
		t.Fatalf("pruned rows = %d, want 2", removed)
	}
	var count int64
	if err := service.db.Model(&Session{}).Count(&count).Error; err != nil {
		t.Fatal(err)
	}
	if count != 0 {
		t.Fatalf("sessions remaining = %d, want 0", count)
	}
}

// TestMultiSessionPasswordChangeRevokesAll verifies that a password change revokes
// every session in multi-session mode.
func TestMultiSessionPasswordChangeRevokesAll(t *testing.T) {
	service := newTestService(t, authTestDB(t), func(o *Options) {
		o.Session = &SessionOptions{Multi: true}
	})
	registerTestUser(t, service)
	login := `{"email":"user@example.com","password":"password123"}`

	first, err := service.Login(bodyContext(http.MethodPost, "/auth/login", login))
	if err != nil {
		t.Fatal(err)
	}
	second, err := service.Login(bodyContext(http.MethodPost, "/auth/login", login))
	if err != nil {
		t.Fatal(err)
	}

	claims, _, err := service.validateToken(first.AccessToken, "access")
	if err != nil {
		t.Fatal(err)
	}
	change := bodyContext(http.MethodPost, "/auth/update-password",
		`{"currentPassword":"password123","newPassword":"newpassword456"}`)
	SetCurrentUser(change, &AuthUser{ID: claims.UserID, SessionID: claims.Sid})
	if err := service.ChangePassword(change); err != nil {
		t.Fatal(err)
	}

	for name, token := range map[string]string{"first": first.AccessToken, "second": second.AccessToken} {
		if _, _, err := service.validateToken(token, "access"); err == nil {
			t.Fatalf("%s session survived password change", name)
		}
	}
}

// TestMultiSessionLoginResetsLockoutCounter verifies P1-1: in multi-session mode the
// successful-login lockout reset must be persisted. issueSessionTokens does not save the
// user row on its own, so without this fix the attempts counter stays elevated and the
// next single wrong password re-locks the account.
func TestMultiSessionLoginResetsLockoutCounter(t *testing.T) {
	service := newTestService(t, authTestDB(t), func(o *Options) {
		o.LoginAttempts = &LoginAttemptOptions{MaxAttempts: 50, LockSeconds: 300}
		o.Session = &SessionOptions{Multi: true}
	})
	registerTestUser(t, service)

	// A few failed logins bump the counter but stay below MaxAttempts (no lock yet).
	for i := 0; i < 3; i++ {
		if _, err := service.Login(bodyContext(http.MethodPost, "/auth/login",
			`{"email":"user@example.com","password":"wrong"}`)); err == nil {
			t.Fatal("bad login succeeded")
		}
	}
	var before User
	if err := service.db.Where("email = ?", "user@example.com").First(&before).Error; err != nil {
		t.Fatal(err)
	}
	if before.LoginAttempts != 3 {
		t.Fatalf("attempts after failures = %d, want 3", before.LoginAttempts)
	}

	// A successful login must reset the counter and persist it in multi-session mode.
	if _, err := service.Login(bodyContext(http.MethodPost, "/auth/login",
		`{"email":"user@example.com","password":"password123"}`)); err != nil {
		t.Fatalf("good login: %v", err)
	}
	var after User
	if err := service.db.Where("email = ?", "user@example.com").First(&after).Error; err != nil {
		t.Fatal(err)
	}
	if after.LoginAttempts != 0 {
		t.Fatalf("attempts after successful login = %d, want 0 (reset not persisted)", after.LoginAttempts)
	}
}
