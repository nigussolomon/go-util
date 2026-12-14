package goauth

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
)

type failingRateLimitStore struct{}

func (failingRateLimitStore) Allow(context.Context, string, int, time.Duration) (bool, error) {
	return false, errors.New("rate limit store unavailable")
}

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
		t.Fatal("the per-account limit must not affect other accounts from the same IP")
	}

	// A victim locked out from one address can still recover from another, and
	// that address gets its own per-(account, IP) budget.
	otherIP, _ := gin.CreateTestContext(httptest.NewRecorder())
	otherIP.Request = httptest.NewRequest(http.MethodPost, "/auth/mfa/recover", nil)
	otherIP.Request.RemoteAddr = "203.0.113.9:1234"
	for attempt := 1; attempt <= defaultMFARecoverLimit; attempt++ {
		if !service.allowMFARecover(otherIP, "victim@example.com") {
			t.Fatalf("attempt %d from another IP rejected before reaching its limit", attempt)
		}
	}
	if service.allowMFARecover(otherIP, "victim@example.com") {
		t.Fatal("attempt beyond the per-(account, IP) limit must be rejected")
	}
}

// TestMFARecoverIgnoresForwardedFor guards the pair key against XFF rotation:
// Gin trusts forwarded headers by default, so the key must use the connection
// peer address instead of c.ClientIP().
func TestMFARecoverIgnoresForwardedFor(t *testing.T) {
	service := newTestService(t, authTestDB(t), nil)
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest(http.MethodPost, "/auth/mfa/recover", nil)
	c.Request.RemoteAddr = "198.51.100.10:1234"
	for _, forwarded := range []string{
		"203.0.113.1", "203.0.113.2", "203.0.113.3", "203.0.113.4", "203.0.113.5",
	} {
		c.Request.Header.Set("X-Forwarded-For", forwarded)
		if !service.allowMFARecover(c, "victim@example.com") {
			t.Fatalf("attempt with X-Forwarded-For %q rotated the pair key", forwarded)
		}
	}
	c.Request.Header.Set("X-Forwarded-For", "203.0.113.6")
	if service.allowMFARecover(c, "victim@example.com") {
		t.Fatal("X-Forwarded-For rotation must not bypass the pair limit")
	}
}

// TestMFARecoverUsesTrustedProxyHeader verifies that a deployment behind a
// trusted proxy can keep per-client buckets when the proxy supplies the
// original IP, while the default remains the connection peer.
func TestMFARecoverUsesTrustedProxyHeader(t *testing.T) {
	service := newTestService(t, authTestDB(t), func(opts *Options) {
		opts.TrustedClientIPHeader = "X-Forwarded-For"
	})
	contextFor := func(forwarded string) *gin.Context {
		c, _ := gin.CreateTestContext(httptest.NewRecorder())
		c.Request = httptest.NewRequest(http.MethodPost, "/auth/mfa/recover", nil)
		c.Request.RemoteAddr = "198.51.100.10:1234" // same proxy for every client
		c.Request.Header.Set("X-Forwarded-For", forwarded)
		return c
	}
	// The proxy appends, so the rightmost entry is the real client IP and the
	// leftmost entry is attacker-controlled.
	first := contextFor("203.0.113.99, 203.0.113.20")
	second := contextFor("203.0.113.98, 203.0.113.21")
	for attempt := 1; attempt <= defaultMFARecoverLimit; attempt++ {
		if !service.allowMFARecover(first, "victim@example.com") {
			t.Fatalf("first client attempt %d rejected before its cap", attempt)
		}
		if !service.allowMFARecover(second, "victim@example.com") {
			t.Fatalf("second client attempt %d rejected before its cap", attempt)
		}
	}
	if service.allowMFARecover(first, "victim@example.com") {
		t.Fatal("trusted-proxy header did not produce a per-client cap")
	}
	if service.allowMFARecover(contextFor("192.0.2.77, 203.0.113.20"), "victim@example.com") {
		t.Fatal("rotating the client-supplied leftmost entry bypassed the per-client cap")
	}
	invalid := contextFor("not-an-ip")
	if !service.allowMFARecover(invalid, "victim@example.com") {
		t.Fatal("invalid forwarded IP should fall back to the connection peer bucket")
	}
}

