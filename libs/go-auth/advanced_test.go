package goauth

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	goerror "github.com/nigussolomon/go-util/libs/go-error"
)

func registerTestUser(t *testing.T, service *Service) Tokens {
	t.Helper()
	tokens, err := service.Register(bodyContext(http.MethodPost, "/auth/register",
		`{"email":"user@example.com","password":"password123"}`))
	if err != nil {
		t.Fatal(err)
	}
	return tokens
}

func TestOTPLogin(t *testing.T) {
	var captured string
	service := newTestService(t, authTestDB(t), func(options *Options) {
		options.OTP = &OTPOptions{DeliverCode: func(delivery OTPDelivery) error {
			captured = delivery.Code
			return nil
		}}
	})
	registerTestUser(t, service)

	if err := service.RequestOTP(bodyContext(http.MethodPost, "/auth/otp/request",
		`{"email":"user@example.com"}`)); err != nil {
		t.Fatal(err)
	}
	if len(captured) != 6 {
		t.Fatalf("code = %q", captured)
	}

	login, err := service.LoginWithOTP(bodyContext(http.MethodPost, "/auth/otp/login",
		`{"email":"user@example.com","otpCode":"`+captured+`"}`))
	if err != nil || login.AccessToken == "" {
		t.Fatalf("otp login = %#v, %v", login, err)
	}
	if _, err := service.LoginWithOTP(bodyContext(http.MethodPost, "/auth/otp/login",
		`{"email":"user@example.com","otpCode":"`+captured+`"}`)); err == nil {
		t.Fatal("OTP code was accepted twice")
	}
}

func TestOTPRequestCooldownDeduplicatesDelivery(t *testing.T) {
	deliveries := 0
	service := newTestService(t, authTestDB(t), func(options *Options) {
		options.OTP = &OTPOptions{DeliverCode: func(OTPDelivery) error {
			deliveries++
			return nil
		}}
	})
	registerTestUser(t, service)

	for i := 0; i < 2; i++ {
		if err := service.RequestOTP(bodyContext(http.MethodPost, "/auth/otp/request",
			`{"email":"user@example.com"}`)); err != nil {
			t.Fatal(err)
		}
	}
	if deliveries != 1 {
		t.Fatalf("deliveries = %d, want 1", deliveries)
	}
}

func TestOTPRequestDoesNotEnumerate(t *testing.T) {
	service := newTestService(t, authTestDB(t), func(options *Options) {
		options.OTP = &OTPOptions{DeliverCode: func(OTPDelivery) error { return nil }}
	})
	if err := service.RequestOTP(bodyContext(http.MethodPost, "/auth/otp/request",
		`{"email":"missing@example.com"}`)); err != nil {
		t.Fatalf("unknown identifier should be a no-op: %v", err)
	}
}

func TestPasswordReset(t *testing.T) {
	var captured string
	service := newTestService(t, authTestDB(t), func(options *Options) {
		options.PasswordReset = &PasswordResetOptions{DeliverToken: func(delivery OTPDelivery) error {
			captured = delivery.Code
			return nil
		}}
	})
	tokens := registerTestUser(t, service)

	if err := service.RequestPasswordReset(bodyContext(http.MethodPost, "/auth/password-reset/request",
		`{"email":"user@example.com"}`)); err != nil {
		t.Fatal(err)
	}
	if captured == "" {
		t.Fatal("no reset token delivered")
	}
	if err := service.ResetPassword(bodyContext(http.MethodPost, "/auth/password-reset/reset",
		`{"token":"`+captured+`","newPassword":"newpassword456"}`)); err != nil {
		t.Fatal(err)
	}
	if _, err := service.Login(bodyContext(http.MethodPost, "/auth/login",
		`{"email":"user@example.com","password":"newpassword456"}`)); err != nil {
		t.Fatalf("new password failed: %v", err)
	}
	if _, _, err := service.validateToken(tokens.AccessToken, "access"); err == nil {
		t.Fatal("old session survived password reset")
	}
}

