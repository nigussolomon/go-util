package goauth

import (
	"bytes"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"golang.org/x/crypto/bcrypt"
	"gorm.io/gorm"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestJWTSingleSessionNonceUsesHMACAndSupportsLegacyBcrypt(t *testing.T) {
	db := authTestDB(t)
	service := newTestService(t, db, nil)
	tokens := registerTestUser(t, service)

	var user User
	if err := db.Where("email = ?", "user@example.com").First(&user).Error; err != nil {
		t.Fatal(err)
	}
	for name, h := range map[string]string{"access": user.AccessToken, "refresh": user.RefreshToken} {
		if strings.HasPrefix(h, "$2") {
			t.Fatalf("%s nonce hash unexpectedly uses bcrypt: %q", name, h)
		}
		if len(h) != 64 {
			t.Fatalf("%s nonce hash len = %d, want 64 hex chars", name, len(h))
		}
		if _, err := hex.DecodeString(h); err != nil {
			t.Fatalf("%s nonce hash is not valid hex: %v", name, err)
		}
	}

	if _, _, err := service.validateToken(tokens.AccessToken, "access"); err != nil {
		t.Fatalf("HMAC nonce validation failed: %v", err)
	}

	// Simulate legacy bcrypt hash stored on user row.
	claims, err := service.parseToken(tokens.AccessToken, "access")
	if err != nil {
		t.Fatal(err)
	}
	legacyHash, err := bcrypt.GenerateFromPassword([]byte(claims.Nonce), bcrypt.MinCost)
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Model(&User{}).Where("id = ?", user.ID).Update("access_token", string(legacyHash)).Error; err != nil {
		t.Fatal(err)
	}
	if _, _, err := service.validateToken(tokens.AccessToken, "access"); err != nil {
		t.Fatalf("legacy bcrypt nonce hash failed validation: %v", err)
	}
	if service.nonceMatches(string(legacyHash), "wrong-nonce") {
		t.Fatal("legacy bcrypt nonce matched wrong value")
	}
}

func TestJWTMultiSessionNonceUsesHMACAndSupportsLegacyBcrypt(t *testing.T) {
	db := authTestDB(t)
	service := newTestService(t, db, func(o *Options) {
		o.Session = &SessionOptions{Multi: true}
	})
	tokens := registerTestUser(t, service)

	var session Session
	if err := db.First(&session).Error; err != nil {
		t.Fatal(err)
	}
	if strings.HasPrefix(session.AccessHash, "$2") || strings.HasPrefix(session.RefreshHash, "$2") {
		t.Fatalf("multi-session hashes should not use bcrypt: access=%q refresh=%q", session.AccessHash, session.RefreshHash)
	}

	claims, err := service.parseToken(tokens.RefreshToken, "refresh")
	if err != nil {
		t.Fatal(err)
	}
	legacyHash, err := bcrypt.GenerateFromPassword([]byte(claims.Nonce), bcrypt.MinCost)
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Model(&Session{}).Where("id = ?", session.ID).Update("refresh_hash", string(legacyHash)).Error; err != nil {
		t.Fatal(err)
	}
	if _, _, err := service.validateToken(tokens.RefreshToken, "refresh"); err != nil {
		t.Fatalf("legacy bcrypt session refresh hash failed validation: %v", err)
	}
	rotated, err := service.rotateSession(claims)
	if err != nil {
		t.Fatalf("rotating legacy bcrypt session failed: %v", err)
	}
	if rotated.RefreshToken == "" {
		t.Fatal("rotated refresh token empty")
	}
	if err := db.First(&session, session.ID).Error; err != nil {
		t.Fatal(err)
	}
	if strings.HasPrefix(session.RefreshHash, "$2") {
		t.Fatalf("rotated hash should be HMAC, got %q", session.RefreshHash)
	}
}

func TestOAuthSecurityAndFieldResolution(t *testing.T) {
	if oauthHTTPClient.Timeout != 10*time.Second {
		t.Fatalf("oauthHTTPClient.Timeout = %v, want 10s", oauthHTTPClient.Timeout)
	}

	origClient := oauthHTTPClient
	t.Cleanup(func() { oauthHTTPClient = origClient })

	t.Run("linkOAuthUser sets IsVerified and IsActive", func(t *testing.T) {
		db := authTestDB(t)
		service := newTestService(t, db, func(o *Options) {
			o.OAuth = &OAuthOptions{Google: &GoogleOptions{
				ClientID: "cid", ClientSecret: "csecret", RedirectURL: "http://localhost/cb", ClientURL: "http://localhost/app",
			}}
		})
		userAny, err := service.linkOAuthUser(googleUserInfo{
			ID: "g-1", Email: "oauth@example.com", VerifiedEmail: true, Name: "OAuth User",
		})
		if err != nil {
			t.Fatal(err)
		}
		user := userAny.(*User)
		if !user.IsVerified || !user.IsActive {
			t.Fatalf("linked user IsVerified=%v IsActive=%v, want true/true", user.IsVerified, user.IsActive)
		}
	})

	t.Run("response body capped by LimitReader", func(t *testing.T) {
		service := newTestService(t, authTestDB(t), func(o *Options) {
			o.OAuth = &OAuthOptions{Google: &GoogleOptions{
				ClientID: "cid", ClientSecret: "csecret", RedirectURL: "http://localhost/cb",
			}}
		})
		big := `{"access_token":"` + strings.Repeat("a", maxOAuthResponseBytes+100) + `"}`
		oauthHTTPClient = &http.Client{
			Timeout: 10 * time.Second,
			Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
				return &http.Response{
					StatusCode: http.StatusOK,
					Body:       io.NopCloser(strings.NewReader(big)),
					Header:     make(http.Header),
				}, nil
			}),
		}
		if _, err := service.exchangeGoogleCode(t.Context(), "code"); err == nil {
			t.Fatal("expected error for oversized token response")
		}
		bigInfo := `{"id":"1","email":"a@b.com","verified_email":true,"name":"` + strings.Repeat("x", maxOAuthResponseBytes+100) + `"}`
		oauthHTTPClient = &http.Client{
			Timeout: 10 * time.Second,
			Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
				return &http.Response{
					StatusCode: http.StatusOK,
					Body:       io.NopCloser(strings.NewReader(bigInfo)),
					Header:     make(http.Header),
				}, nil
			}),
		}
		if _, err := service.googleUser(t.Context(), "tok"); err == nil {
			t.Fatal("expected error for oversized userinfo response")
		}
	})

	mockGoogle := func(email string) {
		oauthHTTPClient = &http.Client{
			Timeout: 10 * time.Second,
			Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
				var body []byte
				if strings.Contains(r.URL.Host, "oauth2.googleapis.com") {
					body, _ = json.Marshal(googleTokenResponse{AccessToken: "tok", TokenType: "Bearer"})
				} else {
					body, _ = json.Marshal(googleUserInfo{ID: "gid-123", Email: email, VerifiedEmail: true, Name: "Test"})
				}
				return &http.Response{
					StatusCode: http.StatusOK,
					Body:       io.NopCloser(bytes.NewReader(body)),
					Header:     make(http.Header),
				}, nil
			}),
		}
	}

	callback := func(router *gin.Engine, stateCookie, stateQuery string) *httptest.ResponseRecorder {
		u := "/auth/oauth/google/callback?code=ok&state=" + url.QueryEscape(stateQuery)
		req := httptest.NewRequest(http.MethodGet, u, nil)
		req.AddCookie(&http.Cookie{Name: oauthStateCookie, Value: stateCookie})
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		return rec
	}

	t.Run("rejects mismatched state", func(t *testing.T) {
		service := newTestService(t, authTestDB(t), func(o *Options) {
			o.OAuth = &OAuthOptions{Google: &GoogleOptions{
				ClientID: "cid", ClientSecret: "csecret", RedirectURL: "http://localhost/cb", ClientURL: "http://localhost/app",
			}}
		})
		router := authRouter(t, service, func(r *gin.Engine) { RegisterRoutes(r.Group("/auth"), service) })
		rec := callback(router, "expected-state", "wrong-state")
		if rec.Code != http.StatusFound || !strings.Contains(rec.Header().Get("Location"), "oauth=invalid_state") {
			t.Fatalf("status=%d location=%q", rec.Code, rec.Header().Get("Location"))
		}
	})

	t.Run("rejects deactivated user", func(t *testing.T) {
		db := authTestDB(t)
		service := newTestService(t, db, func(o *Options) {
			o.UserManagement = &UserManagementOptions{}
			o.Cookies = &CookieOptions{AccessName: "gopipe_access", RefreshName: "gopipe_refresh"}
			o.OAuth = &OAuthOptions{Google: &GoogleOptions{
				ClientID: "cid", ClientSecret: "csecret", RedirectURL: "http://localhost/cb", ClientURL: "http://localhost/app",
			}}
		})
		registerTestUser(t, service)
		db.Model(&User{}).Where("email = ?", "user@example.com").Update("is_active", false)
		mockGoogle("user@example.com")

		router := authRouter(t, service, func(r *gin.Engine) { RegisterRoutes(r.Group("/auth"), service) })
		rec := callback(router, "s1", "s1")
		if rec.Code != http.StatusFound || !strings.Contains(rec.Header().Get("Location"), "oauth=inactive") {
			t.Fatalf("status=%d location=%q", rec.Code, rec.Header().Get("Location"))
		}
		for _, ck := range rec.Result().Cookies() {
			if ck.Name == service.opts.Cookies.AccessName && ck.Value != "" {
				t.Fatalf("unexpected access cookie issued for inactive user: %q", ck.Value)
			}
		}
		var oauthCount int64
		if err := db.Model(&OAuthAccount{}).Count(&oauthCount).Error; err != nil {
			t.Fatal(err)
		}
		if oauthCount != 0 {
			t.Fatalf("oauth_accounts count = %d, want 0 for deactivated user", oauthCount)
		}
	})

	t.Run("rejects portal-denied user without persisting oauth link", func(t *testing.T) {
		db := authTestDB(t)
		service := newTestService(t, db, func(o *Options) {
			o.PortalAccess = &PortalAccessOptions{
				Enabled: true,
				Roles:   map[string][]RoleType{"admin": {RoleTypeSystem}},
			}
			o.Cookies = &CookieOptions{AccessName: "gopipe_access", RefreshName: "gopipe_refresh"}
			o.OAuth = &OAuthOptions{Google: &GoogleOptions{
				ClientID: "cid", ClientSecret: "csecret", RedirectURL: "http://localhost/cb", ClientURL: "http://localhost/app",
			}}
		})
		registerTestUser(t, service)
		mockGoogle("user@example.com")

		router := authRouter(t, service, func(r *gin.Engine) { RegisterRoutes(r.Group("/auth"), service) })
		u := "/auth/oauth/google/callback?code=ok&state=s-portal"
		req := httptest.NewRequest(http.MethodGet, u, nil)
		req.Header.Set("X-Portal-Id", "admin")
		req.AddCookie(&http.Cookie{Name: oauthStateCookie, Value: "s-portal"})
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		if rec.Code != http.StatusFound || !strings.Contains(rec.Header().Get("Location"), "oauth=portal_denied") {
			t.Fatalf("status=%d location=%q", rec.Code, rec.Header().Get("Location"))
		}
		var oauthCount int64
		if err := db.Model(&OAuthAccount{}).Count(&oauthCount).Error; err != nil {
			t.Fatal(err)
		}
		if oauthCount != 0 {
			t.Fatalf("oauth_accounts count = %d, want 0 for portal-denied user", oauthCount)
		}
	})

	t.Run("enforces MFA with OTP enabled", func(t *testing.T) {
		db := authTestDB(t)
		otpSent := false
		service := newTestService(t, db, func(o *Options) {
			o.Cookies = &CookieOptions{AccessName: "gopipe_access", RefreshName: "gopipe_refresh"}
			o.OTP = &OTPOptions{DeliverCode: func(OTPDelivery) error {
				otpSent = true
				return nil
			}}
			o.OAuth = &OAuthOptions{Google: &GoogleOptions{
				ClientID: "cid", ClientSecret: "csecret", RedirectURL: "http://localhost/cb", ClientURL: "http://localhost/app",
			}}
		})
		registerTestUser(t, service)
		db.Model(&User{}).Where("email = ?", "user@example.com").Update("mfa_enabled", true)
		mockGoogle("user@example.com")

		router := authRouter(t, service, func(r *gin.Engine) { RegisterRoutes(r.Group("/auth"), service) })
		rec := callback(router, "s2", "s2")
		if rec.Code != http.StatusFound || !strings.Contains(rec.Header().Get("Location"), "oauth=mfa_required") {
			t.Fatalf("status=%d location=%q", rec.Code, rec.Header().Get("Location"))
		}
		if !otpSent {
			t.Fatal("expected OTP challenge to be sent for MFA-enabled user")
		}
		for _, ck := range rec.Result().Cookies() {
			if ck.Name == service.opts.Cookies.AccessName && ck.Value != "" {
				t.Fatalf("unexpected access cookie issued before MFA: %q", ck.Value)
			}
		}
	})

	t.Run("blocks MFA user when OTP disabled", func(t *testing.T) {
		db := authTestDB(t)
		service := newTestService(t, db, func(o *Options) {
			o.Cookies = &CookieOptions{AccessName: "gopipe_access", RefreshName: "gopipe_refresh"}
			o.OAuth = &OAuthOptions{Google: &GoogleOptions{
				ClientID: "cid", ClientSecret: "csecret", RedirectURL: "http://localhost/cb", ClientURL: "http://localhost/app",
			}}
		})
		registerTestUser(t, service)
		db.Model(&User{}).Where("email = ?", "user@example.com").Update("mfa_enabled", true)
		mockGoogle("user@example.com")

		router := authRouter(t, service, func(r *gin.Engine) { RegisterRoutes(r.Group("/auth"), service) })
		rec := callback(router, "s3", "s3")
		if rec.Code != http.StatusFound || !strings.Contains(rec.Header().Get("Location"), "oauth=mfa_unavailable") {
			t.Fatalf("status=%d location=%q", rec.Code, rec.Header().Get("Location"))
		}
	})
}