// TestMFARecoverTrustedProxyHops verifies that chained appending proxies can
// select the client entry by hop count instead of always using the rightmost
// proxy address.
func TestMFARecoverTrustedProxyHops(t *testing.T) {
	service := newTestService(t, authTestDB(t), func(opts *Options) {
		opts.TrustedClientIPHeader = "X-Forwarded-For"
		opts.TrustedClientIPHops = 1
	})
	contextFor := func(forwarded string) *gin.Context {
		c, _ := gin.CreateTestContext(httptest.NewRecorder())
		c.Request = httptest.NewRequest(http.MethodPost, "/auth/mfa/recover", nil)
		c.Request.RemoteAddr = "198.51.100.1:1234" // nearest proxy
		c.Request.Header.Set("X-Forwarded-For", forwarded)
		return c
	}
	// hops=1 selects the middle entry: the client IP seen by the edge proxy.
	first := contextFor("203.0.113.20, 198.51.100.10, 10.0.0.1")
	second := contextFor("203.0.113.21, 198.51.100.11, 10.0.0.1")
	for attempt := 1; attempt <= defaultMFARecoverLimit; attempt++ {
		if !service.allowMFARecover(first, "victim@example.com") {
			t.Fatalf("first client attempt %d rejected before its cap", attempt)
		}
		if !service.allowMFARecover(second, "victim@example.com") {
			t.Fatalf("second client attempt %d rejected before its cap", attempt)
		}
	}
	if service.allowMFARecover(first, "victim@example.com") {
		t.Fatal("hop count did not produce a per-client cap")
	}
	// A header shorter than the hop count falls back to the connection peer.
	if !service.allowMFARecover(contextFor("203.0.113.30"), "other@example.com") {
		t.Fatal("out-of-range hop count should fall back to the connection peer bucket")
	}
	// An invalid IP at the selected position also falls back.
	if !service.allowMFARecover(contextFor("203.0.113.40, not-an-ip, 10.0.0.1"), "third@example.com") {
		t.Fatal("invalid selected IP should fall back to the connection peer bucket")
	}
}

func TestNegativeTrustedClientIPHopsRejected(t *testing.T) {
	_, err := New(Options{
		DB:                  authTestDB(t),
		UserEntity:          User{},
		JWTSecret:           "test-secret-0123456789abcdef0123456789",
		TrustedClientIPHops: -1,
	})
	if err == nil {
		t.Fatal("New must reject a negative TrustedClientIPHops")
	}
}

// TestMFARecoverDegradesToLocalLimiterOnStoreError guards the fallback: a
// shared-store outage must tighten the cap to this process, not remove it and
// not deny every legitimate recovery unconditionally.
func TestMFARecoverDegradesToLocalLimiterOnStoreError(t *testing.T) {
	service := newTestService(t, authTestDB(t), func(opts *Options) {
		opts.RateLimit = &RateLimitOptions{Store: failingRateLimitStore{}}
	})
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest(http.MethodPost, "/auth/mfa/recover", nil)
	for attempt := 1; attempt <= defaultMFARecoverLimit; attempt++ {
		if !service.allowMFARecover(c, "victim@example.com") {
			t.Fatalf("attempt %d rejected before the local limiter reached its cap", attempt)
		}
	}
	if service.allowMFARecover(c, "victim@example.com") {
		t.Fatal("local fallback limiter must enforce the cap")
	}
}

// TestMFARecoverFallbackUsesStrictAccountCap guards against multiplying the
// fallback budget across replicas: the account key must be capped at the
// default per-client limit while the shared store is unavailable.
func TestMFARecoverFallbackUsesStrictAccountCap(t *testing.T) {
	service := newTestService(t, authTestDB(t), func(opts *Options) {
		opts.RateLimit = &RateLimitOptions{Store: failingRateLimitStore{}}
	})
	contextFor := func(remoteAddr string) *gin.Context {
		c, _ := gin.CreateTestContext(httptest.NewRecorder())
		c.Request = httptest.NewRequest(http.MethodPost, "/auth/mfa/recover", nil)
		c.Request.RemoteAddr = remoteAddr
		return c
	}
	for _, remoteAddr := range []string{
		"192.0.2.1:1234", "192.0.2.2:1234", "192.0.2.3:1234",
		"192.0.2.4:1234", "192.0.2.5:1234",
	} {
		if !service.allowMFARecover(contextFor(remoteAddr), "victim@example.com") {
			t.Fatalf("fallback account cap rejected %s before its limit", remoteAddr)
		}
	}
	if service.allowMFARecover(contextFor("192.0.2.6:1234"), "victim@example.com") {
		t.Fatal("fallback account cap must not use the larger cross-replica multiplier")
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