func TestVerificationFlow(t *testing.T) {
	var captured string
	service := newTestService(t, authTestDB(t), func(options *Options) {
		options.Verification = &VerificationOptions{DeliverCode: func(delivery OTPDelivery) error {
			captured = delivery.Code
			return nil
		}}
	})
	tokens, err := service.Register(bodyContext(http.MethodPost, "/auth/register",
		`{"email":"user@example.com","password":"password123"}`))
	if err != nil {
		t.Fatal(err)
	}
	if tokens.AccessToken != "" {
		t.Fatal("tokens issued before verification")
	}
	if _, err := service.Login(bodyContext(http.MethodPost, "/auth/login",
		`{"email":"user@example.com","password":"password123"}`)); err == nil {
		t.Fatal("unverified login succeeded")
	}

	verified, err := service.VerifyAccount(bodyContext(http.MethodPost, "/auth/verify",
		`{"email":"user@example.com","code":"`+captured+`"}`))
	if err != nil || verified.AccessToken == "" {
		t.Fatalf("verify = %#v, %v", verified, err)
	}
	if _, err := service.VerifyAccount(bodyContext(http.MethodPost, "/auth/verify",
		`{"email":"user@example.com","code":"`+captured+`"}`)); err == nil {
		t.Fatal("verification code was accepted twice")
	}
	if _, err := service.Login(bodyContext(http.MethodPost, "/auth/login",
		`{"email":"user@example.com","password":"password123"}`)); err != nil {
		t.Fatalf("verified login failed: %v", err)
	}
}

func TestRBACRolesAndPermissions(t *testing.T) {
	service := newTestService(t, authTestDB(t), nil)
	tokens := registerTestUser(t, service)
	claims, _, err := service.validateToken(tokens.AccessToken, "access")
	if err != nil {
		t.Fatal(err)
	}

	role, err := service.CreateRole("admin", []string{"admin.access"})
	if err != nil {
		t.Fatal(err)
	}
	if err := service.AssignRoleToUser(claims.UserID, role.ID); err != nil {
		t.Fatal(err)
	}

	router := authRouter(t, service, func(r *gin.Engine) {
		r.GET("/admin", service.JWTMiddleware(), service.Require("admin.access"), func(c *gin.Context) {
			c.Status(http.StatusOK)
		})
	})
	if got := authRequest(router, http.MethodGet, "/admin", "", tokens.AccessToken).Code; got != http.StatusOK {
		t.Fatalf("admin status = %d", got)

	}

	other := newTestService(t, authTestDB(t), nil)
	otherTokens := registerTestUser(t, other)
	otherRouter := authRouter(t, other, func(r *gin.Engine) {
		r.GET("/admin", other.JWTMiddleware(), other.Require("admin.access"), func(c *gin.Context) {
			c.Status(http.StatusOK)
		})
	})
	if got := authRequest(otherRouter, http.MethodGet, "/admin", "", otherTokens.AccessToken).Code; got != http.StatusForbidden {
		t.Fatalf("non-admin status = %d", got)
	}
}

func TestAssignAndRemoveRolePermissions(t *testing.T) {
	service := newTestService(t, authTestDB(t), nil)
	role, err := service.CreateRole("auditor", []string{"posts.read"})
	if err != nil {
		t.Fatal(err)
	}

	if err := service.AssignPermissionsToRole(role.ID, []string{"posts.audit"}); err != nil {
		t.Fatalf("assign permissions: %v", err)
	}
	roles, err := service.GetAllRoles()
	if err != nil {
		t.Fatal(err)
	}
	var stored Role
	for _, candidate := range roles {
		if candidate.ID == role.ID {
			stored = candidate
		}
	}
	if !containsString(stored.Permissions, "posts.read") || !containsString(stored.Permissions, "posts.audit") {
		t.Fatalf("permissions after assign = %#v", stored.Permissions)
	}

	if err := service.RemovePermissionsFromRole(role.ID, []string{"posts.read"}); err != nil {
		t.Fatalf("remove permissions: %v", err)
	}
	roles, err = service.GetAllRoles()
	if err != nil {
		t.Fatal(err)
	}
	for _, candidate := range roles {
		if candidate.ID == role.ID {
			stored = candidate
		}
	}
	if containsString(stored.Permissions, "posts.read") || !containsString(stored.Permissions, "posts.audit") {
		t.Fatalf("permissions after remove = %#v", stored.Permissions)
	}
}

func containsString(values []string, want string) bool {
	for _, value := range values {
		if value == want {
			return true
		}
	}
	return false
}

func TestSuperAdminBypass(t *testing.T) {
	service := newTestService(t, authTestDB(t), func(options *Options) {
		options.RBAC = &RBACOptions{SuperAdminPermission: "admin.access"}
	})
	context := bodyContext(http.MethodGet, "/x", "")
	SetCurrentUser(context, &AuthUser{ID: "1", Permissions: []string{"admin.access"}})
	response := httptest.NewRecorder()
	router := authRouter(t, service, func(r *gin.Engine) {
		r.GET("/x", func(c *gin.Context) {
			SetCurrentUser(c, &AuthUser{ID: "1", Permissions: []string{"admin.access"}})
			c.Next()
		}, service.Require("anything.at.all"), func(c *gin.Context) { c.Status(http.StatusOK) })
	})
	router.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/x", nil))
	if response.Code != http.StatusOK {
		t.Fatalf("super admin status = %d", response.Code)
	}
}

