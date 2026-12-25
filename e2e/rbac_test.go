package e2e

import (
	"fmt"
	"net/http"
	"testing"
)

// roleIDByName resolves a seeded/created role id via the admin roles endpoint.
func roleIDByName(t *testing.T, name string) string {
	t.Helper()
	_, m, _ := req(http.MethodGet, "/api/auth/roles", adminTok(), "")
	roles, ok := m["data"].([]any)
	if !ok {
		t.Fatalf("roles list not an array: %#v", m["data"])
	}
	for _, r := range roles {
		rm := r.(map[string]any)
		if rm["name"] == name {
			return fmt.Sprint(int(rm["id"].(float64)))
		}
	}
	t.Fatalf("role %q not found in %#v", name, roles)
	return ""
}

// P1: the permissions catalog is exposed (admin only) and enumerates resources.
func TestP1_PermissionsCatalog(t *testing.T) {
	code, m, _ := req(http.MethodGet, "/api/auth/permissions", adminTok(), "")
	if code != http.StatusOK {
		t.Fatalf("permissions -> %d: %v", code, m)
	}
	data, ok := m["data"].([]any)
	if !ok || len(data) == 0 {
		t.Fatalf("permissions data not a non-empty array: %#v", m["data"])
	}
	markPass("P1")
}

// P2: super-admin (admin.access) can reach admin-only role endpoints.
func TestP2_SuperAdminBypass(t *testing.T) {
	code, m, _ := req(http.MethodGet, "/api/auth/roles", adminTok(), "")
	if code != http.StatusOK {
		t.Fatalf("admin roles -> %d: %v", code, m)
	}
	// A plain member must be denied the same admin-only endpoint.
	member := registerAndVerify(uniqueEmail(), "Password123!")
	denied, dm, _ := req(http.MethodGet, "/api/auth/roles", member, "")
	assertErrShape(t, denied, dm, "AUTH_PERMISSION_DENIED", http.StatusForbidden)
	markPass("P2")
}

// R1b: create a custom role.
func TestR1b_CreateRole(t *testing.T) {
	name := uniqueName("role")
	code, m, _ := req(http.MethodPost, "/api/auth/roles", adminTok(),
		fmt.Sprintf(`{"name":%q,"permissions":["posts.read","files.read"]}`, name))
	if code != http.StatusCreated {
		t.Fatalf("create role -> %d: %v", code, m)
	}
	if dataID(m) == "" {
		t.Errorf("created role missing id: %#v", m["data"])
	}
	markPass("R1b")
}

// R1c: list roles includes the seeded admin/user roles.
func TestR1c_ListRoles(t *testing.T) {
	code, m, _ := req(http.MethodGet, "/api/auth/roles", adminTok(), "")
	if code != http.StatusOK {
		t.Fatalf("list roles -> %d: %v", code, m)
	}
	found := map[string]bool{}
	for _, r := range m["data"].([]any) {
		rm := r.(map[string]any)
		found[rm["name"].(string)] = true
	}
	if !found["admin"] || !found["user"] {
		t.Errorf("expected seeded admin/user roles, got %#v", found)
	}
	markPass("R1c")
}

// R2a: assign a permission to a role; it appears in the role after.
func TestR2a_AssignRolePermissions(t *testing.T) {
	roleID := roleIDByName(t, "user")
	code, m, _ := req(http.MethodPost, "/api/auth/roles/"+roleID+"/permissions", adminTok(),
		`{"permissions":["posts.audit"]}`)
	if code != http.StatusOK {
		t.Fatalf("assign role permissions -> %d: %v", code, m)
	}
	// Confirm the permission is now on the role.
	_, lm, _ := req(http.MethodGet, "/api/auth/roles", adminTok(), "")
	for _, r := range lm["data"].([]any) {
		rm := r.(map[string]any)
		if int(rm["id"].(float64)) == atoi(roleID) {
			perms := rm["permissions"].([]any)
			has := false
			for _, p := range perms {
				if p.(string) == "posts.audit" {
					has = true
				}
			}
			if !has {
				t.Errorf("posts.audit not present after assign: %#v", perms)
			}
		}
	}
	// Cleanup: remove the permission so the seed state is undisturbed.
	req(http.MethodDelete, "/api/auth/roles/"+roleID+"/permissions", adminTok(), `{"permissions":["posts.audit"]}`)
	markPass("R2a")
}

