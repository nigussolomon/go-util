package goauth

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
)

// TestHostAllowedUsesRequestHostOnly guards the fix for the spoofable-host
// bypass: the allowed-hosts check must only honor the actual request Host, not
// client-controlled Origin/Referer/X-Forwarded-Host headers.
func TestHostAllowedUsesRequestHostOnly(t *testing.T) {
	gin.SetMode(gin.TestMode)
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest(http.MethodGet, "http://evil.example.com/x", nil)
	c.Request.Host = "evil.example.com"
	c.Request.Header.Set("Origin", "https://allowed.example.com")
	c.Request.Header.Set("Referer", "https://allowed.example.com/page")
	c.Request.Header.Set("X-Forwarded-Host", "allowed.example.com")

	allowed := []string{"allowed.example.com"}
	if hostAllowed(c, allowed) {
		t.Fatal("hostAllowed must not trust spoofable Origin/Referer/X-Forwarded-Host")
	}

	c.Request.Host = "allowed.example.com"
	if !hostAllowed(c, allowed) {
		t.Fatal("hostAllowed should accept the actual request host")
	}

	c.Request.Host = "sub.allowed.example.com:8443"
	if !hostAllowed(c, []string{"*.allowed.example.com"}) {
		t.Fatal("hostAllowed should match wildcard patterns after stripping the port")
	}
}

// TestAPIKeyRoutesAreAdminOnly locks in that every API key management endpoint
// requires an authenticated admin. Rotation used to be registered as a plain
// JWT route inside the OTP block, so any signed-in user could rotate their own
// key and the route disappeared entirely when OTP was disabled. Management is
// admin-only for now: unauthenticated callers get 401 and non-admins get 403.
func TestAPIKeyRoutesAreAdminOnly(t *testing.T) {
	service := newTestService(t, authTestDB(t), func(o *Options) {
		o.APIKey = &APIKeyOptions{Enabled: true}
		o.OTP = nil // routes must still be registered with OTP disabled
		o.RBAC = &RBACOptions{SuperAdminPermission: "admin.access"}
	})
	router := authRouter(t, service, func(r *gin.Engine) {
		RegisterRoutes(r.Group("/auth"), service)
	})

	tokens, err := service.Register(bodyContext(http.MethodPost, "/auth/register",
		`{"email":"member@example.com","password":"password123"}`))
	if err != nil {
		t.Fatal(err)
	}

	routes := []struct{ method, path string }{
		{http.MethodPost, "/auth/api-keys"},
		{http.MethodGet, "/auth/api-keys"},
		{http.MethodDelete, "/auth/api-keys/1"},
		{http.MethodPost, "/auth/api-keys/1/rotate"},
		{http.MethodPost, "/auth/api-keys/1/roles/1"},
		{http.MethodDelete, "/auth/api-keys/1/roles/1"},
	}
	for _, route := range routes {
		if got := authRequest(router, route.method, route.path, "", "").Code; got != http.StatusUnauthorized {
			t.Errorf("%s %s without a token = %d, want 401", route.method, route.path, got)
		}
		if got := authRequest(router, route.method, route.path, "", tokens.AccessToken).Code; got != http.StatusForbidden {
			t.Errorf("%s %s as a non-admin = %d, want 403", route.method, route.path, got)
		}
	}
}

// TestMFARecoverPerAccountLimitAlwaysOn guards against the per-account cap being
// silently disabled by turning off general rate limiting: security answers are
// low-entropy, so recovery stays throttled even when RateLimit is nil.
func TestMFARecoverPerAccountLimitAlwaysOn(t *testing.T) {
	service := newTestService(t, authTestDB(t), nil)
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest(http.MethodPost, "/auth/mfa/recover", nil)

	for attempt := 1; attempt <= defaultMFARecoverLimit; attempt++ {
		if !service.allowMFARecover(c, "victim@example.com") {
			t.Fatalf("attempt %d rejected before reaching the limit", attempt)
		}
	}
	if service.allowMFARecover(c, "victim@example.com") {
		t.Fatal("attempt beyond the per-account limit must be rejected")
	}
	if !service.allowMFARecover(c, "other@example.com") {
		t.Fatal("the per-account limit must not affect other accounts")
	}
}

// TestApplyPayloadSkipsNil guards against JSON null values being stringified
// into the literal "<nil>" on the user record during registration.
func TestApplyPayloadSkipsNil(t *testing.T) {
	service := newTestService(t, authTestDB(t), nil)
	user := &User{Name: "keep"}

	service.applyPayload(user, map[string]any{"name": nil})
	if user.Name != "keep" {
		t.Fatalf("nil payload value overwrote name: %q", user.Name)
	}

	service.applyPayload(user, map[string]any{"name": "updated"})
	if user.Name != "updated" {
		t.Fatalf("name = %q, want updated", user.Name)
	}

	var typedNil *string
	service.applyPayload(user, map[string]any{"name": typedNil})
	if user.Name != "updated" {
		t.Fatalf("typed-nil pointer overwrote name with %q", user.Name)
	}
}
