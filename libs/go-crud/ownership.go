package gocrud

import (
	"fmt"
	"net/http"
	"reflect"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"
	goerror "github.com/nigussolomon/go-util/libs/go-error"
	"gorm.io/gorm"
)

const goAuthContextKey = "goauth.user"

// currentUser resolves the authenticated user. Custom resolvers take priority;
// the default reads go-auth's AuthUser by reflection so go-crud never imports
// go-auth.
func (s *Service[E, C, U]) currentUser(c *gin.Context) *OwnershipUser {
	if s.opts.CurrentUserResolver != nil {
		return s.opts.CurrentUserResolver(c)
	}
	return resolveContextUser(c)
}

func resolveContextUser(c *gin.Context) *OwnershipUser {
	if c == nil {
		return nil
	}
	value, ok := c.Get(goAuthContextKey)
	if !ok || value == nil {
		return nil
	}
	reflected := reflect.ValueOf(value)
	for reflected.Kind() == reflect.Ptr {
		if reflected.IsNil() {
			return nil
		}
		reflected = reflected.Elem()
	}
	if reflected.Kind() != reflect.Struct {
		return nil
	}

	user := &OwnershipUser{Raw: value}
	idField := reflected.FieldByName("ID")
	if idField.IsValid() && idField.CanInterface() {
		user.ID = idField.Interface()
	}
	tenantField := reflected.FieldByName("TenantID")
	if !tenantField.IsValid() {
		tenantField = reflected.FieldByName("TenantId")
	}
	if tenantField.IsValid() && tenantField.CanInterface() {
		user.TenantID = tenantField.Interface()
	}
	permissions := reflected.FieldByName("Permissions")
	if permissions.IsValid() && permissions.Kind() == reflect.Slice && permissions.CanInterface() {
		for index := 0; index < permissions.Len(); index++ {
			item := permissions.Index(index)
			if item.Kind() == reflect.String {
				user.Permissions = append(user.Permissions, item.String())
			}
		}
	}
	return user
}

func hasPermission(user *OwnershipUser, permission string) bool {
	if user == nil {
		return false
	}
	for _, granted := range user.Permissions {
		if granted == permission {
			return true
		}
	}
	return false
}

func (s *Service[E, C, U]) isOwnershipBypass(user *OwnershipUser) bool {
	if user == nil {
		return false
	}
	if s.opts.SuperAdminPermission != "" && hasPermission(user, s.opts.SuperAdminPermission) {
		return true
	}
	for _, permission := range s.opts.OwnershipBypassPermissions {
		if hasPermission(user, permission) {
			return true
		}
	}
	return s.opts.OwnershipBypass != nil && s.opts.OwnershipBypass(user)
}

// scopeToOwner applies ownership rules to a read/delete query. It fails closed:
// enforcement without an authenticated user returns 403.
func (s *Service[E, C, U]) scopeToOwner(db *gorm.DB, user *OwnershipUser) (*gorm.DB, error) {
	if !s.opts.EnforceOwnership {
		return db, nil
	}
	if user == nil {
		return nil, goerror.Keyed(http.StatusForbidden, goerror.CRUDOwnershipForbidden, nil)
	}
	if s.isOwnershipBypass(user) {
		return db, nil
	}
	if s.opts.FindMineQuery != nil {
		return s.opts.FindMineQuery(db, user.ID), nil
	}
	if s.opts.UserOwnershipField != "" {
		return db.Where(toSnakeCase(s.opts.UserOwnershipField)+" = ?", user.ID), nil
	}
	return nil, goerror.Keyed(http.StatusForbidden, goerror.CRUDOwnershipForbidden, nil)
}

// ownershipNotAvailable is returned when /mine is requested but no ownership
// strategy was configured.
func ownershipNotAvailable() error {
	return goerror.Keyed(http.StatusNotFound, goerror.NotFound, nil)
}

func ownershipNotFound() error {
	return goerror.Keyed(http.StatusNotFound, goerror.CRUDOwnershipNotFound, nil)
}

func unauthorized() error {
	return goerror.Keyed(http.StatusUnauthorized, goerror.AuthUnauthorized, nil)
}

