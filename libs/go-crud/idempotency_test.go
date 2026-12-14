package gocrud

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	goerror "github.com/nigussolomon/go-util/libs/go-error"
)

func idempotencyContext(method, path, key string) (*gin.Context, *httptest.ResponseRecorder) {
	recorder := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(recorder)
	request := httptest.NewRequest(method, path, nil)
	if key != "" {
		request.Header.Set(IdempotencyKeyHeader, key)
	}
	c.Request = request
	return c, recorder
}

func TestCreateIdempotencyReplaysWithoutDuplicating(t *testing.T) {
	db := testDB(t, &Post{})
	if err := MigrateIdempotency(db); err != nil {
		t.Fatal(err)
	}
	service := New[Post, CreatePostDTO, UpdatePostDTO](db, Options[Post]{
		Idempotency: IdempotencyOptions{
			Required: true,
			Store:    GORMIdempotencyStore{},
		},
	})
	body := json.RawMessage(`{"title":"retry me","content":"once"}`)

	firstContext, _ := idempotencyContext(http.MethodPost, "/posts", "create-1")
	first, err := service.Create(firstContext, CreatePostDTO{Title: "retry me", Content: "once"}, body)
	if err != nil {
		t.Fatalf("first create: %v", err)
	}

	secondContext, _ := idempotencyContext(http.MethodPost, "/posts", "create-1")
	second, err := service.Create(secondContext, CreatePostDTO{Title: "retry me", Content: "once"}, body)
	if err != nil {
		t.Fatalf("replay create: %v", err)
	}
	if second.ID != first.ID {
		t.Fatalf("replay ID = %d, first ID = %d", second.ID, first.ID)
	}

	var count int64
	if err := db.Model(&Post{}).Count(&count).Error; err != nil {
		t.Fatal(err)
	}
	if count != 1 {
		t.Fatalf("post count = %d, want 1", count)
	}
}

func TestCreateIdempotencyRejectsChangedRequest(t *testing.T) {
	db := testDB(t, &Post{})
	if err := MigrateIdempotency(db); err != nil {
		t.Fatal(err)
	}
	service := New[Post, CreatePostDTO, UpdatePostDTO](db, Options[Post]{
		Idempotency: IdempotencyOptions{Store: GORMIdempotencyStore{}},
	})
	firstContext, _ := idempotencyContext(http.MethodPost, "/posts", "create-2")
	if _, err := service.Create(firstContext, CreatePostDTO{Title: "one"}, json.RawMessage(`{"title":"one"}`)); err != nil {
		t.Fatal(err)
	}

	secondContext, _ := idempotencyContext(http.MethodPost, "/posts", "create-2")
	_, err := service.Create(secondContext, CreatePostDTO{Title: "two"}, json.RawMessage(`{"title":"two"}`))
	appErr, ok := goerror.As(err)
	if !ok || appErr.Key != goerror.IdempotencyConflict {
		t.Fatalf("error = %#v, want idempotency conflict", err)
	}
}

func TestCreateIdempotencyRequiresKey(t *testing.T) {
	db := testDB(t, &Post{})
	if err := MigrateIdempotency(db); err != nil {
		t.Fatal(err)
	}
	service := New[Post, CreatePostDTO, UpdatePostDTO](db, Options[Post]{
		Idempotency: IdempotencyOptions{
			Required: true,
			Store:    GORMIdempotencyStore{},
		},
	})
	context, _ := idempotencyContext(http.MethodPost, "/posts", "")
	_, err := service.Create(context, CreatePostDTO{Title: "missing"}, json.RawMessage(`{"title":"missing"}`))
	appErr, ok := goerror.As(err)
	if !ok || appErr.Key != goerror.IdempotencyKeyRequired {
		t.Fatalf("error = %#v, want missing-key error", err)
	}
}
