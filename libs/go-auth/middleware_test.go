package goauth

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	goerror "github.com/nigussolomon/go-util/libs/go-error"
)

func authRouter(t *testing.T, service *Service, mutate func(*gin.Engine)) *gin.Engine {
	t.Helper()
	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.Use(goerror.LocalizedErrorHandler(goerror.Options{}))
	if mutate != nil {
		mutate(router)
	}
	return router
}

func authRequest(router http.Handler, method, path, body, token string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, req)
	return recorder
}

func TestJWTMiddleware(t *testing.T) {
	service := newTestService(t, authTestDB(t), nil)
	tokens, err := service.Register(bodyContext(http.MethodPost, "/auth/register",
		`{"email":"user@example.com","password":"password123"}`))
	if err != nil {
		t.Fatal(err)
	}

	router := authRouter(t, service, func(r *gin.Engine) {
		r.GET("/protected", service.JWTMiddleware(), func(c *gin.Context) {
			user := CurrentUser(c)
			c.JSON(http.StatusOK, gin.H{"identifier": user.Identifier})
		})
	})

	unauthorized := authRequest(router, http.MethodGet, "/protected", "", "")
	if unauthorized.Code != http.StatusUnauthorized {
		t.Fatalf("no token status = %d", unauthorized.Code)
	}
	invalid := authRequest(router, http.MethodGet, "/protected", "", "not-a-token")
	if invalid.Code != http.StatusUnauthorized {
		t.Fatalf("invalid token status = %d", invalid.Code)
	}
	authorized := authRequest(router, http.MethodGet, "/protected", "", tokens.AccessToken)
	if authorized.Code != http.StatusOK {
		t.Fatalf("valid token status = %d, body = %q", authorized.Code, authorized.Body.String())
	}
	if !strings.Contains(authorized.Body.String(), "user@example.com") {
		t.Fatalf("body = %q", authorized.Body.String())
	}
}

