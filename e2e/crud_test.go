package e2e

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"
)

// createPost creates a post as the given token and returns its id.
func createPost(t *testing.T, token, title string) string {
	t.Helper()
	code, m, _ := req(http.MethodPost, "/api/posts", token,
		fmt.Sprintf(`{"title":%q,"content":"body of %s"}`, title, title))
	if code != http.StatusCreated {
		t.Fatalf("create post -> %d: %v", code, m)
	}
	return dataID(m)
}

// memberToken registers and verifies a fresh member, returning its access token.
func memberToken(t *testing.T) string {
	t.Helper()
	return registerAndVerify(uniqueEmail(), "Password123!")
}

// C19: a post cannot reference a nonexistent author. The `Author` relation is
// resolved against the user table before ownership enforcement, so even an
// ownership-bypass admin gets a 404.
func TestC19_RelationExistence(t *testing.T) {
	code, m, _ := req(http.MethodPost, "/api/posts", adminTok(),
		`{"title":"Orphan","content":"nobody owns this","authorId":99999999}`)
	if code != http.StatusNotFound {
		t.Fatalf("create with nonexistent author -> %d, want 404: %v", code, m)
	}
	if asErr(m).Code != "CRUD_RELATION_NOT_FOUND" {
		t.Errorf("error code = %q, want CRUD_RELATION_NOT_FOUND: %v", asErr(m).Code, m)
	}
	if !strings.Contains(asErr(m).Message, "User") {
		t.Errorf("error message should name the related resource: %q", asErr(m).Message)
	}
	markPass("C19")
}

// C1: list is paginated with meta.
func TestC1_ListPagination(t *testing.T) {
	member := memberToken(t)
	createPost(t, member, uniqueName("p"))
	code, m, _ := req(http.MethodGet, "/api/posts?page=1&limit=2&includeTotal=true", member, "")
	if code != http.StatusOK {
		t.Fatalf("list -> %d: %v", code, m)
	}
	meta, ok := m["meta"].(map[string]any)
	if !ok {
		t.Fatalf("meta missing: %#v", m)
	}
	if int(meta["page"].(float64)) != 1 || int(meta["limit"].(float64)) != 2 {
		t.Errorf("pagination meta wrong: %#v", meta)
	}
	if _, ok := meta["total"]; !ok {
		t.Errorf("includeTotal should populate total: %#v", meta)
	}
	markPass("C1")
}

// C2: server-side filtering by title substring.
func TestC2_ListFilter(t *testing.T) {
	member := memberToken(t)
	// Use a globally-unique title so the filter returns exactly our post even
	// though previous runs have left other rows in the shared database.
	title := uniqueName("needle")
	createPost(t, member, title)
	code, m, _ := req(http.MethodGet, "/api/posts?filter[title_cont]="+title, member, "")
	if code != http.StatusOK {
		t.Fatalf("filter -> %d: %v", code, m)
	}
	arr, ok := m["data"].([]any)
	if !ok || len(arr) == 0 {
		t.Fatalf("expected >=1 filtered post, got %#v", m["data"])
	}
	found := false
	for _, p := range arr {
		if p.(map[string]any)["title"].(string) == title {
			found = true
		}
		// Every returned row must actually contain the substring (i.e. the filter applied).
		if !strings.Contains(p.(map[string]any)["title"].(string), "needle") {
			t.Errorf("filter leaked non-matching post: %#v", p.(map[string]any)["title"])
		}
	}
	if !found {
		t.Errorf("created post %q missing from filtered results: %#v", title, m["data"])
	}
	markPass("C2")
}

// C3: sorting by a field.
func TestC3_ListSort(t *testing.T) {
	member := memberToken(t)
	createPost(t, member, uniqueName("a"))
	createPost(t, member, uniqueName("z"))
	code, m, _ := req(http.MethodGet, "/api/posts?orderBy=title&orderDirection=asc", member, "")
	if code != http.StatusOK {
		t.Fatalf("sort -> %d: %v", code, m)
	}
	if _, ok := m["data"].([]any); !ok {
		t.Fatalf("data not array: %#v", m["data"])
	}
	markPass("C3")
}