// R2b: remove a permission from a role.
func TestR2b_RemoveRolePermissions(t *testing.T) {
	roleID := roleIDByName(t, "user")
	// Add then remove a harmless permission.
	req(http.MethodPost, "/api/auth/roles/"+roleID+"/permissions", adminTok(), `{"permissions":["files.delete"]}`)
	code, m, _ := req(http.MethodDelete, "/api/auth/roles/"+roleID+"/permissions", adminTok(), `{"permissions":["files.delete"]}`)
	if code != http.StatusOK {
		t.Fatalf("remove role permissions -> %d: %v", code, m)
	}
	_, lm, _ := req(http.MethodGet, "/api/auth/roles", adminTok(), "")
	for _, r := range lm["data"].([]any) {
		rm := r.(map[string]any)
		if int(rm["id"].(float64)) == atoi(roleID) {
			for _, p := range rm["permissions"].([]any) {
				if p.(string) == "files.delete" {
					t.Errorf("files.delete still present after remove")
				}
			}
		}
	}
	markPass("R2b")
}

// U1: admin lists users.
func TestU1_ListUsers(t *testing.T) {
	code, m, _ := req(http.MethodGet, "/api/auth/users", adminTok(), "")
	if code != http.StatusOK {
		t.Fatalf("list users -> %d: %v", code, m)
	}
	// The list envelope nests the rows under data.data with pagination meta.
	outer, ok := m["data"].(map[string]any)
	if !ok {
		t.Fatalf("users envelope not an object: %#v", m["data"])
	}
	if _, ok := outer["data"].([]any); !ok {
		t.Fatalf("users data not an array: %#v", outer["data"])
	}
	markPass("U1")
}

// U2: admin creates a user.
func TestU2_CreateUser(t *testing.T) {
	email := uniqueEmail()
	code, m, _ := req(http.MethodPost, "/api/auth/users", adminTok(),
		fmt.Sprintf(`{"email":%q,"name":"Created","password":"Password123!","isActive":true}`, email))
	if code != http.StatusCreated {
		t.Fatalf("create user -> %d: %v", code, m)
	}
	if dataID(m) == "" {
		t.Errorf("created user missing id: %#v", m["data"])
	}
	markPass("U2")
}

// U3: admin gets a specific user.
func TestU3_GetUser(t *testing.T) {
	uid := createUserAdmin(t, uniqueEmail())
	code, m, _ := req(http.MethodGet, "/api/auth/users/"+uid, adminTok(), "")
	if code != http.StatusOK {
		t.Fatalf("get user -> %d: %v", code, m)
	}
	if dataID(m) != uid {
		t.Errorf("get user returned wrong id: %#v", m["data"])
	}
	markPass("U3")
}

// U4: admin updates a user.
func TestU4_UpdateUser(t *testing.T) {
	uid := createUserAdmin(t, uniqueEmail())
	newName := uniqueName("Updated")
	code, m, _ := req(http.MethodPatch, "/api/auth/users/"+uid, adminTok(),
		fmt.Sprintf(`{"name":%q}`, newName))
	if code != http.StatusOK {
		t.Fatalf("update user -> %d: %v", code, m)
	}
	if dataStr(m, "name") != newName {
		t.Errorf("name not updated: %#v", m["data"])
	}
	markPass("U4")
}

// U5a/U5b: admin deactivates then reactivates a user; isActive flips.
func TestU5_ActivateDeactivate(t *testing.T) {
	uid := createUserAdmin(t, uniqueEmail())
	// Deactivate.
	dc, dm, _ := req(http.MethodPost, "/api/auth/users/"+uid+"/deactivate", adminTok(), "")
	if dc != http.StatusOK {
		t.Fatalf("deactivate -> %d: %v", dc, dm)
	}
	_, g1, _ := req(http.MethodGet, "/api/auth/users/"+uid, adminTok(), "")
	if dataBool(g1, "isActive") {
		t.Errorf("expected isActive=false after deactivate: %#v", g1["data"])
	}
	// Reactivate.
	ac, am, _ := req(http.MethodPost, "/api/auth/users/"+uid+"/activate", adminTok(), "")
	if ac != http.StatusOK {
		t.Fatalf("activate -> %d: %v", ac, am)
	}
	_, g2, _ := req(http.MethodGet, "/api/auth/users/"+uid, adminTok(), "")
	if !dataBool(g2, "isActive") {
		t.Errorf("expected isActive=true after activate: %#v", g2["data"])
	}
	markPass("U5a")
	markPass("U5b")
}

