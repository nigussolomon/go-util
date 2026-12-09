package gocrud

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	goerror "github.com/nigussolomon/go-util/libs/go-error"
)

func routeTestApp(t *testing.T, options Options[Post], routeOptions RouteOptions) *gin.Engine {
	t.Helper()
	db := testDB(t, &Post{}, &AuditLog{})
	service := New[Post, CreatePostDTO, UpdatePostDTO](db, options)

	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.Use(goerror.LocalizedErrorHandler(goerror.Options{}))
	RegisterRoutes(router.Group("/api"), service, routeOptions)
	return router
}

func request(t *testing.T, router http.Handler, method, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	var reader *strings.Reader
	if body == "" {
		reader = strings.NewReader("")
	} else {
		reader = strings.NewReader(body)
	}
	req := httptest.NewRequest(method, path, reader)
	req.Header.Set("Content-Type", "application/json")
	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, req)
	return recorder
}

func decodeResponse(t *testing.T, recorder *httptest.ResponseRecorder) Response {
	t.Helper()
	var response Response
	if err := json.Unmarshal(recorder.Body.Bytes(), &response); err != nil {
		t.Fatalf("decode %q: %v", recorder.Body.String(), err)
	}
	return response
}

func TestRouteLifecycle(t *testing.T) {
	router := routeTestApp(t, Options[Post]{AllowedFilters: []string{"title"}}, RouteOptions{})

	created := request(t, router, http.MethodPost, "/api/posts", `{"title":"Hello","content":"World"}`)
	if created.Code != http.StatusCreated {
		t.Fatalf("create status = %d, body = %q", created.Code, created.Body.String())
	}
	createdBody := decodeResponse(t, created)
	if createdBody.Status != "success" || !strings.Contains(strings.ToLower(createdBody.Message), "create") {
		t.Fatalf("create body = %#v", createdBody)
	}
	post := map[string]any{}
	if err := json.Unmarshal(mustJSON(t, createdBody.Data), &post); err != nil {
		t.Fatal(err)
	}
	id := post["id"]

	list := request(t, router, http.MethodGet, "/api/posts?page=1&limit=10", "")
	if list.Code != http.StatusOK {
		t.Fatalf("list status = %d", list.Code)
	}
	meta, ok := decodeResponse(t, list).Meta.(map[string]any)
	if !ok || meta["limit"] != float64(10) {
		t.Fatalf("list meta = %#v", meta)
	}

	one := request(t, router, http.MethodGet, "/api/posts/"+floatToString(id), "")
	if one.Code != http.StatusOK {
		t.Fatalf("get one status = %d, body = %q", one.Code, one.Body.String())
	}

	patched := request(t, router, http.MethodPatch, "/api/posts/"+floatToString(id), `{"title":"Updated"}`)
	if patched.Code != http.StatusOK {
		t.Fatalf("patch status = %d, body = %q", patched.Code, patched.Body.String())
	}
	if title := decodeResponse(t, patched).Data.(map[string]any)["title"]; title != "Updated" {
		t.Fatalf("patched title = %v", title)
	}

	deleted := request(t, router, http.MethodDelete, "/api/posts/"+floatToString(id), "")
	if deleted.Code != http.StatusOK {
		t.Fatalf("delete status = %d, body = %q", deleted.Code, deleted.Body.String())
	}
}

func TestRouteErrorsAreStandardized(t *testing.T) {
	router := routeTestApp(t, Options[Post]{}, RouteOptions{})

	missing := request(t, router, http.MethodGet, "/api/posts/999", "")
	if missing.Code != http.StatusNotFound {
		t.Fatalf("status = %d", missing.Code)
	}
	var body goerror.ErrorBody
	if err := json.Unmarshal(missing.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body.Code != string(goerror.CRUDEntityNotFound) || body.Status != "error" {
		t.Fatalf("body = %#v", body)
	}

	invalid := request(t, router, http.MethodPost, "/api/posts", `{"content":"no title"}`)
	if invalid.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, body = %q", invalid.Code, invalid.Body.String())
	}
	if err := json.Unmarshal(invalid.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body.Code != string(goerror.ValidationFailed) {
		t.Fatalf("code = %q", body.Code)
	}
}

func TestDisabledEndpointsAreNotRegistered(t *testing.T) {
	router := routeTestApp(t, Options[Post]{
		DisabledEndpoints: []Endpoint{Remove},
	}, RouteOptions{})

	response := request(t, router, http.MethodDelete, "/api/posts/1", "")
	if response.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want 404 for unregistered route", response.Code)
	}
}

func mustJSON(t *testing.T, value any) []byte {
	t.Helper()
	encoded, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	return encoded
}

func floatToString(value any) string {
	switch typed := value.(type) {
	case float64:
		return strconv.FormatInt(int64(typed), 10)
	case int:
		return strconv.Itoa(typed)
	case uint:
		return strconv.FormatUint(uint64(typed), 10)
	default:
		return ""
	}
}