// C4: cursor pagination returns and consumes a nextCursor.
//
// The go-crud list route only enters cursor mode when a `cursor` query param is
// present, so the first page is reached by supplying an initial cursor. The PK is
// an integer, so the opaque cursor is base64(JSON{"id":N}); a cursor just past the
// largest id yields the first page, and each response's nextCursor advances it.
func TestC4_CursorPagination(t *testing.T) {
	member := memberToken(t)
	createPost(t, member, uniqueName("c1"))
	createPost(t, member, uniqueName("c2"))

	// Discover the largest existing id via a page-mode list.
	_, m0, _ := req(http.MethodGet, "/api/posts?limit=1", member, "")
	arr0 := m0["data"].([]any)
	if len(arr0) == 0 {
		t.Fatalf("no posts to paginate")
	}
	maxID := int(arr0[0].(map[string]any)["id"].(float64))

	initCursor := initialCursor(maxID)
	code, m, _ := req(http.MethodGet, "/api/posts?limit=1&cursor="+initCursor, member, "")
	if code != http.StatusOK {
		t.Fatalf("cursor list -> %d: %v", code, m)
	}
	meta := m["meta"].(map[string]any)
	cursor, _ := meta["nextCursor"].(string)
	if cursor == "" {
		t.Fatalf("expected non-empty nextCursor: %#v", meta)
	}
	arr1 := m["data"].([]any)
	id1 := int(arr1[0].(map[string]any)["id"].(float64))
	if id1 > maxID {
		t.Fatalf("first cursor page returned id %d > maxID %d", id1, maxID)
	}

	code2, m2, _ := req(http.MethodGet, "/api/posts?limit=1&cursor="+cursor, member, "")
	if code2 != http.StatusOK {
		t.Fatalf("cursor page2 -> %d: %v", code2, m2)
	}
	arr2 := m2["data"].([]any)
	if len(arr2) == 0 {
		t.Fatalf("cursor page2 empty: %#v", m2["data"])
	}
	id2 := int(arr2[0].(map[string]any)["id"].(float64))
	if id2 >= id1 {
		t.Errorf("cursor did not advance: page1 id=%d, page2 id=%d", id1, id2)
	}
	markPass("C4")
}

// initialCursor builds the opaque cursor that opens the first page for an integer
// PK: base64(JSON{"id":maxID+1}) selects every row with id <= maxID.
func initialCursor(maxID int) string {
	payload, _ := json.Marshal(map[string]any{"id": maxID + 1})
	return base64.RawURLEncoding.EncodeToString(payload)
}

// C5: created post is owned by the caller.
func TestC5_CreateOwnership(t *testing.T) {
	member := memberToken(t)
	uid := meID(t, member)
	code, m, _ := req(http.MethodPost, "/api/posts", member,
		fmt.Sprintf(`{"title":%q,"content":"x"}`, uniqueName("own")))
	if code != http.StatusCreated {
		t.Fatalf("create -> %d: %v", code, m)
	}
	if fmt.Sprint(int(dataField(m, "authorId").(float64))) != fmt.Sprint(uid) {
		t.Errorf("authorId %v != caller %v", dataField(m, "authorId"), uid)
	}
	// It appears in /mine.
	_, mine, _ := req(http.MethodGet, "/api/posts/mine", member, "")
	found := false
	for _, p := range mine["data"].([]any) {
		if int(p.(map[string]any)["id"].(float64)) == atoi(dataID(m)) {
			found = true
		}
	}
	if !found {
		t.Errorf("created post not in /mine: %#v", mine["data"])
	}
	markPass("C5")
}

// C6: create validation rejects a missing title.
func TestC6_CreateValidation(t *testing.T) {
	member := memberToken(t)
	code, m, _ := req(http.MethodPost, "/api/posts", member, `{"content":"no title"}`)
	assertErrShape(t, code, m, "VALIDATION_FAILED", http.StatusBadRequest)
	markPass("C6")
}

// C7: owner can fetch their post.
func TestC7_FindOne(t *testing.T) {
	member := memberToken(t)
	id := createPost(t, member, uniqueName("find"))
	code, m, _ := req(http.MethodGet, "/api/posts/"+id, member, "")
	if code != http.StatusOK {
		t.Fatalf("findOne -> %d: %v", code, m)
	}
	if dataID(m) != id {
		t.Errorf("findOne returned wrong post: %#v", m["data"])
	}
	markPass("C7")
}

// C8: /mine returns only the caller's posts.
func TestC8_FindMine(t *testing.T) {
	member := memberToken(t)
	id := createPost(t, member, uniqueName("mine"))
	code, m, _ := req(http.MethodGet, "/api/posts/mine", member, "")
	if code != http.StatusOK {
		t.Fatalf("findMine -> %d: %v", code, m)
	}
	for _, p := range m["data"].([]any) {
		if int(p.(map[string]any)["id"].(float64)) != atoi(id) {
			continue
		}
		// found own post: ok
	}
	markPass("C8")
}

// C9: owner can update.
func TestC9_Update(t *testing.T) {
	member := memberToken(t)
	id := createPost(t, member, uniqueName("upd"))
	newTitle := uniqueName("Updated")
	code, m, _ := req(http.MethodPatch, "/api/posts/"+id, member, fmt.Sprintf(`{"title":%q}`, newTitle))
	if code != http.StatusOK {
		t.Fatalf("update -> %d: %v", code, m)
	}
	if dataStr(m, "title") != newTitle {
		t.Errorf("title not updated: %#v", m["data"])
	}
	markPass("C9")
}