func TestPasswordResetUsesDedicatedSecret(t *testing.T) {
	db := authTestDB(t)
	var captured string
	dedicated := "dedicated-reset-secret-0123456789abcdef"
	service := newTestService(t, db, func(o *Options) {
		o.ResetTokenSecret = dedicated
		o.PasswordReset = &PasswordResetOptions{DeliverToken: func(d OTPDelivery) error {
			captured = d.Code
			return nil
		}}
	})
	registerTestUser(t, service)
	if err := service.RequestPasswordReset(bodyContext(http.MethodPost, "/auth/password-reset/request",
		`{"email":"user@example.com"}`)); err != nil {
		t.Fatal(err)
	}
	var user User
	if err := db.Where("email = ?", "user@example.com").First(&user).Error; err != nil {
		t.Fatal(err)
	}
	if user.PasswordResetTokenHash != hashHighEntropyToken(dedicated, captured) {
		t.Fatal("reset token hash did not use ResetTokenSecret")
	}
	if user.PasswordResetTokenHash == hashHighEntropyToken(service.opts.JWTSecret, captured) {
		t.Fatal("reset token hash must not use raw JWTSecret")
	}
	if err := service.ResetPassword(bodyContext(http.MethodPost, "/auth/password-reset/reset",
		fmt.Sprintf(`{"token":%q,"newPassword":"newpassword456"}`, captured))); err != nil {
		t.Fatalf("reset with dedicated secret failed: %v", err)
	}

	// Without ResetTokenSecret, fallback is domain-separated from JWTSecret.
	fallback := newTestService(t, authTestDB(t), func(o *Options) {
		o.PasswordReset = &PasswordResetOptions{DeliverToken: func(OTPDelivery) error { return nil }}
	})
	if fallback.resetTokenSecret() == fallback.opts.JWTSecret {
		t.Fatal("fallback reset secret must be domain-separated from JWTSecret")
	}
}

