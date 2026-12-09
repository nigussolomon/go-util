package gocrud

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"

	"github.com/gin-gonic/gin"
	goerror "github.com/nigussolomon/go-util/libs/go-error"
)

func queryContext(values url.Values) *gin.Context {
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest(http.MethodGet, "/posts?"+values.Encode(), nil)
	return c
}

func TestParseListQuery(t *testing.T) {
	values := url.Values{}
	values.Set("page", "2")
	values.Set("limit", "5")
	values.Set("includeTotal", "true")
	values.Set("orderBy", "title")
	values.Set("orderDirection", "ASC")
	values.Set("filter[title_cont]", "hello")
	values.Set("filter[and][1][title_eq]", "second")
	values.Set("filter[and][0][authorId_eq]", "1")

	query, err := ParseListQuery(queryContext(values))
	if err != nil {
		t.Fatal(err)
	}
	if query.Page != 2 || query.Limit != 5 || !query.IncludeTotal {
		t.Fatalf("pagination = %#v", query)
	}
	if len(query.Conditions) != 1 || query.Conditions[0].Field != "title" || query.Conditions[0].Operator != "cont" {
		t.Fatalf("conditions = %#v", query.Conditions)
	}
	if len(query.Groups) != 1 || query.Groups[0].Logic != "and" || len(query.Groups[0].Conditions) != 2 {
		t.Fatalf("groups = %#v", query.Groups)
	}
	if query.Groups[0].Conditions[0].Field != "authorId" {
		t.Fatalf("group order = %#v", query.Groups[0].Conditions)
	}
}

func TestParseListQueryDefaults(t *testing.T) {
	query, err := ParseListQuery(queryContext(url.Values{}))
	if err != nil {
		t.Fatal(err)
	}
	if query.Page != 1 || query.Limit != 10 {
		t.Fatalf("defaults = %#v", query)
	}
}

func TestFiltersAndSorting(t *testing.T) {
	db := testDB(t, &Post{})
	service := New[Post, CreatePostDTO, UpdatePostDTO](db, Options[Post]{
		AllowedFilters:    []string{"title", "authorId"},
		AllowedSortFields: []string{"title"},
	})
	for _, title := range []string{"Hello world", "Goodbye", "Hello again"} {
		if _, err := service.Create(testContext(), CreatePostDTO{Title: title}); err != nil {
			t.Fatal(err)
		}
	}

	contains, err := service.FindAll(testContext(), ListQuery{
		Page: 1, Limit: 10,
		Conditions: []FilterCondition{{Field: "title", Operator: "cont", Value: "Hello"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(contains.Data) != 2 {
		t.Fatalf("cont returned %d rows: %#v", len(contains.Data), contains.Data)
	}

	in, err := service.FindAll(testContext(), ListQuery{
		Page: 1, Limit: 10,
		Conditions: []FilterCondition{{Field: "title", Operator: "in", Value: "Hello world,Goodbye"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(in.Data) != 2 {
		t.Fatalf("in returned %d rows", len(in.Data))
	}

	unknown, err := service.FindAll(testContext(), ListQuery{
		Page: 1, Limit: 10,
		Conditions: []FilterCondition{{Field: "secret", Operator: "eq", Value: "x"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(unknown.Data) != 3 {
		t.Fatalf("unknown filter should be ignored, got %d", len(unknown.Data))
	}

	sorted, err := service.FindAll(testContext(), ListQuery{
		Page: 1, Limit: 10, OrderBy: "title", OrderDirection: "ASC",
	})
	if err != nil {
		t.Fatal(err)
	}
	if sorted.Data[0].Title != "Goodbye" {
		t.Fatalf("sort order = %#v", sorted.Data)
	}

	_, err = service.FindAll(testContext(), ListQuery{Page: 1, Limit: 10, OrderBy: "secret"})
	appErr, ok := goerror.As(err)
	if !ok || appErr.Key != goerror.CRUDInvalidSort {
		t.Fatalf("invalid sort err = %#v", err)
	}
}

func TestGroupedFilters(t *testing.T) {
	db := testDB(t, &Post{})
	service := New[Post, CreatePostDTO, UpdatePostDTO](db, Options[Post]{
		AllowedFilters: []string{"title", "authorId"},
	})
	for index, title := range []string{"Hello world", "Goodbye", "Hello again"} {
		if _, err := service.Create(testContext(), CreatePostDTO{Title: title, AuthorID: uint(index + 1)}); err != nil {
			t.Fatal(err)
		}
	}

	result, err := service.FindAll(testContext(), ListQuery{
		Page: 1, Limit: 10,
		Groups: []FilterGroup{{Logic: "or", Conditions: []FilterCondition{
			{Field: "title", Operator: "eq", Value: "Goodbye"},
			{Field: "title", Operator: "eq", Value: "Hello again"},
		}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Data) != 2 {
		t.Fatalf("or group returned %d rows", len(result.Data))
	}
}

// TestFilterWildcardsAreEscaped covers L3: the SQL LIKE wildcards % and _ in a
// cont/starts/ends value are escaped, so a search for a literal wildcard matches
// only rows containing that character rather than acting as a pattern.
func TestFilterWildcardsAreEscaped(t *testing.T) {
	db := testDB(t, &Post{})
	service := New[Post, CreatePostDTO, UpdatePostDTO](db, Options[Post]{
		AllowedFilters: []string{"title"},
	})
	for _, title := range []string{"100% off", "Hello world", "a_b match", "axb thing"} {
		if _, err := service.Create(testContext(), CreatePostDTO{Title: title}); err != nil {
			t.Fatal(err)
		}
	}

	percent, err := service.FindAll(testContext(), ListQuery{
		Page: 1, Limit: 10,
		Conditions: []FilterCondition{{Field: "title", Operator: "cont", Value: "%"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(percent.Data) != 1 || percent.Data[0].Title != "100% off" {
		t.Fatalf("escaped %% matched %d rows: %#v", len(percent.Data), percent.Data)
	}

	underscore, err := service.FindAll(testContext(), ListQuery{
		Page: 1, Limit: 10,
		Conditions: []FilterCondition{{Field: "title", Operator: "cont", Value: "_"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(underscore.Data) != 1 || underscore.Data[0].Title != "a_b match" {
		t.Fatalf("escaped _ matched %d rows: %#v", len(underscore.Data), underscore.Data)
	}
}

// TestNestedFilterGroupsNotSupported covers L5: arbitrary nesting is not
// supported. A nested filter key must be ignored (neither condition nor group),
// while single-level grouping continues to work.
func TestNestedFilterGroupsNotSupported(t *testing.T) {
	values := url.Values{}
	values.Set("filter[and][0][or][0][title_cont]", "hello")
	query, err := ParseListQuery(queryContext(values))
	if err != nil {
		t.Fatal(err)
	}
	if len(query.Conditions) != 0 || len(query.Groups) != 0 {
		t.Fatalf("nested filter should be ignored, got conditions=%#v groups=%#v", query.Conditions, query.Groups)
	}
}
