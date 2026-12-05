package e2e

import (
	"net/http"
	"strings"
	"testing"
)

// S1: the live OpenAPI document is served and well-formed.
func TestS1_SwaggerDoc(t *testing.T) {
	code, m, _ := do(baseURL, http.MethodGet, "/swagger/doc.json", "", "")
	if code != http.StatusOK {
		t.Fatalf("swagger doc.json -> %d", code)
	}
	if _, ok := m["paths"]; !ok {
		t.Errorf("swagger doc missing paths: %#v", m)
	}
	if _, ok := m["openapi"]; !ok {
		if _, ok2 := m["swagger"]; !ok2 {
			t.Errorf("swagger doc missing openapi/swagger version")
		}
	}
	markPass("S1")
}

// S2: the Swagger UI is served.
func TestS2_SwaggerUI(t *testing.T) {
	code, _, body := do(baseURL, http.MethodGet, "/swagger/index.html", "", "")
	if code != http.StatusOK {
		t.Fatalf("swagger ui -> %d", code)
	}
	if !strings.Contains(string(body), "swagger") && !strings.Contains(strings.ToLower(string(body)), "swagger-ui") {
		t.Errorf("swagger ui body does not look like Swagger UI")
	}
	markPass("S2")
}
