package e2e

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
)

// latestAudit returns the most recent audit row for entity="post" with the given
// action ("" = any post action). The audit trail now also carries auth events
// (entity="auth") — and the adminTok() call inside this helper itself triggers a
// login — so we filter to the post namespace to find the row our test produced.
func latestAudit(t *testing.T, action string) map[string]any {
	t.Helper()
	code, m, _ := req(http.MethodGet, "/api/posts/auditlogs", adminTok(), "")
	if code != http.StatusOK {
		t.Fatalf("auditlogs -> %d: %v", code, m)
	}
	rows, ok := m["data"].([]any)
	if !ok || len(rows) == 0 {
		t.Fatalf("audit data empty: %#v", m["data"])
	}
	for _, raw := range rows {
		row, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		if str(row, "entity") == "post" && (action == "" || str(row, "action") == action) {
			return row
		}
	}
	t.Fatalf("no post/%s audit row among %d rows: %#v", action, len(rows), rows)
	return nil
}

func auditDetails(t *testing.T, row map[string]any) map[string]any {
	t.Helper()
	details, ok := row["details"].(map[string]any)
	if !ok {
		t.Fatalf("audit details missing: %#v", row)
	}
	return details
}

// AU1: the captured request includes method/path/query and a redacted body.
func TestAU1_AuditRequest(t *testing.T) {
	member := memberToken(t)
	title := uniqueName("audit")
	code, created, _ := req(http.MethodPost, "/api/posts", member,
		fmt.Sprintf(`{"title":%q,"content":"body"}`, title))
	if code != http.StatusCreated {
		t.Fatalf("create -> %d: %v", code, created)
	}
	id := dataID(created)

	row := latestAudit(t, "create")
	if row["action"] != "create" || row["entity"] != "post" || row["entityId"] != id {
		t.Fatalf("audit identity = %#v", row)
	}
	details := auditDetails(t, row)
	request, ok := details["request"].(map[string]any)
	if !ok {
		t.Fatalf("request capture missing: %#v", details)
	}
	if request["method"] != http.MethodPost || request["path"] != "/api/posts" {
		t.Errorf("request capture = %#v", request)
	}
	body, _ := request["body"].(map[string]any)
	if body["title"] != title {
		t.Errorf("request body not captured: %#v", request["body"])
	}
	markPass("AU1")
}

// AU2: the actual response status/body sent to the caller is captured.
func TestAU2_AuditResponse(t *testing.T) {
	member := memberToken(t)
	title := uniqueName("audit")
	code, created, _ := req(http.MethodPost, "/api/posts", member,
		fmt.Sprintf(`{"title":%q,"content":"body"}`, title))
	if code != http.StatusCreated {
		t.Fatalf("create -> %d", code)
	}
	_ = dataID(created)

	details := auditDetails(t, latestAudit(t, "create"))
	response, ok := details["response"].(map[string]any)
	if !ok {
		t.Fatalf("response capture missing: %#v", details)
	}
	if num(response, "status") != float64(http.StatusCreated) {
		t.Errorf("response status = %v, want 201", response["status"])
	}
	body, _ := response["body"].(map[string]any)
	if data, ok := body["data"].(map[string]any); !ok || data["title"] != title {
		t.Errorf("response body not captured: %#v", response["body"])
	}
	markPass("AU2")
}

// AU3: an update records the pre- and post-mutation entity snapshots.
func TestAU3_AuditBeforeAfter(t *testing.T) {
	member := memberToken(t)
	beforeTitle := uniqueName("before")
	afterTitle := uniqueName("after")
	id := createPost(t, member, beforeTitle)

	code, m, _ := req(http.MethodPatch, "/api/posts/"+id, member,
		fmt.Sprintf(`{"title":%q}`, afterTitle))
	if code != http.StatusOK {
		t.Fatalf("update -> %d: %v", code, m)
	}

	row := latestAudit(t, "update")
	if row["action"] != "update" || row["entityId"] != id {
		t.Fatalf("audit identity = %#v", row)
	}
	details := auditDetails(t, row)
	before, _ := details["before"].(map[string]any)
	after, _ := details["after"].(map[string]any)
	if before["title"] != beforeTitle || after["title"] != afterTitle {
		t.Errorf("before/after = %#v / %#v", before, after)
	}
	markPass("AU3")
}