func TestUserManagementWhitelists(t *testing.T) {
	service := newTestService(t, authTestDB(t), func(options *Options) {
		options.UserManagement = &UserManagementOptions{
			Permission: "admin.access", CreateFields: []string{"name"},
			ListFields: []string{"name", "email"},
		}
	})
	admin := bodyContext(http.MethodPost, "/auth/users", `{"email":"new@example.com","name":"New","isActive":false}`)
	SetCurrentUser(admin, &AuthUser{ID: "1", Permissions: []string{"admin.access"}})
	created, err := service.CreateUser(admin)
	if err != nil {
		t.Fatal(err)
	}
	if created["name"] != "New" || created["email"] != "new@example.com" {
		t.Fatalf("created = %#v", created)
	}
	if _, ok := created["password"]; ok {
		t.Fatal("password leaked")
	}

	deactivate := bodyContext(http.MethodPost, "/auth/users/1/deactivate", "")
	deactivate.Params = gin.Params{{Key: "id", Value: "1"}, {Key: "userId", Value: "1"}}
	SetCurrentUser(deactivate, &AuthUser{ID: "1", Permissions: []string{"admin.access"}})
	if err := service.setActive(deactivate, false); err != nil {
		t.Fatal(err)
	}
	var user User
	if err := service.db.First(&user, 1).Error; err != nil || user.IsActive {
		t.Fatalf("deactivate failed: %#v, %v", user, err)
	}
}

func TestAPIKeyAuthentication(t *testing.T) {
	service := newTestService(t, authTestDB(t), func(options *Options) {
		options.APIKey = &APIKeyOptions{}
	})
	registerTestUser(t, service)
	apiRole, err := service.CreateRoleWithType("api-ci", []string{"posts.read"}, string(RoleTypeAPI), "CI role")
	if err != nil {
		t.Fatal(err)
	}
	context := bodyContext(http.MethodPost, "/auth/api-keys", fmt.Sprintf(`{"name":"ci","roleIds":[%d]}`, apiRole.ID))
	SetCurrentUser(context, &AuthUser{ID: "1", Permissions: []string{"admin.access"}})
	key, err := service.CreateAPIKey(context)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(key.Key, "nuk_live_") {
		t.Fatalf("raw key = %q", key.Key)
	}

	router := authRouter(t, service, func(r *gin.Engine) {
		r.GET("/protected", service.JWTMiddleware(), func(c *gin.Context) {
			c.JSON(http.StatusOK, gin.H{"id": CurrentUser(c).ID})
		})
	})
	req := httptest.NewRequest(http.MethodGet, "/protected", nil)
	req.Header.Set("x-api-key", key.Key)
	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, req)
	if recorder.Code != http.StatusOK {
		t.Fatalf("api key status = %d, body = %q", recorder.Code, recorder.Body.String())
	}

	revokeContext := bodyContext(http.MethodDelete, "/auth/api-keys/1", "")
	SetCurrentUser(revokeContext, &AuthUser{ID: "1", Permissions: []string{"admin.access"}})
	if err := service.RevokeAPIKey(1, key.ID); err != nil {
		t.Fatal(err)
	}
	_ = revokeContext
	if _, err := service.validateAPIKey(nil, key.Key); err == nil {
		t.Fatal("revoked key still valid")
	}
}

