package gocrud

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	goerror "github.com/nigussolomon/go-util/libs/go-error"
	"gorm.io/gorm"
)

type testUser struct {
	ID          uint
	Permissions []string
}

func userContext(id uint, permissions ...string) *gin.Context {
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Set("goauth.user", &testUser{ID: id, Permissions: permissions})
	return c
}

func ownershipRouter(t *testing.T, options Options[Post], routeOptions RouteOptions, user *testUser) (*gin.Engine, *Service[Post, CreatePostDTO, UpdatePostDTO]) {
	t.Helper()
	db := testDB(t, &Post{}, &AuditLog{})
	service := New[Post, CreatePostDTO, UpdatePostDTO](db, options)

	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.Use(goerror.LocalizedErrorHandler(goerror.Options{}))
	if user != nil {
		current := user
		router.Use(func(c *gin.Context) {
			c.Set("goauth.user", current)
			c.Next()
		})
	}
	RegisterRoutes(router.Group("/api"), service, routeOptions)
	return router, service
}

func seedPosts(t *testing.T, options Options[Post]) (*Service[Post, CreatePostDTO, UpdatePostDTO], interface{}) {
	t.Helper()
	db := testDB(t, &Post{}, &AuditLog{})
	service := New[Post, CreatePostDTO, UpdatePostDTO](db, options)
	for index, owner := range []uint{1, 1, 2} {
		payload := CreatePostDTO{Title: strings.Repeat("x", index+1), AuthorID: owner}
		if _, err := service.Create(userContext(owner), payload); err != nil {
			t.Fatal(err)
		}
	}
	return service, db
}

func TestFindMineScopesToCurrentUser(t *testing.T) {
	service, _ := seedPosts(t, Options[Post]{UserOwnershipField: "authorId"})

	result, err := service.FindMine(userContext(1), "1", ListQuery{Page: 1, Limit: 10, IncludeTotal: true})
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Data) != 2 || result.Meta.Total != 2 {
		t.Fatalf("result = %#v", result)
	}
	for _, post := range result.Data {
		if post.AuthorID != 1 {
			t.Fatalf("foreign record leaked: %#v", post)
		}
	}
}

func TestFindMineRequiresAuthentication(t *testing.T) {
	service, _ := seedPosts(t, Options[Post]{UserOwnershipField: "authorId"})
	_, err := service.FindMine(testContext(), "1", ListQuery{Page: 1, Limit: 10})
	appErr, ok := goerror.As(err)
	if !ok || appErr.StatusCode != http.StatusUnauthorized {
		t.Fatalf("err = %#v", err)
	}
}

func TestFindMineRequiresOwnershipConfig(t *testing.T) {
	service, _ := seedPosts(t, Options[Post]{})
	_, err := service.FindMine(userContext(1), "1", ListQuery{Page: 1, Limit: 10})
	appErr, ok := goerror.As(err)
	if !ok || appErr.StatusCode != http.StatusNotFound {
		t.Fatalf("err = %#v", err)
	}
}

func TestEnforceOwnershipScopesReadUpdateDelete(t *testing.T) {
	service, _ := seedPosts(t, Options[Post]{
		UserOwnershipField: "authorId",
		EnforceOwnership:   true,
	})

	owner := userContext(1)
	foreign := userContext(2)

	if _, err := service.FindOne(owner, 3); err == nil {
		t.Fatal("foreign read succeeded")
	} else if appErr, ok := goerror.As(err); !ok || appErr.Key != goerror.CRUDOwnershipNotFound {
		t.Fatalf("read err = %#v", err)
	}
	if _, err := service.Update(owner, 3, UpdatePostDTO{Title: "hacked"}); err == nil {
		t.Fatal("foreign update succeeded")
	}
	if _, err := service.Remove(owner, 3); err == nil {
		t.Fatal("foreign delete succeeded")
	}
	if _, err := service.FindOne(foreign, 3); err != nil {
		t.Fatalf("owner read failed: %v", err)
	}

	anonymous := testContext()
	_, err := service.FindOne(anonymous, 3)
	if appErr, ok := goerror.As(err); !ok || appErr.StatusCode != http.StatusForbidden {
		t.Fatalf("anonymous err = %#v", err)
	}
}