// AU4: a delete records the deleted entity as `before` and null as `after`.
func TestAU4_AuditDeleteSnapshot(t *testing.T) {
	member := memberToken(t)
	title := uniqueName("gone")
	id := createPost(t, member, title)

	code, m, _ := req(http.MethodDelete, "/api/posts/"+id, member, "")
	if code != http.StatusOK {
		t.Fatalf("delete -> %d: %v", code, m)
	}

	row := latestAudit(t, "remove")
	if row["action"] != "remove" || row["entityId"] != id {
		t.Fatalf("audit identity = %#v", row)
	}
	details := auditDetails(t, row)
	before, _ := details["before"].(map[string]any)
	if before["title"] != title {
		t.Errorf("delete before-snapshot = %#v", details["before"])
	}
	if details["after"] != nil {
		t.Errorf("delete after-snapshot = %#v, want nil", details["after"])
	}
	markPass("AU4")
}

// AU5: client information (user id, IP, user agent, request id) is populated.
func TestAU5_AuditClientInfo(t *testing.T) {
	member := memberToken(t)
	createPost(t, member, uniqueName("client"))

	row := latestAudit(t, "create")
	for _, field := range []string{"userId", "ip", "userAgent", "requestId"} {
		if str(row, field) == "" {
			t.Errorf("client field %q missing: %#v", field, row)
		}
	}
	markPass("AU5")
}

// AU6: secrets in the request/response are redacted and Authorization is never stored.
func TestAU6_AuditRedaction(t *testing.T) {
	member := memberToken(t)
	secret := "super-secret-audit-value"
	code, created, _ := req(http.MethodPost, "/api/posts", member,
		fmt.Sprintf(`{"title":%q,"password":%q,"accessToken":%q}`, uniqueName("redact"), secret, secret))
	if code != http.StatusCreated {
		t.Fatalf("create -> %d: %v", code, created)
	}

	row := latestAudit(t, "create")
	details := auditDetails(t, row)
	request, _ := details["request"].(map[string]any)
	body, _ := request["body"].(map[string]any)
	for _, key := range []string{"password", "accessToken"} {
		if str(body, key) != "***" {
			t.Errorf("%q not redacted: %#v", key, body)
		}
	}
	headers, _ := request["headers"].(map[string]any)
	if _, present := headers["authorization"]; present {
		t.Errorf("Authorization header captured: %#v", headers)
	}
	if strings.Contains(fmt.Sprint(row), secret) {
		t.Errorf("secret leaked into audit row: %#v", row)
	}
	markPass("AU6")
}

// AU7: auth-side actions (login) are written into the SAME audit trail as CRUD ops,
// distinguishable by entity="auth". This proves the "one shared table" design.
func TestAU7_AuthEventsInTrail(t *testing.T) {
	email := uniqueName("audit") + "@example.com"
	registerAndVerify(email, "Example123!")

	// Pull a large page of the (unscoped, admin-only) global trail and look for the
	// auth.login event. The posts-scoped endpoint is now entity-locked to "post",
	// so cross-entity auth events are only reachable through /api/auditlogs.
	code, m, _ := req(http.MethodGet, "/api/auditlogs?limit=100&page=1", adminTok(), "")
	if code != http.StatusOK {
		t.Fatalf("auditlogs -> %d: %v", code, m)
	}
	rows, ok := m["data"].([]any)
	if !ok {
		t.Fatalf("audit data not a list: %#v", m["data"])
	}
	found := false
	for _, raw := range rows {
		row, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		if str(row, "entity") == "auth" && str(row, "action") == "login" {
			// The login request carried a password; it must be redacted in the trail.
			details, ok := row["details"].(map[string]any)
			if !ok {
				t.Fatalf("auth audit details missing: %#v", row)
			}
			request, _ := details["request"].(map[string]any)
			body, _ := request["body"].(map[string]any)
			if body["password"] != "***" {
				t.Errorf("auth login password not redacted: %#v", request["body"])
			}
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("no auth.login event found in audit trail among %d rows: %#v", len(rows), rows)
	}
	markPass("AU7")
}