// TestAPIKeyAuthenticationHashedLookup verifies the O(1) SHA-256 lookup resolves
// the correct key/user (not a first-match scan over all keys) and rejects a bogus
// key. This is the regression guard for the API-key DoS fix in validateAPIKey.
func TestAPIKeyAuthenticationHashedLookup(t *testing.T) {
	service := newTestService(t, authTestDB(t), func(options *Options) {
		options.APIKey = &APIKeyOptions{}
	})
	registerWith := func(email string) {
		if _, err := service.Register(bodyContext(http.MethodPost, "/auth/register",
			fmt.Sprintf(`{"email":%q,"password":"password123"}`, email))); err != nil {
			t.Fatal(err)
		}
	}
	registerWith("user1@example.com")
	registerWith("user2@example.com")

	apiRole, err := service.CreateRoleWithType("api-lookup", []string{"posts.read"}, string(RoleTypeAPI), "Lookup role")
	if err != nil {
		t.Fatal(err)
	}
	c1 := bodyContext(http.MethodPost, "/auth/api-keys", fmt.Sprintf(`{"name":"k1","roleIds":[%d]}`, apiRole.ID))
	SetCurrentUser(c1, &AuthUser{ID: "1", Permissions: []string{"admin.access"}})
	k1, err := service.CreateAPIKey(c1)
	if err != nil {
		t.Fatal(err)
	}
	c2 := bodyContext(http.MethodPost, "/auth/api-keys", fmt.Sprintf(`{"name":"k2","roleIds":[%d]}`, apiRole.ID))
	SetCurrentUser(c2, &AuthUser{ID: "2", Permissions: []string{"admin.access"}})
	k2, err := service.CreateAPIKey(c2)
	if err != nil {
		t.Fatal(err)
	}

	u1, err := service.validateAPIKey(nil, k1.Key)
	if err != nil {
		t.Fatalf("validate k1: %v", err)
	}
	if fmt.Sprint(u1.ID) != "1" {
		t.Fatalf("k1 resolved user %v, want 1", u1.ID)
	}
	u2, err := service.validateAPIKey(nil, k2.Key)
	if err != nil {
		t.Fatalf("validate k2: %v", err)
	}
	if fmt.Sprint(u2.ID) != "2" {
		t.Fatalf("k2 resolved user %v, want 2", u2.ID)
	}
	if _, err := service.validateAPIKey(nil, "nuk_live_"+strings.Repeat("z", 40)); err == nil {
		t.Fatal("bogus key unexpectedly valid")
	}
}

func TestOnboardingFlow(t *testing.T) {
	var captured string
	service := newTestService(t, authTestDB(t), func(options *Options) {
		options.Onboarding = &OnboardingOptions{DeliverCode: func(delivery OTPDelivery) error {
			captured = delivery.Code
			return nil
		}}
	})
	agent := bodyContext(http.MethodPost, "/auth/onboarding/start", `{"email":"invitee@example.com"}`)
	SetCurrentUser(agent, &AuthUser{ID: "1", Permissions: []string{"onboarding.start"}})
	if err := service.StartOnboarding(agent); err != nil {
		t.Fatal(err)
	}
	if len(captured) != 6 {
		t.Fatalf("code = %q", captured)
	}

	complete := bodyContext(http.MethodPost, "/auth/onboarding/complete",
		`{"email":"invitee@example.com","code":"`+captured+`"}`)
	SetCurrentUser(complete, &AuthUser{ID: "1", Permissions: []string{"onboarding.complete"}})
	token, err := service.CompleteOnboarding(complete)
	if err != nil || token == "" {
		t.Fatalf("complete = %q, %v", token, err)
	}

	create := bodyContext(http.MethodPost, "/auth/onboarding/user", `{"email":"invitee@example.com"}`)
	SetCurrentUser(create, &AuthUser{ID: "invitee@example.com"})
	if _, err := service.CreateUserFromOnboarding(create); err != nil {
		t.Fatal(err)
	}
	var user User
	if err := service.db.Where("email = ?", "invitee@example.com").First(&user).Error; err != nil {
		t.Fatalf("user not created: %v", err)
	}
	if user.Password != "" {
		t.Fatal("onboarded user has a password")
	}
}

func TestRateLimiting(t *testing.T) {
	service := newTestService(t, authTestDB(t), func(options *Options) {
		options.RateLimit = &RateLimitOptions{Login: RateLimit{Limit: 1, TTLSeconds: 60}}
	})
	router := authRouter(t, service, func(r *gin.Engine) {
		r.POST("/login", service.rateLimitMiddleware("login", service.opts.RateLimit.Login), func(c *gin.Context) {
			c.Status(http.StatusOK)
		})
	})
	first := authRequest(router, http.MethodPost, "/login", "", "")
	second := authRequest(router, http.MethodPost, "/login", "", "")
	if first.Code != http.StatusOK || second.Code != http.StatusUnauthorized {
		t.Fatalf("statuses = %d, %d", first.Code, second.Code)
	}
	var body goerror.ErrorBody
	if err := json.Unmarshal(second.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body.Code != string(goerror.AuthInvalidCredentials) {
		t.Fatalf("code = %q", body.Code)
	}
}

// TestRateLimitingIgnoresXForwardedFor proves the limiter keys on the real remote
// address, not a client-supplied X-Forwarded-For. Two requests with DIFFERENT
// spoofed XFF values but the same real peer must share one window, so the second
// is rejected. If XFF were trusted they would be keyed separately and both pass —
// the exact bypass this guards against.
func TestRateLimitingIgnoresXForwardedFor(t *testing.T) {
	service := newTestService(t, authTestDB(t), func(options *Options) {
		options.RateLimit = &RateLimitOptions{Login: RateLimit{Limit: 1, TTLSeconds: 60}}
	})
	router := authRouter(t, service, func(r *gin.Engine) {
		// Mirror the demo: trust no proxy, so ClientIP() reflects the real remote
		// address and ignores client-supplied X-Forwarded-For.
		_ = r.SetTrustedProxies(nil)
		r.POST("/login", service.rateLimitMiddleware("login", service.opts.RateLimit.Login), func(c *gin.Context) {
			c.Status(http.StatusOK)
		})
	})
	hit := func(xff string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, "/login", nil)
		if xff != "" {
			req.Header.Set("X-Forwarded-For", xff)
		}
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		return rec
	}
	first := hit("1.2.3.4")
	second := hit("9.9.9.9")
	if first.Code != http.StatusOK {
		t.Fatalf("first = %d", first.Code)
	}
	if second.Code != http.StatusUnauthorized {
		t.Fatalf("second (spoofed XFF) = %d, want 401 (XFF must be ignored)", second.Code)
	}
}

