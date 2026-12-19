package gocrud

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	goerror "github.com/nigussolomon/go-util/libs/go-error"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

type Author struct {
	ID   uint   `gorm:"primaryKey" json:"id"`
	Name string `json:"name"`
}

type Post struct {
	ID        uint      `gorm:"primaryKey" json:"id"`
	Title     string    `json:"title"`
	Content   string    `json:"content"`
	AuthorID  uint      `json:"authorId"`
	Author    *Author   `gorm:"foreignKey:AuthorID" json:"author,omitempty"`
	Status    string    `json:"status"`
	CreatedAt time.Time `json:"createdAt"`
}

type CreatePostDTO struct {
	Title    string `json:"title" validate:"required"`
	Content  string `json:"content"`
	AuthorID uint   `json:"authorId"`
	Status   string `json:"status,omitempty"`
}

type UpdatePostDTO struct {
	Title   string `json:"title,omitempty"`
	Content string `json:"content,omitempty"`
}

func testDB(t *testing.T, models ...any) *gorm.DB {
	t.Helper()
	gin.SetMode(gin.TestMode)
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	if err := db.AutoMigrate(models...); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	if err := Migrate(db); err != nil {
		t.Fatalf("library migrate: %v", err)
	}
	return db
}

func testContext() *gin.Context {
	c, _ := gin.CreateTestContext(nil)
	return c
}

func TestCreateFindUpdateRemove(t *testing.T) {
	db := testDB(t, &Post{})
	service := New[Post, CreatePostDTO, UpdatePostDTO](db, Options[Post]{})

	created, err := service.Create(testContext(), CreatePostDTO{Title: "Hello", Content: "World"})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if created.ID == 0 || created.Title != "Hello" {
		t.Fatalf("created = %#v", created)
	}

	found, err := service.FindOne(testContext(), created.ID)
	if err != nil {
		t.Fatalf("find one: %v", err)
	}
	if found.Title != "Hello" {
		t.Fatalf("found = %#v", found)
	}

	updated, err := service.Update(testContext(), created.ID, UpdatePostDTO{Title: "Updated"})
	if err != nil {
		t.Fatalf("update: %v", err)
	}
	if updated.Title != "Updated" || updated.Content != "World" {
		t.Fatalf("partial update lost fields: %#v", updated)
	}

	deleted, err := service.Remove(testContext(), created.ID)
	if err != nil || !deleted {
		t.Fatalf("remove = %v, %v", deleted, err)
	}
	if _, err := service.FindOne(testContext(), created.ID); err == nil {
		t.Fatal("expected not found after remove")
	}
}

// TestUpdateIgnoresForgedPrimaryKey verifies P0-5: the raw PATCH body is unmarshalled
// into the entity for true PATCH semantics, but a forged "id" must NOT redirect Save
// to a different row (mass-assignment / IDOR surface). The original row is updated and
// no row with the forged id is ever created.
func TestUpdateIgnoresForgedPrimaryKey(t *testing.T) {
	db := testDB(t, &Post{})
	service := New[Post, CreatePostDTO, UpdatePostDTO](db, Options[Post]{})
	created, err := service.Create(testContext(), CreatePostDTO{Title: "Hello", Content: "World"})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	forgedID := created.ID + 1000
	raw := json.RawMessage(fmt.Sprintf(`{"title":"hijack","id":%d}`, forgedID))
	updated, err := service.Update(testContext(), created.ID, UpdatePostDTO{}, raw)
	if err != nil {
		t.Fatalf("update: %v", err)
	}
	if updated.ID != created.ID {
		t.Fatalf("id was overwritten: got %v, want %v", updated.ID, created.ID)
	}
	if updated.Title != "hijack" {
		t.Fatalf("title not applied: %#v", updated)
	}
	// The original row was updated...
	orig, err := service.FindOne(testContext(), created.ID)
	if err != nil {
		t.Fatalf("find original: %v", err)
	}
	if orig.Title != "hijack" {
		t.Fatalf("original row not updated: %#v", orig)
	}
	// ...and no row with the forged id was created.
	if _, err := service.FindOne(testContext(), forgedID); err == nil {
		t.Fatalf("forged id %d was persisted as a new row", forgedID)
	}
}