// U6: admin deletes a user (404 afterwards).
func TestU6_DeleteUser(t *testing.T) {
	uid := createUserAdmin(t, uniqueEmail())
	dc, dm, _ := req(http.MethodDelete, "/api/auth/users/"+uid, adminTok(), "")
	if dc != http.StatusOK {
		t.Fatalf("delete user -> %d: %v", dc, dm)
	}
	gc, _, _ := req(http.MethodGet, "/api/auth/users/"+uid, adminTok(), "")
	if gc != http.StatusNotFound {
		t.Errorf("deleted user still reachable: %d", gc)
	}
	markPass("U6")
}

// U7a/U7b/U7c: assign/remove/list roles for a user.
func TestU7_Roles(t *testing.T) {
	uid := createUserAdmin(t, uniqueEmail())
	roleID := roleIDByName(t, "admin")
	// Assign.
	ac, am, _ := req(http.MethodPost, "/api/auth/users/"+uid+"/roles/"+roleID, adminTok(), "")
	if ac != http.StatusOK {
		t.Fatalf("assign role -> %d: %v", ac, am)
	}
	// List.
	_, lm, _ := req(http.MethodGet, "/api/auth/users/"+uid+"/roles", adminTok(), "")
	roles := lm["data"].([]any)
	has := false
	for _, r := range roles {
		if int(r.(map[string]any)["id"].(float64)) == atoi(roleID) {
			has = true
		}
	}
	if !has {
		t.Errorf("assigned role not in user roles: %#v", roles)
	}
	// Remove.
	rc, rm, _ := req(http.MethodDelete, "/api/auth/users/"+uid+"/roles/"+roleID, adminTok(), "")
	if rc != http.StatusOK {
		t.Fatalf("remove role -> %d: %v", rc, rm)
	}
	_, lm2, _ := req(http.MethodGet, "/api/auth/users/"+uid+"/roles", adminTok(), "")
	for _, r := range lm2["data"].([]any) {
		if int(r.(map[string]any)["id"].(float64)) == atoi(roleID) {
			t.Errorf("role still present after remove: %#v", lm2["data"])
		}
	}
	markPass("U7a")
	markPass("U7b")
	markPass("U7c")
}

// U8: a member is denied an admin-only endpoint.
func TestU8_MemberDenied(t *testing.T) {
	member := registerAndVerify(uniqueEmail(), "Password123!")
	code, m, _ := req(http.MethodGet, "/api/auth/users", member, "")
	assertErrShape(t, code, m, "AUTH_PERMISSION_DENIED", http.StatusForbidden)
	markPass("U8")
}

// U9: a user updates their own profile via PATCH /me.
func TestU9_UpdateMe(t *testing.T) {
	member := registerAndVerify(uniqueEmail(), "Password123!")
	newName := uniqueName("Me")
	code, m, _ := req(http.MethodPatch, "/api/auth/me", member, fmt.Sprintf(`{"name":%q}`, newName))
	if code != http.StatusOK {
		t.Fatalf("update me -> %d: %v", code, m)
	}
	if dataStr(m, "name") != newName {
		t.Errorf("me name not updated: %#v", m["data"])
	}
	markPass("U9")
}

// U10: a user stripped of all roles cannot create posts (RBAC denial).
func TestU10_RestrictedRole(t *testing.T) {
	member := registerAndVerify(uniqueEmail(), "Password123!")
	uid := meID(t, member)
	userRoleID := roleIDByName(t, "user")
	// Remove the default user role so the member has no permissions.
	rc, rm, _ := req(http.MethodDelete, "/api/auth/users/"+uid+"/roles/"+userRoleID, adminTok(), "")
	if rc != http.StatusOK {
		t.Fatalf("remove user role -> %d: %v", rc, rm)
	}
	code, m, _ := req(http.MethodPost, "/api/posts", member, `{"title":"x","content":"y"}`)
	assertErrShape(t, code, m, "AUTH_PERMISSION_DENIED", http.StatusForbidden)
	markPass("U10")
}