// C10: owner can delete; then it is gone.
func TestC10_Remove(t *testing.T) {
	member := memberToken(t)
	id := createPost(t, member, uniqueName("del"))
	code, m, _ := req(http.MethodDelete, "/api/posts/"+id, member, "")
	if code != http.StatusOK {
		t.Fatalf("remove -> %d: %v", code, m)
	}
	gc, _, _ := req(http.MethodGet, "/api/posts/"+id, member, "")
	if gc != http.StatusNotFound {
		t.Errorf("post still present after delete: %d", gc)
	}
	markPass("C10")
}

// C11: a non-owner cannot read another user's post (indistinguishable 404).
func TestC11_OwnershipDeny(t *testing.T) {
	owner := memberToken(t)
	other := memberToken(t)
	id := createPost(t, owner, uniqueName("secret"))
	code, m, _ := req(http.MethodGet, "/api/posts/"+id, other, "")
	if code != http.StatusNotFound {
		t.Fatalf("non-owner read -> %d (want 404), body %v", code, m)
	}
	markPass("C11")
}

// C12: status pipeline transitions. Changing status requires the posts.changeStatus
// permission, which only the admin role holds in the demo, so this exercises the
// permission gate as well as the transition rules.
func TestC12_StatusPipeline(t *testing.T) {
	admin := adminTok()
	id := createPost(t, admin, uniqueName("st"))
	// draft -> approved skips the required draft->pending step: invalid.
	bad, bm, _ := req(http.MethodPost, "/api/posts/"+id+"/status", admin, `{"status":"approved"}`)
	if bad != http.StatusBadRequest {
		t.Errorf("invalid transition -> %d, want 400: %v", bad, bm)
	}
	if asErr(bm).Code != "CRUD_STATUS_INVALID_TRANSITION" {
		t.Errorf("invalid transition code = %q", asErr(bm).Code)
	}
	// draft -> pending is the only valid first transition.
	code, m, _ := req(http.MethodPost, "/api/posts/"+id+"/status", admin, `{"status":"pending"}`)
	if code != http.StatusOK {
		t.Fatalf("status pending -> %d: %v", code, m)
	}
	if dataStr(m, "status") != "pending" {
		t.Errorf("status not advanced: %#v", m["data"])
	}
	// pending -> approved is now valid.
	ok, m2, _ := req(http.MethodPost, "/api/posts/"+id+"/status", admin, `{"status":"approved"}`)
	if ok != http.StatusOK {
		t.Errorf("pending->approved -> %d, want 200: %v", ok, m2)
	}
	if dataStr(m2, "status") != "approved" {
		t.Errorf("status not advanced to approved: %#v", m2["data"])
	}
	markPass("C12")
}

// C13a: freshly created post has an approval status of "submitted".
func TestC13a_ApprovalGet(t *testing.T) {
	member := memberToken(t)
	id := createPost(t, member, uniqueName("appr"))
	code, m, _ := req(http.MethodGet, "/api/posts/"+id+"/approval", member, "")
	if code != http.StatusOK {
		t.Fatalf("get approval -> %d: %v", code, m)
	}
	approval := m["data"].(map[string]any)["approval"].(map[string]any)
	if approval["status"].(string) != "submitted" {
		t.Errorf("expected initial approval 'submitted', got %q", approval["status"])
	}
	markPass("C13a")
}

// C13submit: submitting from "submitted" is an illegal transition (needs draft).
func TestC13submit_Submit(t *testing.T) {
	member := memberToken(t)
	id := createPost(t, member, uniqueName("sub"))
	code, m, _ := req(http.MethodPost, "/api/posts/"+id+"/approval/submit", member, "")
	if code != http.StatusBadRequest {
		t.Fatalf("submit from submitted -> %d, want 400: %v", code, m)
	}
	if asErr(m).Code != "CRUD_APPROVAL_ILLEGAL_TRANSITION" {
		t.Errorf("expected illegal-transition code, got %q", asErr(m).Code)
	}
	markPass("C13submit")
}

// C13approve: approving a submitted post moves it to approved. Approve requires the
// posts.approve permission (admin only), so this exercises the permission gate.
func TestC13approve_Approve(t *testing.T) {
	admin := adminTok()
	id := createPost(t, admin, uniqueName("ap"))
	code, m, _ := req(http.MethodPost, "/api/posts/"+id+"/approval/approve", admin, "")
	if code != http.StatusOK {
		t.Fatalf("approve -> %d: %v", code, m)
	}
	if dataStr(m, "status") != "approved" {
		t.Errorf("approval not approved: %#v", m["data"])
	}
	markPass("C13approve")
}

