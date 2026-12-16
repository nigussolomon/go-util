package app

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/nigussolomon/go-util-demo/internal/config"
)

func testConfig() config.Config {
	return config.Config{
		AppEnv: "dev", SeedDemoData: true, EnableSwagger: true,
		RateLimitStore: "memory", RateLimitOnStoreError: "open",
		FilePendingTTL: 24 * time.Hour, FileCleanupInterval: time.Hour, FileCleanupBatch: 10,
		DatabaseDSN:   ":memory:",
		JWTSecret:     "test-jwt-secret-0123456789abcdef0123456789",
		RefreshSecret: "test-refresh-secret-0123456789abcdef012345",
		S3Region:      "us-east-1", S3Bucket: "test-bucket",
		S3AccessKey: "key", S3SecretKey: "secret",
	}
}

func request(router http.Handler, method, path, body, token string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, req)
	return recorder
}

func TestDemoAppWiresEverything(t *testing.T) {
	gin.SetMode(gin.TestMode)
	cfg := testConfig()
	db, err := config.OpenDB(cfg)
	if err != nil {
		t.Fatal(err)
	}
	router, shutdown, err := New(cfg, db)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = shutdown() })

	health := request(router, http.MethodGet, "/api/health", "", "")
	if health.Code != http.StatusOK || !strings.Contains(health.Body.String(), "ok") {
		t.Fatalf("health = %d, %q", health.Code, health.Body.String())
	}

	login := request(router, http.MethodPost, "/api/auth/login",
		`{"email":"admin@example.com","password":"password123"}`, "")
	if login.Code != http.StatusOK {
		t.Fatalf("login = %d, %q", login.Code, login.Body.String())
	}
	var auth struct {
		Data struct {
			AccessToken string `json:"accessToken"`
		} `json:"data"`
	}
	if err := json.Unmarshal(login.Body.Bytes(), &auth); err != nil {
		t.Fatal(err)
	}
	token := auth.Data.AccessToken
	if token == "" {
		t.Fatal("no access token")
	}

	me := request(router, http.MethodGet, "/api/auth/me", "", token)
	if me.Code != http.StatusOK || !strings.Contains(me.Body.String(), "admin@example.com") {
		t.Fatalf("me = %d, %q", me.Code, me.Body.String())
	}
	created := request(router, http.MethodPost, "/api/posts",
		`{"title":"Hello","content":"World"}`, token)
	if created.Code != http.StatusCreated {
		t.Fatalf("create post = %d, %q", created.Code, created.Body.String())
	}

	mine := request(router, http.MethodGet, "/api/posts/mine", "", token)
	if mine.Code != http.StatusOK || !strings.Contains(mine.Body.String(), "Hello") {
		t.Fatalf("mine = %d, %q", mine.Code, mine.Body.String())
	}
	files := request(router, http.MethodGet, "/api/files", "", token)
	if files.Code != http.StatusOK {
		t.Fatalf("files = %d, %q", files.Code, files.Body.String())
	}
}

func TestSeedUserRoleIsUnprivileged(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db, err := config.OpenDB(testConfig())
	if err != nil {
		t.Fatal(err)
	}
	if err := config.Migrate(testConfig(), db); err != nil {
		t.Fatal(err)
	}
	if _, err := Seed(db); err != nil {
		t.Fatal(err)
	}
	permissionsOf := func(name string) []string {
		t.Helper()
		var role struct {
			Permissions []string `gorm:"serializer:json"`
		}
		if err := db.Table("roles").Where("name = ?", name).First(&role).Error; err != nil {
			t.Fatal(err)
		}
		return role.Permissions
	}

	// A regular user must not reach admin user management or the global audit
	// ledger. These used to be granted to the demo "user" role by accident.
	forbidden := []string{
		"users.manage", "users.read", "users.write", "audit.read",
		"accessControl.read", "admin.access", "admin.impersonate",
	}
	for _, permission := range permissionsOf("user") {
		for _, banned := range forbidden {
			if permission == banned {
				t.Errorf("user role grants privileged permission %q", banned)
			}
		}
	}

	// Admin user management is write-scoped and only the admin role holds it.
	adminHasManage := false
	for _, permission := range permissionsOf("admin") {
		if permission == "users.manage" {
			adminHasManage = true
		}
		if permission == "users.read" || permission == "users.write" {
			t.Errorf("admin role still carries legacy permission %q", permission)
		}
	}
	if !adminHasManage {
		t.Error("admin role is missing users.manage")
	}
}

func TestSeedIsIdempotent(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db, err := config.OpenDB(testConfig())
	if err != nil {
		t.Fatal(err)
	}
	if err := config.Migrate(testConfig(), db); err != nil {
		t.Fatal(err)
	}
	first, err := Seed(db)
	if err != nil {
		t.Fatal(err)
	}
	second, err := Seed(db)
	if err != nil {
		t.Fatal(err)
	}
	if first.AdminRoleID != second.AdminRoleID || first.UserRoleID != second.UserRoleID {
		t.Fatalf("seed ids = %#v, %#v", first, second)
	}
}
func TestSwaggerDocsServed(t *testing.T) {
	gin.SetMode(gin.TestMode)
	cfg := testConfig()
	db, err := config.OpenDB(cfg)
	if err != nil {
		t.Fatal(err)
	}
	router, shutdown, err := New(cfg, db)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = shutdown() })

	doc := request(router, http.MethodGet, "/swagger/doc.json", "", "")
	if doc.Code != http.StatusOK {
		t.Fatalf("doc.json = %d, %q", doc.Code, doc.Body.String())
	}
	var spec map[string]any
	if err := json.Unmarshal(doc.Body.Bytes(), &spec); err != nil {
		t.Fatalf("doc.json not valid JSON: %v", err)
	}

	paths, ok := spec["paths"].(map[string]any)
	if !ok {
		t.Fatalf("swagger spec has no paths object: %#v", spec)
	}
	// Swagger 2.0 stores paths without the basePath prefix (basePath is "/api").
	wantPaths := []string{"/auth/login"}
	wantPaths = append(wantPaths, "/posts")
	wantPaths = append(wantPaths, "/files")
	for _, want := range wantPaths {
		if _, exists := paths[want]; !exists {
			keys := make([]string, 0, len(paths))
			for k := range paths {
				keys = append(keys, k)
			}
			t.Errorf("expected %q in swagger paths; got %v", want, keys)
		}
	}

	if basePath, _ := spec["basePath"].(string); basePath != "/api" {
		t.Errorf("expected basePath /api; got %q", basePath)
	}

	secDefs, ok := spec["securityDefinitions"].(map[string]any)
	if !ok || secDefs["Bearer"] == nil {
		t.Errorf("expected Bearer securityDefinition; got %#v", spec["securityDefinitions"])
	}

	ui := request(router, http.MethodGet, "/swagger/index.html", "", "")
	if ui.Code != http.StatusOK {
		t.Fatalf("index.html = %d, %q", ui.Code, ui.Body.String())
	}
	if !strings.Contains(ui.Body.String(), "swagger") {
		t.Errorf("index.html does not look like Swagger UI: %q", ui.Body.String())
	}
}