func TestLoginLockout(t *testing.T) {
	service := newTestService(t, authTestDB(t), func(options *Options) {
		options.LoginAttempts = &LoginAttemptOptions{MaxAttempts: 2, LockSeconds: 300}
	})
	registerTestUser(t, service)
	for index := 0; index < 2; index++ {
		if _, err := service.Login(bodyContext(http.MethodPost, "/auth/login",
			`{"email":"user@example.com","password":"wrong"}`)); err == nil {
			t.Fatal("bad login succeeded")
		}
	}
	if _, err := service.Login(bodyContext(http.MethodPost, "/auth/login",
		`{"email":"user@example.com","password":"password123"}`)); err == nil {
		t.Fatal("locked account accepted correct password")
	}
}

func TestRegisterRoutesWithAllFeatures(t *testing.T) {
	service := newTestService(t, authTestDB(t), func(options *Options) {
		options.OTP = &OTPOptions{DeliverCode: func(OTPDelivery) error { return nil }}
		options.PasswordReset = &PasswordResetOptions{DeliverToken: func(OTPDelivery) error { return nil }}
		options.Verification = &VerificationOptions{DeliverCode: func(OTPDelivery) error { return nil }}
		options.Onboarding = &OnboardingOptions{DeliverCode: func(OTPDelivery) error { return nil }}
		options.RBAC = &RBACOptions{SuperAdminPermission: "admin.access"}
		options.APIKey = &APIKeyOptions{}
		options.UserManagement = &UserManagementOptions{}
		options.RateLimit = &RateLimitOptions{}
		options.LoginAttempts = &LoginAttemptOptions{}
	})

	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.Use(goerror.LocalizedErrorHandler(goerror.Options{}))
	RegisterRoutes(router.Group("/auth"), service)

	// A representative sample of registered routes must exist.
	for _, path := range []string{
		"/auth/register", "/auth/login", "/auth/otp/request",
		"/auth/password-reset/reset", "/auth/verify", "/auth/onboarding/user",
		"/auth/roles", "/auth/users", "/auth/api-keys",
	} {
		matched := false
		for _, route := range router.Routes() {
			if route.Path == path {
				matched = true
				break
			}
		}
		if !matched {
			t.Fatalf("route %s not registered", path)
		}
	}
}

func TestBuildCRUDPermissions(t *testing.T) {
	registry := &PermissionRegistry{Resources: []PermissionResource{{
		Resource: "posts", Permissions: []string{
			"read", "create", "update", "delete", "audit",
			"changeStatus", "submit", "approve", "reject",
		},
	}}}
	permissions := BuildCRUDPermissions(registry, "posts", nil, true)
	if permissions["findAll"] != "posts.read" || permissions["create"] != "posts.create" {
		t.Fatalf("permissions = %#v", permissions)
	}
	if permissions["changeStatus"] != "posts.changeStatus" ||
		permissions["submitApproval"] != "posts.submit" ||
		permissions["approveApproval"] != "posts.approve" ||
		permissions["rejectApproval"] != "posts.reject" {
		t.Fatalf("approval permissions = %#v", permissions)
	}
}

func TestBuildCRUDPermissionsStrictPanicsOnMissing(t *testing.T) {
	registry := &PermissionRegistry{Resources: []PermissionResource{{
		Resource: "posts", Permissions: []string{"read"}, // missing most actions
	}}}
	defer func() {
		if recover() == nil {
			t.Fatal("expected panic for undeclared action in strict mode")
		}
	}()
	BuildCRUDPermissions(registry, "posts", nil, true)
}