func TestFindOneNotFoundUsesStableErrorKey(t *testing.T) {
	db := testDB(t, &Post{})
	service := New[Post, CreatePostDTO, UpdatePostDTO](db, Options[Post]{})

	_, err := service.FindOne(testContext(), 999)
	appErr, ok := goerror.As(err)
	if !ok || appErr.Key != goerror.CRUDEntityNotFound || appErr.StatusCode != 404 {
		t.Fatalf("err = %#v", err)
	}
}

func TestFindAllPaginationAndTotal(t *testing.T) {
	db := testDB(t, &Post{})
	service := New[Post, CreatePostDTO, UpdatePostDTO](db, Options[Post]{})
	for index := 0; index < 5; index++ {
		if _, err := service.Create(testContext(), CreatePostDTO{Title: "Post"}); err != nil {
			t.Fatal(err)
		}
	}

	result, err := service.FindAll(testContext(), ListQuery{Page: 1, Limit: 2, IncludeTotal: true})
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Data) != 2 || result.Meta.Total != 5 || result.Meta.TotalPages != 3 {
		t.Fatalf("result = %#v", result)
	}

	second, err := service.FindAll(testContext(), ListQuery{Page: 2, Limit: 2, IncludeTotal: true})
	if err != nil {
		t.Fatal(err)
	}
	if second.Data[0].ID == result.Data[0].ID {
		t.Fatal("pagination returned the same first record")
	}
}

func TestHooksRunAndCanRollback(t *testing.T) {
	db := testDB(t, &Post{})
	var order []string

	options := Options[Post]{Hooks: Hooks[Post]{
		BeforeCreate: Hook[Post]{Handler: func(ctx *HookContext[Post]) error {
			order = append(order, "before")
			payload := ctx.Payload.(CreatePostDTO)
			payload.Title = "mutated"
			ctx.Payload = payload
			return nil
		}},
		AfterCreate: Hook[Post]{Handler: func(ctx *HookContext[Post]) error {
			order = append(order, "after")
			if ctx.Entity == nil {
				return errors.New("entity missing")
			}
			return nil
		}},
	}}
	service := New[Post, CreatePostDTO, UpdatePostDTO](db, options)

	if _, err := service.Create(testContext(), CreatePostDTO{Title: "original"}); err != nil {
		t.Fatal(err)
	}
	if len(order) != 2 || order[0] != "before" || order[1] != "after" {
		t.Fatalf("hook order = %v", order)
	}
	var count int64
	db.Model(&Post{}).Where("title = ?", "mutated").Count(&count)
	if count != 1 {
		t.Fatalf("hook mutation not persisted, count = %d", count)
	}

	failing := New[Post, CreatePostDTO, UpdatePostDTO](db, Options[Post]{Hooks: Hooks[Post]{
		BeforeCreate: Hook[Post]{Transaction: true, Handler: func(ctx *HookContext[Post]) error {
			return errors.New("abort")
		}},
	}})
	if _, err := failing.Create(testContext(), CreatePostDTO{Title: "rollback"}); err == nil {
		t.Fatal("expected hook error")
	}
	db.Model(&Post{}).Where("title = ?", "rollback").Count(&count)
	if count != 0 {
		t.Fatalf("transaction did not roll back, count = %d", count)
	}
}

func TestRelationResolution(t *testing.T) {
	db := testDB(t, &Post{}, &Author{})
	author := Author{ID: 1, Name: "Ada"}
	if err := db.Create(&author).Error; err != nil {
		t.Fatal(err)
	}

	service := New[Post, CreatePostDTO, UpdatePostDTO](db, Options[Post]{
		Relations: []RelationConfig{{Property: "Author", Repo: db.Model(&Author{})}},
	})

	created, err := service.Create(testContext(), CreatePostDTO{Title: "With author", AuthorID: 1})
	if err != nil {
		t.Fatal(err)
	}
	if created.Author == nil || created.Author.Name != "Ada" {
		t.Fatalf("relation not resolved: %#v", created)
	}

	// A nonexistent author must fail with a specific, safe error naming the
	// related resource (the raw id stays out of the client message).
	_, err = service.Create(testContext(), CreatePostDTO{Title: "Orphan", AuthorID: 999})
	appErr, ok := goerror.As(err)
	if !ok || appErr.Key != goerror.CRUDRelationNotFound || appErr.StatusCode != http.StatusNotFound {
		t.Fatalf("missing relation error = %#v", err)
	}
	if got := appErr.Error(); !strings.Contains(got, "Author") {
		t.Fatalf("error message should name the related resource: %q", got)
	}
}

