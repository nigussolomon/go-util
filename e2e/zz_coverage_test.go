package e2e

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
)

// routeIgnored reports whether a registered/documented route matches an IgnoredRoute.
// Ignored routes use an optional trailing "/*any" treated as a path prefix.
func routeIgnored(route string) bool {
	for _, ig := range IgnoredRoutes {
		parts := strings.SplitN(ig.Route, " ", 2)
		if len(parts) != 2 {
			continue
		}
		method, pathPrefix := parts[0], strings.TrimSuffix(parts[1], "/*any")
		if !strings.HasPrefix(route, method+" ") {
			continue
		}
		routePath := strings.TrimPrefix(route, method+" ")
		if pathPrefix == "" || strings.HasPrefix(routePath, pathPrefix) {
			return true
		}
	}
	return false
}

// TestCoverageGate is the fail-closed verification:
//   - every registered gin route must be covered by a scenario or an ignored route
//   - every documented swagger path must be covered by a scenario or an ignored route
//   - every manifest scenario must have been exercised (markPass)
//   - no scenario may reference a route that is never registered (phantom routes)
func TestCoverageGate(t *testing.T) {
	claimedRoutes := map[string]bool{}
	for _, s := range Manifest {
		claimedRoutes[s.Route] = true
	}

	// 1. Registered routes parsed from the gin debug log of the bulk server.
	ginRoutes := parseGinRoutes(ginLogPath)
	if len(ginRoutes) == 0 {
		t.Fatalf("no gin routes parsed from %s; is GIN_MODE=debug set on the server?", ginLogPath)
	}
	registeredSet := map[string]bool{}
	for _, r := range ginRoutes {
		registeredSet[r] = true
		if !claimedRoutes[r] && !routeIgnored(r) {
			t.Errorf("UNCOVERED registered route: %s (add a manifest scenario)", r)
		}
	}

	// 2. Documented swagger paths.
	for _, p := range docPaths(t) {
		if !claimedRoutes[p] && !routeIgnored(p) {
			t.Errorf("UNCOVERED documented path: %s (add a manifest scenario)", p)
		}
	}

	// 3. Every manifest scenario must have been exercised by a passing test.
	resultsMu.Lock()
	defer resultsMu.Unlock()
	for _, s := range Manifest {
		if !results[s.ID] {
			t.Errorf("SCENARIO NOT EXERCISED: %s route=%s claims=%v", s.ID, s.Route, s.Claims)
		}
	}

	// 4. No scenario may reference a route that is never registered (phantom route).
	for _, s := range Manifest {
		if !registeredSet[s.Route] && !routeIgnored(s.Route) {
			t.Errorf("PHANTOM scenario route (never registered): %s -> %s", s.ID, s.Route)
		}
	}
}

// TestSecretSweep fails the run if any secret leaks into a response body.
func TestSecretSweep(t *testing.T) {
	recMu.Lock()
	bodies := append([]recordedBody{}, recorded...)
	recMu.Unlock()

	// The raw API key must appear in exactly one body (the create-key response),
	// which is marked exempt, and nowhere else.
	for _, rawKey := range rawAPIKeys {
		exemptCount := 0
		for _, b := range bodies {
			if b.exempt {
				if strings.Contains(b.body, rawKey) {
					exemptCount++
				}
			} else if strings.Contains(b.body, rawKey) {
				t.Errorf("RAW API KEY leaked into a non-exempt response body:\n%s", truncate(b.body, 400))
			}
		}
		if exemptCount != 1 {
			t.Errorf("expected exactly one exempt response containing a raw API key, got %d", exemptCount)
		}
	}

	// Forbidden literals (static secrets) must never appear in any response body.
	// Note:
	//   - JWTs (prefix "eyJ") are bearer tokens returned by design on login/refresh.
	//   - The MinIO access key ("minioadmin") legitimately appears in presigned S3
	//     upload URLs (X-Amz-Credential=...); the secret key is never exposed.
	//   - The API-key prefix ("nuk_live_") is public metadata returned by list
	//     responses; only the full raw key is secret and is checked above.
	forbidden := []string{
		"demo-jwt-secret",
		"demo-refresh-secret",
		"password123",
	}
	forbiddenSQL := []string{"ERROR:", "duplicate key", "SELECT ", "violates unique", "pg: "}
	for _, b := range bodies {
		// The single exempt body is the create-key response, which is allowed to
		// carry the raw API key; do not secret-sweep it.
		if b.exempt {
			continue
		}
		for _, f := range forbidden {
			if strings.Contains(b.body, f) {
				t.Errorf("forbidden literal %q leaked into response body:\n%s", f, truncate(b.body, 400))
			}
		}
		for _, s := range forbiddenSQL {
			if strings.Contains(b.body, s) {
				t.Errorf("SQL error leaked into response body (%q):\n%s", s, truncate(b.body, 400))
			}
		}
	}
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "…"
}

// auditTrailDump returns the concatenated JSON of every audit row reachable via
// the admin audit-read endpoint. The audit trail is persisted server-side, so we
// fetch it through the public API (the suite is stdlib-only and must not open a
// direct DB connection) and scan the captured request/response/before/after
// evidence for secret literals. It uses the unscoped global /api/auditlogs so the
// sweep can see cross-entity auth events (whose request bodies carry passwords).
func auditTrailDump(t *testing.T) string {
	t.Helper()
	var parts []string
	page := 1
	const limit = 100
	for {
		path := fmt.Sprintf("/api/auditlogs?limit=%d&page=%d", limit, page)
		code, m, raw := req(http.MethodGet, path, adminTok(), "")
		if code != http.StatusOK {
			t.Fatalf("audit trail fetch -> %d: %v", code, m)
		}
		parts = append(parts, string(raw))
		rows, ok := m["data"].([]any)
		if !ok || len(rows) == 0 {
			break
		}
		if len(rows) < limit {
			break
		}
		page++
	}
	return strings.Join(parts, "")
}

// TestAuditSecretSweep is the audit-specific half of the secret sweep: it fails
// the run if any forbidden literal or the per-run AU6 test secret survives into
// the persisted audit_logs.details. The request/response bodies captured there
// are exactly where a leaked password or token would land.
func TestAuditSecretSweep(t *testing.T) {
	dump := auditTrailDump(t)

	// The explicit secret planted by TestAU6 must be redacted everywhere.
	if dump != "" {
		forbidden := []string{
			"demo-jwt-secret",
			"demo-refresh-secret",
			"password123",
			"super-secret-audit-value",
		}
		for _, f := range forbidden {
			if strings.Contains(dump, f) {
				t.Errorf("forbidden literal %q leaked into persisted audit trail:\n%s", f, truncate(dump, 600))
			}
		}
		for _, rawKey := range rawAPIKeys {
			if strings.Contains(dump, rawKey) {
				t.Errorf("raw API key leaked into persisted audit trail:\n%s", truncate(dump, 600))
			}
		}
		// Authorization header must never be stored, and redacted bodies use "***".
		if strings.Contains(dump, "\"authorization\"") {
			t.Errorf("Authorization header key present in audit trail:\n%s", truncate(dump, 600))
		}
	}
}

var _ = fmt.Sprint