// K1/K2/K3/K4a/K4b: API-key lifecycle and authentication.
func TestK_APIKeys(t *testing.T) {
	apiRoleID := roleIDByName(t, "api")
	// K1: create a key (raw key appears here and ONLY here).
	code, m, _ := reqExempt(http.MethodPost, "/api/auth/api-keys", adminTok(),
		fmt.Sprintf(`{"name":"e2e-key","roleIds":[%s]}`, apiRoleID))
	if code != http.StatusCreated {
		t.Fatalf("create api key -> %d: %v", code, m)
	}
	rawKey := rawAPIKey
	if rawKey == "" {
		t.Fatalf("raw api key not captured: %#v", m["data"])
	}
	if len(rawKey) < 12 {
		t.Errorf("api key looks malformed: %q", rawKey)
	}
	keyID := dataID(m)

	// K4a: assign the seeded api role; API keys may only carry api-type roles.
	ac, am, _ := req(http.MethodPost, "/api/auth/api-keys/"+keyID+"/roles/"+apiRoleID, adminTok(), "")
	if ac != http.StatusOK {
		t.Fatalf("assign key role -> %d: %v", ac, am)
	}

	// K2: the admin list endpoint shows key metadata without the raw secret.
	lcode, lm, lbody := req(http.MethodGet, "/api/auth/api-keys", adminTok(), "")
	if lcode != http.StatusOK {
		t.Fatalf("list api keys -> %d: %v", lcode, lm)
	}
	if contains(string(lbody), rawKey) {
		t.Errorf("api-key list leaked the raw key")
	}
	markPass("K2")

	// K2b: the key authenticates against a route its api role grants.
	kcode, km, _ := reqWithKey(rawKey, http.MethodGet, "/api/posts", "")
	if kcode != http.StatusOK {
		t.Fatalf("api-key authed request -> %d: %v", kcode, km)
	}
	// A bogus key is rejected.
	bcode, bm, _ := reqWithKey("nuk_live_bogus", http.MethodGet, "/api/posts", "")
	if bcode != http.StatusUnauthorized {
		t.Errorf("bogus api key -> %d, want 401: %v", bcode, bm)
	}
	markPass("K1")
	markPass("K2b")
	markPass("K4a")

	// K5: rotate the secret; the old key stops working and the new one works.
	rot, rotm, _ := reqExempt(http.MethodPost, "/api/auth/api-keys/"+keyID+"/rotate", adminTok(), "")
	if rot != http.StatusOK {
		t.Fatalf("rotate api key -> %d: %v", rot, rotm)
	}
	rotatedKey := rawAPIKey
	if rotatedKey == "" || rotatedKey == rawKey {
		t.Fatalf("rotate did not return a fresh raw key: %#v", rotm["data"])
	}
	oldCode, _, _ := reqWithKey(rawKey, http.MethodGet, "/api/posts", "")
	if oldCode != http.StatusUnauthorized {
		t.Errorf("rotated-out key still works -> %d, want 401", oldCode)
	}
	newCode, newm, _ := reqWithKey(rotatedKey, http.MethodGet, "/api/posts", "")
	if newCode != http.StatusOK {
		t.Errorf("rotated key -> %d, want 200: %v", newCode, newm)
	}
	rawKey = rotatedKey
	markPass("K5")

	// K4b: remove the role from the key.
	rc, rm, _ := req(http.MethodDelete, "/api/auth/api-keys/"+keyID+"/roles/"+apiRoleID, adminTok(), "")
	if rc != http.StatusOK {
		t.Fatalf("remove key role -> %d: %v", rc, rm)
	}

	// K3: revoke the key; it no longer authenticates.
	rev, rvm, _ := req(http.MethodDelete, "/api/auth/api-keys/"+keyID, adminTok(), "")
	if rev != http.StatusOK {
		t.Fatalf("revoke key -> %d: %v", rev, rvm)
	}
	after, avm, _ := reqWithKey(rawKey, http.MethodGet, "/api/posts", "")
	if after != http.StatusUnauthorized {
		t.Errorf("revoked key still works -> %d: %v", after, avm)
	}
	markPass("K3")
	markPass("K4b")
}

// --- helpers local to rbac scenarios ---

// createUserAdmin creates a user via the admin endpoint and returns its id.
func createUserAdmin(t *testing.T, email string) string {
	t.Helper()
	code, m, _ := req(http.MethodPost, "/api/auth/users", adminTok(),
		fmt.Sprintf(`{"email":%q,"name":"u","password":"Password123!","isActive":true}`, email))
	if code != http.StatusCreated {
		t.Fatalf("create user -> %d: %v", code, m)
	}
	return dataID(m)
}

// meID returns the id of the caller from /me.
func meID(t *testing.T, token string) string {
	t.Helper()
	_, m, _ := req(http.MethodGet, "/api/auth/me", token, "")
	return dataID(m)
}

func atoi(s string) int {
	n := 0
	for _, c := range s {
		if c >= '0' && c <= '9' {
			n = n*10 + int(c-'0')
		}
	}
	return n
}

func dataStr(m map[string]any, key string) string {
	d, ok := m["data"].(map[string]any)
	if !ok {
		return ""
	}
	if v, ok := d[key].(string); ok {
		return v
	}
	return ""
}

func dataBool(m map[string]any, key string) bool {
	d, ok := m["data"].(map[string]any)
	if !ok {
		return false
	}
	if v, ok := d[key].(bool); ok {
		return v
	}
	return false
}