func TestAuditLogging(t *testing.T) {
	db := testDB(t, &Post{}, &AuditLog{})
	audits := NewAuditService(db)
	service := New[Post, CreatePostDTO, UpdatePostDTO](db, Options[Post]{AuditService: audits})

	if _, err := service.Create(testContext(), CreatePostDTO{Title: "Audited"}); err != nil {
		t.Fatal(err)
	}

	result, err := service.FindAuditLogs(testContext(), AuditLogQuery{Page: 1, Limit: 10})
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Data) != 1 || result.Data[0].Action != "create" || result.Data[0].Entity != "post" {
		t.Fatalf("audit result = %#v", result.Data)
	}
}

// TestNormalizeCursorIDReturnsInt64 verifies P1-2: an integer cursor id must bind as a
// typed int64, not the string that canonicalID produces. Binding a string against an
// integer PK on Postgres would compare integer < text (type-unsafe / wrong ordering).
func TestNormalizeCursorIDReturnsInt64(t *testing.T) {
	strategy := CursorStrategy{Type: "integer"}
	cases := []struct {
		in   any
		want int64
	}{
		{float64(26), 26},
		{float32(7), 7},
		{int64(99), 99},
		{int(5), 5},
		{uint(3), 3},
		{uint64(42), 42},
		{"123", 123},
	}
	for _, c := range cases {
		got := normalizeCursorID(c.in, strategy)
		asInt, ok := got.(int64)
		if !ok {
			t.Fatalf("normalizeCursorID(%v) = %T %v, want int64", c.in, got, got)
		}
		if asInt != c.want {
			t.Fatalf("normalizeCursorID(%v) = %d, want %d", c.in, asInt, c.want)
		}
	}
	// uuid strategy still yields a string.
	if s, ok := normalizeCursorID("abc", CursorStrategy{Type: "uuid"}).(string); !ok || s != "abc" {
		t.Fatalf("uuid strategy should keep string form, got %v", normalizeCursorID("abc", CursorStrategy{Type: "uuid"}))
	}
}

func TestCreatePreservesRawRelationField(t *testing.T) {
	type createPostNoAuthorDTO struct {
		Title string `json:"title"`
	}
	db := testDB(t, &Post{}, &Author{})
	if err := db.Create(&Author{ID: 1, Name: "Ada"}).Error; err != nil {
		t.Fatal(err)
	}
	raw := json.RawMessage(`{"title":"raw rel","authorId":1}`)

	cases := []struct {
		name      string
		hook      Hook[Post]
		wantTitle string
	}{
		{name: "nil BeforeCreate", hook: Hook[Post]{}, wantTitle: "raw rel"},
		{name: "no-op BeforeCreate", hook: Hook[Post]{Handler: func(ctx *HookContext[Post]) error {
			return nil
		}}, wantTitle: "raw rel"},
		{name: "mutating BeforeCreate", hook: Hook[Post]{Handler: func(ctx *HookContext[Post]) error {
			p := ctx.Payload.(createPostNoAuthorDTO)
			p.Title = "mutated"
			ctx.Payload = p
			return nil
		}}, wantTitle: "mutated"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			service := New[Post, createPostNoAuthorDTO, UpdatePostDTO](db, Options[Post]{
				Relations: []RelationConfig{{Property: "Author", Repo: db.Model(&Author{})}},
				Hooks:     Hooks[Post]{BeforeCreate: tc.hook},
			})
			created, err := service.Create(testContext(), createPostNoAuthorDTO{Title: "raw rel"}, raw)
			if err != nil {
				t.Fatalf("create: %v", err)
			}
			if created.Title != tc.wantTitle {
				t.Fatalf("title = %q, want %q", created.Title, tc.wantTitle)
			}
			if created.Author == nil || created.Author.ID != 1 {
				t.Fatalf("author relation lost: %#v", created.Author)
			}
		})
	}
}