func TestRequirePermission(t *testing.T) {
	service := newTestService(t, authTestDB(t), nil)
	router := authRouter(t, service, func(r *gin.Engine) {
		r.GET("/admin", func(c *gin.Context) {
			SetCurrentUser(c, &AuthUser{ID: "1", Identifier: "a@b.com", Permissions: []string{"admin.access"}})
			c.Next()
		}, service.Require("admin.access"), func(c *gin.Context) {
			c.Status(http.StatusOK)
		})
		r.GET("/denied", func(c *gin.Context) {
			SetCurrentUser(c, &AuthUser{ID: "1", Identifier: "a@b.com"})
			c.Next()
		}, service.Require("admin.access"), func(c *gin.Context) {
			c.Status(http.StatusOK)
		})
	})

	if got := authRequest(router, http.MethodGet, "/admin", "", "").Code; got != http.StatusOK {
		t.Fatalf("allowed status = %d", got)
	}
	denied := authRequest(router, http.MethodGet, "/denied", "", "")
	if denied.Code != http.StatusForbidden {
		t.Fatalf("denied status = %d", denied.Code)
	}
	var body goerror.ErrorBody
	if err := json.Unmarshal(denied.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body.Code != string(goerror.AuthPermissionDenied) {
		t.Fatalf("code = %q", body.Code)
	}
}

// TestPermissionsMiddleware covers P1-3: the multi-permission guard. By default
// RequireAllPermissions is true, so every listed permission is required; a super-admin
// (SuperAdminPermission) bypasses; and an explicit *false flips it to "any match".
func TestPermissionsMiddleware(t *testing.T) {
	service := newTestService(t, authTestDB(t), func(o *Options) {
		o.RBAC = &RBACOptions{SuperAdminPermission: "admin.access"}
	})
	handler := func(c *gin.Context) { c.Status(http.StatusOK) }
	router := authRouter(t, service, func(r *gin.Engine) {
		r.GET("/all", func(c *gin.Context) {
			SetCurrentUser(c, &AuthUser{ID: "1", Permissions: []string{"posts.read", "posts.write"}})
			c.Next()
		}, service.PermissionsMiddleware("posts.read", "posts.write"), handler)
		r.GET("/missing", func(c *gin.Context) {
			SetCurrentUser(c, &AuthUser{ID: "1", Permissions: []string{"posts.read"}})
			c.Next()
		}, service.PermissionsMiddleware("posts.read", "posts.write"), handler)
		r.GET("/super", func(c *gin.Context) {
			SetCurrentUser(c, &AuthUser{ID: "1", Permissions: []string{"admin.access"}})
			c.Next()
		}, service.PermissionsMiddleware("posts.read", "posts.write"), handler)
	})

	if got := authRequest(router, http.MethodGet, "/all", "", "").Code; got != http.StatusOK {
		t.Fatalf("/all status = %d, want 200", got)
	}
	if got := authRequest(router, http.MethodGet, "/missing", "", "").Code; got != http.StatusForbidden {
		t.Fatalf("/missing status = %d, want 403", got)
	}
	if got := authRequest(router, http.MethodGet, "/super", "", "").Code; got != http.StatusOK {
		t.Fatalf("/super status = %d, want 200 (super-admin bypass)", got)
	}

	// Explicit RequireAllPermissions=false flips to "any match suffices".
	anyService := newTestService(t, authTestDB(t), func(o *Options) {
		f := false
		o.RBAC = &RBACOptions{RequireAllPermissions: &f}
	})
	anyRouter := authRouter(t, anyService, func(r *gin.Engine) {
		r.GET("/any", func(c *gin.Context) {
			SetCurrentUser(c, &AuthUser{ID: "1", Permissions: []string{"posts.read"}})
			c.Next()
		}, anyService.PermissionsMiddleware("posts.read", "posts.write"), handler)
	})
	if got := authRequest(anyRouter, http.MethodGet, "/any", "", "").Code; got != http.StatusOK {
		t.Fatalf("/any (RequireAll=false) status = %d, want 200", got)
	}
}

func TestRouteIntegration(t *testing.T) {
	service := newTestService(t, authTestDB(t), nil)
	router := authRouter(t, service, func(r *gin.Engine) {
		RegisterRoutes(r.Group("/auth"), service)
	})

	registered := authRequest(router, http.MethodPost, "/auth/register",
		`{"email":"user@example.com","password":"password123"}`, "")
	if registered.Code != http.StatusCreated {
		t.Fatalf("register status = %d, body = %q", registered.Code, registered.Body.String())
	}
	var payload struct {
		Data Tokens `json:"data"`
	}
	if err := json.Unmarshal(registered.Body.Bytes(), &payload); err != nil {
		t.Fatal(err)
	}

	loggedIn := authRequest(router, http.MethodPost, "/auth/login",
		`{"email":"user@example.com","password":"password123"}`, "")
	if loggedIn.Code != http.StatusOK {
		t.Fatalf("login status = %d", loggedIn.Code)
	}
	if err := json.Unmarshal(loggedIn.Body.Bytes(), &payload); err != nil {
		t.Fatal(err)
	}

	me := authRequest(router, http.MethodGet, "/auth/me", "", payload.Data.AccessToken)
	if me.Code != http.StatusOK || !strings.Contains(me.Body.String(), "user@example.com") {
		t.Fatalf("me status = %d, body = %q", me.Code, me.Body.String())
	}

	logout := authRequest(router, http.MethodPost, "/auth/logout", "", payload.Data.AccessToken)
	if logout.Code != http.StatusOK {
		t.Fatalf("logout status = %d, body = %q", logout.Code, logout.Body.String())
	}
}

func TestDisabledRoutes(t *testing.T) {
	service := newTestService(t, authTestDB(t), func(options *Options) {
		options.DisabledRoutes = []string{"register"}
	})
	router := authRouter(t, service, func(r *gin.Engine) {
		RegisterRoutes(r.Group("/auth"), service)
	})

	response := authRequest(router, http.MethodPost, "/auth/register",
		`{"email":"user@example.com","password":"password123"}`, "")
	if response.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want 404 for disabled route", response.Code)
	}
}