func TestImpersonationHardening(t *testing.T) {
	db := authTestDB(t)
	service := newTestService(t, db, func(o *Options) {
		o.UserManagement = &UserManagementOptions{}
		o.Cookies = &CookieOptions{AccessName: "gopipe_access", RefreshName: "gopipe_refresh"}
		o.Impersonation = &ImpersonationOptions{Enabled: true, Key: "impersonation-secret-key-123456"}
	})
	adminTokens, err := service.Register(bodyContext(http.MethodPost, "/auth/register",
		`{"email":"admin@example.com","password":"password123"}`))
	if err != nil {
		t.Fatal(err)
	}
	targetTokens, err := service.Register(bodyContext(http.MethodPost, "/auth/register",
		`{"email":"target@example.com","password":"password123"}`))
	if err != nil {
		t.Fatal(err)
	}
	adminClaims, _, _ := service.validateToken(adminTokens.AccessToken, "access")
	targetClaims, targetUser, _ := service.validateToken(targetTokens.AccessToken, "access")

	sysRole, err := service.CreateRoleWithType("sys", []string{"admin.access", "admin.impersonate"}, string(RoleTypeSystem), "")
	if err != nil {
		t.Fatal(err)
	}
	userRole, err := service.CreateRoleWithType("member", []string{"posts.read"}, string(RoleTypeUser), "")
	if err != nil {
		t.Fatal(err)
	}
	_ = service.AssignRoleToUser(adminClaims.UserID, sysRole.ID)

	// No roles -> fail closed.
	if err := service.targetIsImpersonatable(targetUser, targetClaims.UserID, adminClaims.UserID, "web"); err == nil {
		t.Fatal("target with no roles must not be impersonatable")
	}

	// Dangling UserRole with nil Role -> fail closed without panicking.
	if err := db.Create(&UserRole{UserID: targetClaims.UserID, RoleID: 99999}).Error; err != nil {
		t.Fatal(err)
	}
	if err := service.targetIsImpersonatable(targetUser, targetClaims.UserID, adminClaims.UserID, "web"); err == nil {
		t.Fatal("target with nil Role link must fail closed")
	}
	db.Where("user_id = ? AND role_id = ?", targetClaims.UserID, 99999).Delete(&UserRole{})

	// Multi-role target (user + system) -> rejected because ALL roles are checked.
	_ = service.AssignRoleToUser(targetClaims.UserID, userRole.ID)
	_ = service.AssignRoleToUser(targetClaims.UserID, sysRole.ID)
	if err := service.targetIsImpersonatable(targetUser, targetClaims.UserID, adminClaims.UserID, "web"); err == nil {
		t.Fatal("target holding a system role must not be impersonatable")
	}
	_ = service.RemoveRoleFromUser(targetClaims.UserID, sysRole.ID)

	// Start impersonation for valid user-role target on web portal.
	router := authRouter(t, service, func(r *gin.Engine) { RegisterRoutes(r.Group("/auth"), service) })
	startReq := httptest.NewRequest(http.MethodPost, "/auth/impersonate/"+targetClaims.UserID, strings.NewReader(`{"portal":"web"}`))
	startReq.Header.Set("Content-Type", "application/json")
	startReq.AddCookie(&http.Cookie{Name: service.opts.Cookies.AccessName, Value: adminTokens.AccessToken})
	startReq.AddCookie(&http.Cookie{Name: service.opts.Cookies.RefreshName, Value: adminTokens.RefreshToken})
	startRec := httptest.NewRecorder()
	router.ServeHTTP(startRec, startReq)
	if startRec.Code != http.StatusOK {
		t.Fatalf("start impersonation = %d, body = %s", startRec.Code, startRec.Body.String())
	}

	var impCookie string
	for _, ck := range startRec.Result().Cookies() {
		if ck.Name == service.opts.Cookies.AccessName {
			impCookie = ck.Value
		}
	}
	if impCookie == "" {
		t.Fatal("missing impersonation access cookie")
	}

	// Disabled service rejects impersonationAuth.
	disabled := newTestService(t, db, nil)
	if _, ok := disabled.impersonationAuth(impCookie); ok {
		t.Fatal("disabled service must reject impersonation token")
	}

	// Mismatched record.TargetID fails impersonationAuth.
	var record Impersonation
	if err := db.First(&record).Error; err != nil {
		t.Fatal(err)
	}
	db.Model(&Impersonation{}).Where("id = ?", record.ID).Update("target_id", "999999")
	if _, ok := service.impersonationAuth(impCookie); ok {
		t.Fatal("mismatched target_id must fail impersonationAuth")
	}
	db.Model(&Impersonation{}).Where("id = ?", record.ID).Update("target_id", targetClaims.UserID)

	// Deactivated target fails impersonationAuth.
	db.Model(&User{}).Where("id = ?", targetClaims.UserID).Update("is_active", false)
	if _, ok := service.impersonationAuth(impCookie); ok {
		t.Fatal("inactive target must fail impersonationAuth")
	}
	db.Model(&User{}).Where("id = ?", targetClaims.UserID).Update("is_active", true)

	// Stop impersonation succeeds once and restores cookies.
	stop := func() *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, "/auth/impersonate/stop", nil)
		req.AddCookie(&http.Cookie{Name: service.opts.Cookies.AccessName, Value: impCookie})
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		return rec
	}
	firstStop := stop()
	if firstStop.Code != http.StatusOK {
		t.Fatalf("first stop = %d, body = %s", firstStop.Code, firstStop.Body.String())
	}
	// Replay stop must fail and must not re-issue admin cookies.
	secondStop := stop()
	if secondStop.Code == http.StatusOK {
		t.Fatalf("replayed stop unexpectedly succeeded: %s", secondStop.Body.String())
	}
	for _, ck := range secondStop.Result().Cookies() {
		if ck.Name == service.opts.Cookies.AccessName && ck.Value != "" {
			t.Fatalf("replayed stop re-issued access cookie: %q", ck.Value)
		}
	}
}