func TestCreateNullRawWithMutatingBeforeCreate(t *testing.T) {
	db := testDB(t, &Post{}, &Author{})
	if err := db.Create(&Author{ID: 1, Name: "Ada"}).Error; err != nil {
		t.Fatal(err)
	}
	service := New[Post, CreatePostDTO, UpdatePostDTO](db, Options[Post]{
		Relations: []RelationConfig{{Property: "Author", Repo: db.Model(&Author{})}},
		Hooks: Hooks[Post]{
			BeforeCreate: Hook[Post]{Handler: func(ctx *HookContext[Post]) error {
				p := ctx.Payload.(CreatePostDTO)
				p.Title = "from-hook"
				p.AuthorID = 1
				ctx.Payload = p
				return nil
			}},
		},
	})

	created, err := service.Create(testContext(), CreatePostDTO{}, json.RawMessage(`null`))
	if err != nil {
		t.Fatalf("create with null raw: %v", err)
	}
	if created.Title != "from-hook" {
		t.Fatalf("title = %q, want %q", created.Title, "from-hook")
	}
	if created.Author == nil || created.Author.ID != 1 {
		t.Fatalf("author relation not resolved: %#v", created.Author)
	}
}

func TestNewCachesDTOFieldsAndCursorStrategy(t *testing.T) {
	db := testDB(t, &Post{})
	service := New[Post, CreatePostDTO, UpdatePostDTO](db, Options[Post]{
		Relations: []RelationConfig{{Property: "Author", Repo: db.Model(&Author{})}},
	})
	if service.updateAllowedFields == nil || !service.updateAllowedFields["title"] || !service.updateAllowedFields["authorid"] {
		t.Fatalf("unexpected cached allowed fields: %#v", service.updateAllowedFields)
	}
	if service.cursorStrat.Type != "integer" {
		t.Fatalf("cached cursorStrat = %#v, want integer", service.cursorStrat)
	}

	mapService := New[Post, CreatePostDTO, map[string]any](db, Options[Post]{
		CursorStrategy: &CursorStrategy{Type: "uuid", TimestampColumn: "created_at"},
	})
	if mapService.updateAllowedFields != nil {
		t.Fatalf("expected nil allowed fields for non-struct U, got %#v", mapService.updateAllowedFields)
	}
	if mapService.cursorStrat.Type != "uuid" {
		t.Fatalf("cached cursorStrat override = %#v, want uuid", mapService.cursorStrat)
	}
}

func TestFindOneUpdateRemovePropagateContext(t *testing.T) {
	db := testDB(t, &Post{})
	type ctxKey struct{}
	var seen []string
	if err := db.Callback().Query().Before("gorm:query").Register("test:ctx_q", func(tx *gorm.DB) {
		if v, ok := tx.Statement.Context.Value(ctxKey{}).(string); ok {
			seen = append(seen, "q:"+v)
		}
	}); err != nil {
		t.Fatal(err)
	}
	if err := db.Callback().Update().Before("gorm:update").Register("test:ctx_u", func(tx *gorm.DB) {
		if v, ok := tx.Statement.Context.Value(ctxKey{}).(string); ok {
			seen = append(seen, "u:"+v)
		}
	}); err != nil {
		t.Fatal(err)
	}
	if err := db.Callback().Delete().Before("gorm:delete").Register("test:ctx_d", func(tx *gorm.DB) {
		if v, ok := tx.Statement.Context.Value(ctxKey{}).(string); ok {
			seen = append(seen, "d:"+v)
		}
	}); err != nil {
		t.Fatal(err)
	}

	service := New[Post, CreatePostDTO, UpdatePostDTO](db, Options[Post]{})
	created, err := service.Create(testContext(), CreatePostDTO{Title: "ctx"})
	if err != nil {
		t.Fatal(err)
	}

	makeCtx := func(val string) *gin.Context {
		c, _ := gin.CreateTestContext(httptest.NewRecorder())
		req := httptest.NewRequest(http.MethodGet, "/", nil)
		c.Request = req.WithContext(context.WithValue(req.Context(), ctxKey{}, val))
		return c
	}

	if _, err := service.FindOne(makeCtx("find"), created.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := service.Update(makeCtx("upd"), created.ID, UpdatePostDTO{Title: "ctx2"}); err != nil {
		t.Fatal(err)
	}
	if _, err := service.Remove(makeCtx("rm"), created.ID); err != nil {
		t.Fatal(err)
	}

	want := map[string]bool{"q:find": false, "u:upd": false, "d:rm": false}
	for _, entry := range seen {
		if _, ok := want[entry]; ok {
			want[entry] = true
		}
	}
	for k, ok := range want {
		if !ok {
			t.Fatalf("context value %s not propagated (seen=%v)", k, seen)
		}
	}
}
