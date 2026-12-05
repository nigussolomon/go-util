package gocrud

import (
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
)

// PaginationMeta is the pagination metadata returned by list endpoints.
type PaginationMeta struct {
	Page       int   `json:"page"`
	Limit      int   `json:"limit"`
	Total      int64 `json:"total,omitempty"`
	TotalPages int   `json:"totalPages,omitempty"`
}

// ListResult is the standard list payload.
type ListResult[E any] struct {
	Data []E            `json:"data"`
	Meta PaginationMeta `json:"meta"`
}

// Response is the standard success envelope (matches go-util's documented shape).
type Response struct {
	Message string `json:"message"`
	Data    any    `json:"data"`
	Meta    any    `json:"meta,omitempty"`
	Status  string `json:"status"`
}

// Respond writes a success envelope.
func Respond(c *gin.Context, status int, message string, data any, meta any) {
	c.JSON(status, Response{Message: message, Data: data, Meta: meta, Status: "success"})
}

func successMessage(verb, entity string) string {
	if entity == "" {
		entity = "Resource"
	}
	return strings.ToUpper(verb[:1]) + verb[1:] + " " + entity + " successfully"
}

func pluralize(name string) string {
	if name == "" {
		return "resources"
	}
	lower := strings.ToLower(name)
	switch {
	case strings.HasSuffix(lower, "y"):
		return name[:len(name)-1] + "ies"
	case strings.HasSuffix(lower, "s"), strings.HasSuffix(lower, "x"),
		strings.HasSuffix(lower, "ch"), strings.HasSuffix(lower, "sh"):
		return name + "es"
	default:
		return name + "s"
	}
}

func noContent(c *gin.Context) {
	c.Status(http.StatusNoContent)
}