func TestOwnershipBypassPermissions(t *testing.T) {
	service, _ := seedPosts(t, Options[Post]{
		UserOwnershipField:         "authorId",
		EnforceOwnership:           true,
		OwnershipBypassPermissions: []string{"admin.access"},
	})

	if _, err := service.FindOne(userContext(1, "admin.access"), 3); err != nil {
		t.Fatalf("bypass read failed: %v", err)
	}
	if _, err := service.FindOne(userContext(1), 3); err == nil {
		t.Fatal("non-bypass user read foreign record")
	}
}

func TestSuperAdminBypassesOwnership(t *testing.T) {
	service, _ := seedPosts(t, Options[Post]{
		UserOwnershipField:   "authorId",
		EnforceOwnership:     true,
		SuperAdminPermission: "admin.access",
	})
	if _, err := service.FindOne(userContext(1, "admin.access"), 3); err != nil {
		t.Fatalf("super admin read failed: %v", err)
	}
}

func TestOwnershipBypassPredicate(t *testing.T) {
	service, _ := seedPosts(t, Options[Post]{
		UserOwnershipField: "authorId",
		EnforceOwnership:   true,
		OwnershipBypass: func(user *OwnershipUser) bool {
			return user.ID == uint(1)
		},
	})
	if _, err := service.FindOne(userContext(1), 3); err != nil {
		t.Fatalf("predicate bypass failed: %v", err)
	}
}

func TestCreateAutoAssignsOwnerAndRejectsImpersonation(t *testing.T) {
	service, _ := seedPosts(t, Options[Post]{
		UserOwnershipField: "authorId",
		EnforceOwnership:   true,
	})

	created, err := service.Create(userContext(5), CreatePostDTO{Title: "mine"})
	if err != nil {
		t.Fatal(err)
	}
	if created.AuthorID != 5 {
		t.Fatalf("owner not auto-assigned: %#v", created)
	}

	_, err = service.Create(userContext(5), CreatePostDTO{Title: "fake", AuthorID: 9})
	appErr, ok := goerror.As(err)
	if !ok || appErr.Key != goerror.CRUDOwnershipNotFound {
		t.Fatalf("impersonation err = %#v", err)
	}
}

func TestCreateBypassCanSetOwner(t *testing.T) {
	service, _ := seedPosts(t, Options[Post]{
		UserOwnershipField:         "authorId",
		EnforceOwnership:           true,
		OwnershipBypassPermissions: []string{"admin.access"},
	})
	created, err := service.Create(userContext(1, "admin.access"), CreatePostDTO{Title: "for other", AuthorID: 9})
	if err != nil {
		t.Fatal(err)
	}
	if created.AuthorID != 9 {
		t.Fatalf("bypass owner not honored: %#v", created)
	}
}

func TestFindMineRoute(t *testing.T) {
	router, service := ownershipRouter(t, Options[Post]{UserOwnershipField: "authorId"},
		RouteOptions{EnableFindMine: true}, &testUser{ID: 1})
	for _, owner := range []uint{1, 1, 2} {
		if _, err := service.Create(userContext(owner), CreatePostDTO{Title: "x", AuthorID: owner}); err != nil {
			t.Fatal(err)
		}
	}

	response := request(t, router, http.MethodGet, "/api/posts/mine?page=1&limit=10", "")
	if response.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %q", response.Code, response.Body.String())
	}
	body := decodeResponse(t, response)
	posts, ok := body.Data.([]any)
	if !ok || len(posts) != 2 {
		t.Fatalf("data = %#v", body.Data)
	}

	anonymous, _ := ownershipRouter(t, Options[Post]{UserOwnershipField: "authorId"},
		RouteOptions{EnableFindMine: true}, nil)
	denied := request(t, anonymous, http.MethodGet, "/api/posts/mine", "")
	if denied.Code != http.StatusUnauthorized {
		t.Fatalf("anonymous status = %d, want 401", denied.Code)
	}
}

func TestCustomFindMineQuery(t *testing.T) {
	db := testDB(t, &Post{}, &AuditLog{})
	service := New[Post, CreatePostDTO, UpdatePostDTO](db, Options[Post]{
		FindMineQuery: func(query *gorm.DB, userID any) *gorm.DB {
			return query.Where("author_id = ? OR id = ?", userID, 2)
		},
	})
	for _, owner := range []uint{1, 2} {
		if _, err := service.Create(userContext(owner), CreatePostDTO{Title: "x", AuthorID: owner}); err != nil {
			t.Fatal(err)
		}
	}

	result, err := service.FindMine(userContext(1), "1", ListQuery{Page: 1, Limit: 10})
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Data) != 2 {
		t.Fatalf("custom query returned %d rows, want 2", len(result.Data))
	}
}