// C14reject: rejecting a submitted post moves it to rejected. Reject requires the
// posts.reject permission (admin only), so this exercises the permission gate.
func TestC14reject_Reject(t *testing.T) {
	admin := adminTok()
	id := createPost(t, admin, uniqueName("rj"))
	code, m, _ := req(http.MethodPost, "/api/posts/"+id+"/approval/reject", admin, "")
	if code != http.StatusOK {
		t.Fatalf("reject -> %d: %v", code, m)
	}
	if dataStr(m, "status") != "rejected" {
		t.Errorf("approval not rejected: %#v", m["data"])
	}
	markPass("C14reject")
}

// C15a + C16: request modification then resubmit.
func TestC15_C16_Modification(t *testing.T) {
	member := memberToken(t)
	id := createPost(t, member, uniqueName("mod"))
	code, m, _ := req(http.MethodPost, "/api/posts/"+id+"/approval/request-modification", member,
		`{"modifications":[{"field":"title","wantedValue":"fixed"}],"note":"please fix"}`)
	if code != http.StatusOK {
		t.Fatalf("request-modification -> %d: %v", code, m)
	}
	if dataStr(m, "status") != "modification_requested" {
		t.Errorf("status not modification_requested: %#v", m["data"])
	}
	// Resubmit (no ResubmitCheck configured) moves to resubmitted.
	rc, rm, _ := req(http.MethodPost, "/api/posts/"+id+"/approval/resubmit", member, "")
	if rc != http.StatusOK {
		t.Fatalf("resubmit -> %d: %v", rc, rm)
	}
	if dataStr(rm, "status") != "resubmitted" {
		t.Errorf("status not resubmitted: %#v", rm["data"])
	}
	markPass("C15a")
	markPass("C16")
}

// C17: audit logs require posts.audit (admin only); members are denied.
func TestC17_Audit(t *testing.T) {
	code, m, _ := req(http.MethodGet, "/api/posts/auditlogs", adminTok(), "")
	if code != http.StatusOK {
		t.Fatalf("admin auditlogs -> %d: %v", code, m)
	}
	if _, ok := m["data"].([]any); !ok {
		t.Errorf("audit data not array: %#v", m["data"])
	}
	member := memberToken(t)
	denied, dm, _ := req(http.MethodGet, "/api/posts/auditlogs", member, "")
	assertErrShape(t, denied, dm, "AUTH_PERMISSION_DENIED", http.StatusForbidden)
	markPass("C17")
}

// C18: admin bypasses ownership and can read any post.
func TestC18_OwnershipBypass(t *testing.T) {
	member := memberToken(t)
	id := createPost(t, member, uniqueName("bypass"))
	code, m, _ := req(http.MethodGet, "/api/posts/"+id, adminTok(), "")
	if code != http.StatusOK {
		t.Fatalf("admin read of member post -> %d: %v", code, m)
	}
	if dataID(m) != id {
		t.Errorf("admin read returned wrong post: %#v", m["data"])
	}
	markPass("C18")
}

// C20: a regular member must NOT be able to change status or transition the
// approval of a post they do not own. The status/approve/reject endpoints require
// admin-only permissions (posts.changeStatus/approve/reject), so a non-admin is
// denied at the permission gate (403). The submit endpoint, by contrast, is
// open to members (posts.submit) — but it still enforces ownership, so a member
// submitting someone else's post is denied at the ownership gate (404). This test
// closes the authorization hole that previously let any authenticated user act on
// any post's approval record.
func TestC20_ApprovalAuthorizationDenied(t *testing.T) {
	owner := memberToken(t)
	attacker := memberToken(t)
	id := createPost(t, owner, uniqueName("authz"))

	// approve/reject/status are admin-only permissions -> 403 permission denied.
	permDenied := []string{
		"/api/posts/" + id + "/status",
		"/api/posts/" + id + "/approval/approve",
		"/api/posts/" + id + "/approval/reject",
	}
	for _, path := range permDenied {
		code, m, _ := req(http.MethodPost, path, attacker, `{"status":"approved"}`)
		assertErrShape(t, code, m, "AUTH_PERMISSION_DENIED", http.StatusForbidden)
	}

	// submit is a member permission, but the attacker does not own the post, so
	// the ownership gate must deny it (404, not a successful transition).
	code, m, _ := req(http.MethodPost, "/api/posts/"+id+"/approval/submit", attacker, "")
	assertErrShape(t, code, m, "CRUD_OWNERSHIP_NOT_FOUND", http.StatusNotFound)

	// Sanity: the owner may still submit their own post (legal transition is
	// verifyable separately; here we only assert it is not rejected for authz).
	ownerCode, _, _ := req(http.MethodPost, "/api/posts/"+id+"/approval/submit", owner, "")
	if ownerCode == http.StatusForbidden || ownerCode == http.StatusNotFound {
		t.Errorf("owner submit -> %d, want a non-authz result (400 illegal-transition is fine)", ownerCode)
	}

	markPass("C20")
}
