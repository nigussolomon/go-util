package e2e

import (
	"net/http"
	"testing"
)

// errShape extracts the standardized go-error body fields.
type errShape struct {
	Status     string
	Code       string
	Message    string
	StatusCode float64
	Details    any
	Path       string
	Timestamp  string
}

func asErr(m map[string]any) errShape {
	return errShape{
		Status:     str(m, "status"),
		Code:       str(m, "code"),
		Message:    str(m, "message"),
		StatusCode: num(m, "statusCode"),
		Details:    m["details"],
		Path:       str(m, "path"),
		Timestamp:  str(m, "timestamp"),
	}
}

// assertErrShape verifies the canonical error envelope is present on a failure.
func assertErrShape(t *testing.T, code int, m map[string]any, wantCode string, wantStatus int) {
	t.Helper()
	e := asErr(m)
	if e.Status != "error" {
		t.Errorf("error status field = %q, want error", e.Status)
	}
	if e.Code != wantCode {
		t.Errorf("error code = %q, want %q", e.Code, wantCode)
	}
	if int(e.StatusCode) != wantStatus {
		t.Errorf("error statusCode = %v, want %d", e.StatusCode, wantStatus)
	}
	if e.Path == "" {
		t.Errorf("error path missing")
	}
	if e.Timestamp == "" {
		t.Errorf("error timestamp missing")
	}
	if code != wantStatus {
		t.Errorf("http status = %d, want %d", code, wantStatus)
	}
}

// E1: validation error keeps the canonical shape (bad email on register).
func TestE1_ValidationShape(t *testing.T) {
	code, m, _ := req(http.MethodPost, "/api/auth/register", "", `{"email":"not-an-email","password":"short"}`)
	assertErrShape(t, code, m, "VALIDATION_FAILED", http.StatusBadRequest)
	markPass("E1")
}

// E2: not-found returns a stable CRUD key (covered with admin token).
func TestE2_NotFound(t *testing.T) {
	code, m, _ := req(http.MethodGet, "/api/posts/999999", adminTok(), "")
	if code != http.StatusNotFound {
		t.Fatalf("expected 404, got %d: %v", code, m)
	}
	e := asErr(m)
	// The demo enforces row-level ownership, so a missing/non-owned entity is
	// reported as an ownership-not-found rather than a generic entity-not-found.
	if e.Code != "CRUD_OWNERSHIP_NOT_FOUND" && e.Code != "CRUD_ENTITY_NOT_FOUND" && e.Code != "NOT_FOUND" {
		t.Errorf("not-found code = %q, want CRUD_OWNERSHIP_NOT_FOUND|CRUD_ENTITY_NOT_FOUND|NOT_FOUND", e.Code)
	}
	markPass("E2")
}

// E3: unauthenticated /me is AUTH_UNAUTHORIZED.
func TestE3_Unauthorized(t *testing.T) {
	code, m, _ := req(http.MethodGet, "/api/auth/me", "", "")
	assertErrShape(t, code, m, "AUTH_UNAUTHORIZED", http.StatusUnauthorized)
	markPass("E3")
}

// E4: non-admin hitting an admin route is AUTH_PERMISSION_DENIED.
func TestE4_PermissionDenied(t *testing.T) {
	member := registerAndVerify(uniqueEmail(), "Password123!")
	code, m, _ := req(http.MethodGet, "/api/auth/users", member, "")
	assertErrShape(t, code, m, "AUTH_PERMISSION_DENIED", http.StatusForbidden)
	markPass("E4")
}

// E6: duplicate registration is a stable keyed error, no SQL leak.
func TestE6_Duplicate(t *testing.T) {
	email := uniqueEmail()
	req(http.MethodPost, "/api/auth/register", "", `{"email":`+quote(email)+`,"password":"Password123!"}`)
	code, m, body := req(http.MethodPost, "/api/auth/register", "", `{"email":`+quote(email)+`,"password":"Password123!"}`)
	if code != http.StatusConflict && code != http.StatusUnprocessableEntity {
		t.Fatalf("expected 409/422, got %d: %v", code, m)
	}
	e := asErr(m)
	if e.Code == "" {
		t.Errorf("expected a stable error code, got empty")
	}
	if contains(string(body), "ERROR:") || contains(string(body), "duplicate key") || contains(string(body), "SELECT") {
		t.Errorf("SQL leaked into duplicate-registration response: %s", body)
	}
	markPass("E6")
}

// E7: with debug off, details must be null on an error.
func TestE7_DebugOff(t *testing.T) {
	code, m, _ := req(http.MethodPost, "/api/auth/register", "", `{"email":"bad","password":"x"}`)
	if code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d", code)
	}
	if m["details"] != nil {
		t.Errorf("details should be null with debug off, got %#v", m["details"])
	}
	markPass("E7")
}

func quote(s string) string {
	return `"` + s + `"`
}

func contains(haystack string, needle string) bool {
	return len(needle) > 0 && (indexOf(haystack, needle) >= 0)
}

func indexOf(s, sub string) int {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return i
		}
	}
	return -1
}