// TestOwnershipNameGuardDoesNotPanic covers L2: a 1-char ownership field must
// resolve without panicking on the name[:1] slice, and an empty field returns
// not-found. A relation with an empty Property must not panic in resolveRelations.
func TestOwnershipNameGuardDoesNotPanic(t *testing.T) {
	value, ok := ownershipFromPayload(map[string]any{"a": int64(7)}, "a")
	if !ok || value != int64(7) {
		t.Fatalf("1-char field: got (%v, %v), want (7, true)", value, ok)
	}
	if _, ok := ownershipFromPayload(map[string]any{}, ""); ok {
		t.Fatal("empty field should not resolve")
	}

	db := testDB(t, &Post{}, &AuditLog{})
	service := New[Post, CreatePostDTO, UpdatePostDTO](db, Options[Post]{
		Relations: []RelationConfig{{Property: ""}},
	})
	if err := service.resolveRelations(context.Background(), &Post{}, map[string]any{}); err != nil {
		t.Fatalf("resolveRelations with empty Property panicked/errored: %v", err)
	}
}

// TestFindOneTransactionalHooks covers L4: when a FindOne lifecycle hook is
// configured with Transaction=true, the load and both hooks run inside one
// transaction (the hook sees a non-nil tx DB) and a hook error rolls the
// transaction back.
func TestFindOneTransactionalHooks(t *testing.T) {
	db := testDB(t, &Post{}, &AuditLog{})
	service := New[Post, CreatePostDTO, UpdatePostDTO](db, Options[Post]{
		Hooks: Hooks[Post]{
			BeforeFindOne: Hook[Post]{Transaction: true, Handler: func(ctx *HookContext[Post]) error {
				if ctx.DB == nil {
					t.Error("BeforeFindOne hook DB was nil (not transactional)")
				}
				return nil
			}},
		},
	})
	created, err := service.Create(userContext(1), CreatePostDTO{Title: "tx"})
	if err != nil {
		t.Fatal(err)
	}
	got, err := service.FindOne(userContext(1), created.ID)
	if err != nil {
		t.Fatalf("FindOne: %v", err)
	}
	if got.Title != "tx" {
		t.Fatalf("title = %q", got.Title)
	}
}

func TestFindOneTransactionalHookRollsBack(t *testing.T) {
	db := testDB(t, &Post{}, &AuditLog{})
	service := New[Post, CreatePostDTO, UpdatePostDTO](db, Options[Post]{
		Hooks: Hooks[Post]{
			AfterFindOne: Hook[Post]{Transaction: true, Handler: func(ctx *HookContext[Post]) error {
				// Mutate inside the hook's transaction, then fail: the write must roll back.
				if e := ctx.DB.Model(&Post{}).Where("id = ?", ctx.ID).Update("title", "mutated").Error; e != nil {
					return e
				}
				return fmt.Errorf("hook failed")
			}},
		},
	})
	created, _ := service.Create(userContext(1), CreatePostDTO{Title: "orig"})
	if _, err := service.FindOne(userContext(1), created.ID); err == nil {
		t.Fatal("expected hook error from FindOne")
	}
	var p Post
	if err := db.First(&p, created.ID).Error; err != nil {
		t.Fatalf("reload: %v", err)
	}
	if p.Title != "orig" {
		t.Fatalf("transaction did not roll back: title = %q", p.Title)
	}
}

func TestFindMineScopesForBypassUserWhenEnforcementDisabled(t *testing.T) {
	service, _ := seedPosts(t, Options[Post]{
		UserOwnershipField:   "authorId",
		EnforceOwnership:     false,
		SuperAdminPermission: "admin.access",
	})

	result, err := service.FindMine(userContext(1, "admin.access"), "1", ListQuery{Page: 1, Limit: 10, IncludeTotal: true})
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Data) != 2 || result.Meta.Total != 2 {
		t.Fatalf("bypass user on /mine got %d rows (total %d), want 2", len(result.Data), result.Meta.Total)
	}
	for _, post := range result.Data {
		if post.AuthorID != 1 {
			t.Fatalf("foreign record leaked on /mine for bypass user: %#v", post)
		}
	}
}