func (s *Service[E, C, U]) findMineQuery(db *gorm.DB, userID any) (*gorm.DB, error) {
	if s.opts.FindMineQuery != nil {
		return s.opts.FindMineQuery(db, userID), nil
	}
	if s.opts.UserOwnershipField == "" {
		return nil, ownershipNotAvailable()
	}
	return db.Where(toSnakeCase(s.opts.UserOwnershipField)+" = ?", userID), nil
}

// ownershipFromPayload finds the configured ownership value in a payload map.
func ownershipFromPayload(payload map[string]any, field string) (any, bool) {
	if field == "" {
		return nil, false
	}
	candidates := []string{field, toSnakeCase(field)}
	// Guard the first-letter slice so an empty (or single-char) field can never
	// panic on field[:1]; a 1-char name degrades to a duplicate candidate, which is
	// harmless.
	if len(field) > 0 {
		lower := strings.ToLower(field[:1]) + field[1:]
		candidates = append(candidates, lower, snakeToCamel(toSnakeCase(field)))
	}
	for _, candidate := range candidates {
		if value, ok := payload[candidate]; ok && value != nil {
			normalized := normalizeID(value)
			if normalized == int64(0) || normalized == "" {
				continue
			}
			return normalized, true
		}
	}
	return nil, false
}

func (s *Service[E, C, U]) setOwnershipValue(entity *E, value any) error {
	field := ownershipField(entity, s.opts.UserOwnershipField)
	if !field.IsValid() || !field.CanSet() {
		return fmt.Errorf("gocrud: ownership field %s not found", s.opts.UserOwnershipField)
	}
	return setFieldValue(field, value)
}

func ownershipField(entity any, name string) reflect.Value {
	if name == "" {
		return reflect.Value{}
	}
	value := reflect.ValueOf(entity)
	for value.Kind() == reflect.Ptr {
		if value.IsNil() {
			return reflect.Value{}
		}
		value = value.Elem()
	}
	if value.Kind() != reflect.Struct {
		return reflect.Value{}
	}
	if field := value.FieldByName(name); field.IsValid() {
		return field
	}
	if field := value.FieldByName(snakeToCamel(toSnakeCase(name))); field.IsValid() {
		return field
	}
	lower := strings.ToLower(name[:1]) + name[1:]
	if field := value.FieldByName(lower); field.IsValid() {
		return field
	}
	target := toSnakeCase(name)
	typeOf := value.Type()
	for index := 0; index < typeOf.NumField(); index++ {
		if toSnakeCase(typeOf.Field(index).Name) == target {
			return value.Field(index)
		}
	}
	return reflect.Value{}
}

func setFieldValue(field reflect.Value, value any) error {
	if field.Kind() == reflect.Ptr {
		if field.IsNil() {
			field.Set(reflect.New(field.Type().Elem()))
		}
		field = field.Elem()
	}
	switch field.Kind() {
	case reflect.String:
		field.SetString(fmt.Sprint(value))
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		parsed, err := strconv.ParseUint(fmt.Sprint(value), 10, 64)
		if err != nil {
			return err
		}
		field.SetUint(parsed)
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		parsed, err := strconv.ParseInt(fmt.Sprint(value), 10, 64)
		if err != nil {
			return err
		}
		field.SetInt(parsed)
	default:
		return fmt.Errorf("gocrud: unsupported ownership field type %s", field.Kind())
	}
	return nil
}

func sameValue(left, right any) bool {
	return canonicalID(left) == canonicalID(right)
}

func canonicalID(value any) string {
	switch typed := value.(type) {
	case float64:
		return strconv.FormatInt(int64(typed), 10)
	case float32:
		return strconv.FormatInt(int64(typed), 10)
	case int:
		return strconv.Itoa(typed)
	case int64:
		return strconv.FormatInt(typed, 10)
	case uint:
		return strconv.FormatUint(uint64(typed), 10)
	case uint64:
		return strconv.FormatUint(typed, 10)
	case string:
		return typed
	default:
		return fmt.Sprint(value)
	}
}

func snakeToCamel(name string) string {
	parts := strings.Split(name, "_")
	for index, part := range parts {
		if part != "" {
			parts[index] = strings.ToUpper(part[:1]) + part[1:]
		}
	}
	return strings.Join(parts, "")
}