func TestImpersonationCanonicalizesTargetID(t *testing.T) {
	db := authTestDB(t)
	service := newTestService(t, db, func(o *Options) {
		o.UserManagement = &UserManagementOptions{}
		o.Cookies = &CookieOptions{AccessName: "gopipe_access", RefreshName: "gopipe_refresh"}
		o.Impersonation = &ImpersonationOptions{Enabled: true, Key: "impersonation-secret-key-123456"}
	})
	adminTokens, err := service.Register(bodyContext(http.MethodPost, "/auth/register",
		`{"email":"admin@example.com","password":"password123"}`))
	if err != nil {
		t.Fatal(err)
	}
	targetTokens, err := service.Register(bodyContext(http.MethodPost, "/auth/register",
		`{"email":"target@example.com","password":"password123"}`))
	if err != nil {
		t.Fatal(err)
	}
	adminClaims, _, _ := service.validateToken(adminTokens.AccessToken, "access")
	targetClaims, _, _ := service.validateToken(targetTokens.AccessToken, "access")

	sysRole, err := service.CreateRoleWithType("sys", []string{"admin.access", "admin.impersonate"}, string(RoleTypeSystem), "")
	if err != nil {
		t.Fatal(err)
	}
	userRole, err := service.CreateRoleWithType("member", []string{"posts.read"}, string(RoleTypeUser), "")
	if err != nil {
		t.Fatal(err)
	}
	_ = service.AssignRoleToUser(adminClaims.UserID, sysRole.ID)
	_ = service.AssignRoleToUser(targetClaims.UserID, userRole.ID)

	router := authRouter(t, service, func(r *gin.Engine) { RegisterRoutes(r.Group("/auth"), service) })

	// Non-canonical self-impersonation ("01" vs "1") must be rejected.
	selfReq := httptest.NewRequest(http.MethodPost, "/auth/impersonate/0"+adminClaims.UserID, strings.NewReader(`{"portal":"web"}`))
	selfReq.Header.Set("Content-Type", "application/json")
	selfReq.AddCookie(&http.Cookie{Name: service.opts.Cookies.AccessName, Value: adminTokens.AccessToken})
	selfReq.AddCookie(&http.Cookie{Name: service.opts.Cookies.RefreshName, Value: adminTokens.RefreshToken})
	selfRec := httptest.NewRecorder()
	router.ServeHTTP(selfRec, selfReq)
	if selfRec.Code != http.StatusBadRequest {
		t.Fatalf("non-canonical self impersonation = %d, want 400", selfRec.Code)
	}

	// Non-canonical target ID ("02" vs "2") resolves to canonical targetID everywhere.
	startReq := httptest.NewRequest(http.MethodPost, "/auth/impersonate/0"+targetClaims.UserID, strings.NewReader(`{"portal":"web"}`))
	startReq.Header.Set("Content-Type", "application/json")
	startReq.AddCookie(&http.Cookie{Name: service.opts.Cookies.AccessName, Value: adminTokens.AccessToken})
	startReq.AddCookie(&http.Cookie{Name: service.opts.Cookies.RefreshName, Value: adminTokens.RefreshToken})
	startRec := httptest.NewRecorder()
	router.ServeHTTP(startRec, startReq)
	if startRec.Code != http.StatusOK {
		t.Fatalf("start impersonation with non-canonical id = %d, body = %s", startRec.Code, startRec.Body.String())
	}

	var record Impersonation
	if err := db.First(&record).Error; err != nil {
		t.Fatal(err)
	}
	if record.TargetID != targetClaims.UserID {
		t.Fatalf("record.TargetID = %q, want canonical %q", record.TargetID, targetClaims.UserID)
	}

	var body struct {
		Data struct {
			Status ImpersonationStatus `json:"status"`
		} `json:"data"`
	}
	if err := json.Unmarshal(startRec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body.Data.Status.TargetID != targetClaims.UserID {
		t.Fatalf("status.TargetID = %q, want canonical %q", body.Data.Status.TargetID, targetClaims.UserID)
	}

	var impCookie string
	for _, ck := range startRec.Result().Cookies() {
		if ck.Name == service.opts.Cookies.AccessName {
			impCookie = ck.Value
		}
	}
	if _, ok := service.impersonationAuth(impCookie); !ok {
		t.Fatal("impersonation token issued for non-canonical param failed impersonationAuth")
	}
}

func TestSensitiveFieldsIncludeActualDefaultColumns(t *testing.T) {
	service := newTestService(t, authTestDB(t), nil)
	sensitive := service.sensitiveFields()
	expected := []string{
		"OTPCodeHash", "OTPCodeExpiresAt", "OTPRequestAttempts", "OTPLastSentAt", "OTPLockedUntil",
		"PasswordResetTokenHash", "PasswordResetTokenExpiresAt", "PasswordResetAttempts",
		"PasswordResetLockedUntil", "PasswordResetLastRequestedAt",
		"IsVerified", "VerifiedAt", "VerificationCodeHash", "VerificationCodeExpiresAt",
		"VerificationAttempts", "VerificationLastSentAt", "VerificationLockedUntil",
		"LoginAttempts", "LoginLockedUntil", "MFAEnabled",
	}
	for _, field := range expected {
		if !sensitive[field] {
			t.Errorf("sensitiveFields missing %q", field)
		}
	}
}

func TestRateLimitMiddlewareUsesSecurityClientIP(t *testing.T) {
	service := newTestService(t, authTestDB(t), func(o *Options) {
		o.RateLimit = &RateLimitOptions{Login: RateLimit{Limit: 1, TTLSeconds: 60}}
	})
	router := authRouter(t, service, func(r *gin.Engine) {
		// Even with Gin trusting all proxies by default, securityClientIP ignores XFF.
		r.POST("/login", service.rateLimitMiddleware("login", service.opts.RateLimit.Login), func(c *gin.Context) {
			c.Status(http.StatusOK)
		})
	})
	hit := func(remoteAddr, xff string) int {
		req := httptest.NewRequest(http.MethodPost, "/login", nil)
		req.RemoteAddr = remoteAddr
		if xff != "" {
			req.Header.Set("X-Forwarded-For", xff)
		}
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		return rec.Code
	}
	if got := hit("198.51.100.1:1234", "203.0.113.1"); got != http.StatusOK {
		t.Fatalf("first = %d, want 200", got)
	}
	if got := hit("198.51.100.1:1234", "203.0.113.2"); got != http.StatusUnauthorized {
		t.Fatalf("second with spoofed XFF = %d, want 401", got)
	}
	if got := hit("198.51.100.2:1234", "203.0.113.1"); got != http.StatusOK {
		t.Fatalf("different peer IP = %d, want 200", got)
	}
}

func TestJWTMiddlewareAndMePermissionsQueryUserRolesOnce(t *testing.T) {
	db := authTestDB(t)
	service := newTestService(t, db, func(o *Options) {
		o.PortalAccess = &PortalAccessOptions{
			Enabled: true,
			Roles:   map[string][]RoleType{"web": {RoleTypeUser}},
		}
	})
	tokens := registerTestUser(t, service)
	claims, _, _ := service.validateToken(tokens.AccessToken, "access")
	role, err := service.CreateRoleWithType("user", []string{"posts.read"}, string(RoleTypeUser), "")
	if err != nil {
		t.Fatal(err)
	}
	_ = service.AssignRoleToUser(claims.UserID, role.ID)

	userRoleQueries := 0
	if err := db.Callback().Query().After("gorm:query").Register("count_user_roles", func(tx *gorm.DB) {
		if tx.Statement.Table == "user_roles" {
			userRoleQueries++
		}
	}); err != nil {
		t.Fatal(err)
	}

	router := authRouter(t, service, func(r *gin.Engine) {
		RegisterRoutes(r.Group("/auth"), service)
	})
	req := httptest.NewRequest(http.MethodGet, "/auth/me/permissions", nil)
	req.Header.Set("Authorization", "Bearer "+tokens.AccessToken)
	req.Header.Set("X-Portal-Id", "web")
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	if userRoleQueries != 1 {
		t.Fatalf("user_roles queries = %d, want 1", userRoleQueries)
	}
	if !strings.Contains(rec.Body.String(), "posts.read") {
		t.Fatalf("expected posts.read in body: %s", rec.Body.String())
	}
}

func TestEnforceSessionLimitBatchesRevokeAndIndexesExist(t *testing.T) {
	db := authTestDB(t)
	if !db.Migrator().HasIndex(&Session{}, "ExpiresAt") {
		t.Fatal("Session.ExpiresAt missing index")
	}
	if !db.Migrator().HasIndex(&Session{}, "RevokedAt") {
		t.Fatal("Session.RevokedAt missing index")
	}

	service := newTestService(t, db, func(o *Options) {
		o.Session = &SessionOptions{Multi: true, MaxSessions: 1}
	})
	now := time.Now().UTC()
	for i := 0; i < 4; i++ {
		if err := db.Create(&Session{
			UserID: "1", AccessHash: fmt.Sprintf("a%d", i), RefreshHash: fmt.Sprintf("r%d", i),
			ExpiresAt: now.Add(time.Hour), CreatedAt: now,
		}).Error; err != nil {
			t.Fatal(err)
		}
	}

	updateCount := 0
	if err := db.Callback().Update().After("gorm:update").Register("count_session_updates", func(tx *gorm.DB) {
		if tx.Statement.Table == "sessions" {
			updateCount++
		}
	}); err != nil {
		t.Fatal(err)
	}
	if err := service.enforceSessionLimit("1"); err != nil {
		t.Fatal(err)
	}
	if updateCount != 1 {
		t.Fatalf("session revoke updates = %d, want 1 batched update", updateCount)
	}
	var active int64
	db.Model(&Session{}).Where("user_id = ? AND revoked_at IS NULL", "1").Count(&active)
	if active != 1 {
		t.Fatalf("active sessions = %d, want 1", active)
	}
}

func TestListUsersEscapesLikeWildcards(t *testing.T) {
	db := authTestDB(t)
	service := newTestService(t, db, func(o *Options) {
		o.UserManagement = &UserManagementOptions{Enabled: true, ListFields: []string{"email"}, MaxLimit: 20}
	})
	for _, email := range []string{"alice@example.com", "a_b@example.com", "100%@example.com"} {
		if _, err := service.Register(bodyContext(http.MethodPost, "/auth/register",
			fmt.Sprintf(`{"email":%q,"password":"password123"}`, email))); err != nil {
			t.Fatal(err)
		}
	}

	search := func(q string) []map[string]any {
		c, _ := gin.CreateTestContext(httptest.NewRecorder())
		c.Request = httptest.NewRequest(http.MethodGet, "/auth/users?q="+url.QueryEscape(q), nil)
		res, err := service.ListUsers(c)
		if err != nil {
			t.Fatal(err)
		}
		return res.Data
	}
	if got := search("100%"); len(got) != 1 || got[0]["email"] != "100%@example.com" {
		t.Fatalf("search 100%% = %#v", got)
	}
	if got := search("a_b"); len(got) != 1 || got[0]["email"] != "a_b@example.com" {
		t.Fatalf("search a_b = %#v", got)
	}
	if got := search("%"); len(got) != 1 || got[0]["email"] != "100%@example.com" {
		t.Fatalf("search %% = %#v", got)
	}
}

func TestUpdateMeDoesNotChangeIdentifier(t *testing.T) {
	db := authTestDB(t)
	service := newTestService(t, db, func(o *Options) {
		o.UserManagement = &UserManagementOptions{
			Enabled:      true,
			UpdateFields: []string{"email", "name"},
			ListFields:   []string{"email", "name"},
		}
	})
	tokens := registerTestUser(t, service)
	claims, _, _ := service.validateToken(tokens.AccessToken, "access")

	c := bodyContext(http.MethodPatch, "/auth/me", `{"email":"hijacked@example.com","name":"Updated"}`)
	SetCurrentUser(c, &AuthUser{ID: claims.UserID, Identifier: "user@example.com"})
	res, err := service.UpdateMe(c)
	if err != nil {
		t.Fatal(err)
	}
	if res["email"] != "user@example.com" || res["name"] != "Updated" {
		t.Fatalf("UpdateMe result = %#v, want email unchanged and name updated", res)
	}
}
