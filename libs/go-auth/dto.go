package goauth

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"reflect"

	"github.com/gin-gonic/gin"
	"github.com/go-playground/validator/v10"
	goerror "github.com/nigussolomon/go-util/libs/go-error"
)

// Default request DTOs. Consumers can substitute their own structs via Options.
// The example tags feed realistic sample bodies into the generated Swagger docs.
type RegisterDTO struct {
	Email             string `json:"email" validate:"required,email" example:"jane@example.com"`
	Password          string `json:"password" validate:"required,min=8" example:"Password123!"`
	TelegramLinkToken string `json:"telegramLinkToken,omitempty" example:""`
}

type LoginDTO struct {
	Email    string `json:"email" validate:"required" example:"admin@example.com"`
	Password string `json:"password" validate:"required" example:"Example123!"`
}

type RefreshDTO struct {
	RefreshToken string `json:"refreshToken" example:"eyJhbGciOiJIUzI1NiIsInR5cCI6IkpXVCJ9..."` // a refresh token returned by /login or /refresh
}

type UpdatePasswordDTO struct {
	CurrentPassword string `json:"currentPassword" validate:"required" example:"Example123!"`
	NewPassword     string `json:"newPassword" validate:"required,min=8" example:"BrandNew456!"`
}

// CreateRoleDTO is the request body for creating a role.
type CreateRoleDTO struct {
	Name        string   `json:"name" validate:"required" example:"auditor"`
	Permissions []string `json:"permissions" example:"posts.read,posts.create"`
	Type        string   `json:"type" example:"user" enums:"system,user,api"`
	Description string   `json:"description" example:"Read-only auditor"`
}

// RolePermissionsDTO is the request body for assigning/removing role permissions.
type RolePermissionsDTO struct {
	Permissions []string `json:"permissions" validate:"required" example:"posts.read,posts.audit"`
}

// VerifyResendDTO is the request body for resending a verification code.
type VerifyResendDTO struct {
	Email string `json:"email" validate:"required,email" example:"jane@example.com"`
}

// AdminUserDTO describes the generic user payload accepted by the admin
// user-management and self-service profile endpoints. Consumers map these fields
// onto their own User entity; only the fields their schema resolves are used.
type AdminUserDTO struct {
	Email    string   `json:"email" example:"jane@example.com"`
	Name     string   `json:"name" example:"Jane Doe"`
	Phone    string   `json:"phone" example:"+15551234567"`
	Password string   `json:"password" example:"Password123!"`
	IsActive *bool    `json:"isActive" example:"true"`
	Roles    []string `json:"roles" example:"user,auditor"`
}

var dtoValidator = validator.New()

func newDTO(configured, fallback any) any {
	target := reflect.TypeOf(fallback)
	if configured != nil {
		target = reflect.TypeOf(configured)
		for target.Kind() == reflect.Ptr {
			target = target.Elem()
		}
	}
	return reflect.New(target).Interface()
}

const defaultMaxBodyBytes int64 = 64 << 10 // 64 KiB

func readBody(c *gin.Context) ([]byte, error) {
	return readBodyLimit(c, defaultMaxBodyBytes)
}

func readBodyLimit(c *gin.Context, maxBytes int64) ([]byte, error) {
	if c == nil || c.Request == nil || c.Request.Body == nil {
		return nil, nil
	}
	if maxBytes <= 0 {
		maxBytes = defaultMaxBodyBytes
	}
	limited := http.MaxBytesReader(c.Writer, c.Request.Body, maxBytes)
	body, err := io.ReadAll(limited)
	if err != nil {
		return nil, err
	}
	c.Request.Body = io.NopCloser(bytes.NewReader(body))
	return body, nil
}

func bindDTO(c *gin.Context, configured, fallback any) (any, []byte, error) {
	body, err := readBody(c)
	if err != nil {
		return nil, nil, goerror.Keyed(http.StatusBadRequest, goerror.ValidationFailed, nil)
	}
	dto := newDTO(configured, fallback)
	if err := json.Unmarshal(body, dto); err != nil {
		return nil, nil, goerror.Keyed(http.StatusBadRequest, goerror.ValidationFailed, nil)
	}
	if err := dtoValidator.Struct(dto); err != nil {
		return nil, nil, goerror.Keyed(http.StatusBadRequest, goerror.ValidationFailed, nil)
	}
	return dto, body, nil
}

func dtoString(dto any, names ...string) string {
	value := reflect.ValueOf(dto)
	for value.Kind() == reflect.Ptr {
		if value.IsNil() {
			return ""
		}
		value = value.Elem()
	}
	for _, name := range names {
		field := value.FieldByName(name)
		if !field.IsValid() || !field.CanInterface() {
			continue
		}
		if field.Kind() == reflect.String {
			return field.String()
		}
	}
	return ""
}

func dtoMap(body []byte) map[string]any {
	result := map[string]any{}
	_ = json.Unmarshal(body, &result)
	return result
}

func respond(c *gin.Context, status int, message string, data any) {
	c.JSON(status, map[string]any{
		"message": message,
		"data":    data,
		"status":  "success",
	})
}
