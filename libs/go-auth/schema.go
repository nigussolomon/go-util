package goauth

import (
	"fmt"
	"reflect"
	"strconv"
	"strings"
	"time"

	"gorm.io/gorm"
)

// userSchema caches the consumer user model's field mappings.
type userSchema struct {
	modelType reflect.Type
	dbToGo    map[string]string
	goToDB    map[string]string
	pkGoName  string
	pkDBName  string
	pkKind    reflect.Kind
}

func newUserSchema(db *gorm.DB, entity any) (*userSchema, error) {
	if entity == nil {
		return nil, fmt.Errorf("goauth: UserEntity is required")
	}
	modelType := reflect.TypeOf(entity)
	for modelType.Kind() == reflect.Ptr {
		modelType = modelType.Elem()
	}
	if modelType.Kind() != reflect.Struct {
		return nil, fmt.Errorf("goauth: UserEntity must be a struct, got %s", modelType.Kind())
	}

	schema := &userSchema{modelType: modelType, dbToGo: map[string]string{}, goToDB: map[string]string{}}
	statement := &gorm.Statement{DB: db}
	if err := statement.Parse(reflect.New(modelType).Interface()); err == nil && statement.Schema != nil {
		for _, field := range statement.Schema.Fields {
			schema.dbToGo[field.DBName] = field.Name
			schema.goToDB[field.Name] = field.DBName
		}
		if len(statement.Schema.PrimaryFields) > 0 {
			schema.pkGoName = statement.Schema.PrimaryFields[0].Name
			schema.pkDBName = statement.Schema.PrimaryFields[0].DBName
			schema.pkKind = statement.Schema.PrimaryFields[0].FieldType.Kind()
		}
	}
	if schema.pkGoName == "" {
		schema.pkGoName, schema.pkDBName, schema.pkKind = "ID", "id", reflect.Uint
	}
	return schema, nil
}

// resolve maps a configured field name (Go name, camelCase, or snake_case) to
// the actual Go struct field name.
func (s *userSchema) resolve(name string) (string, bool) {
	if name == "" {
		return "", false
	}
	if _, ok := s.modelType.FieldByName(name); ok {
		return name, true
	}
	if goName, ok := s.dbToGo[name]; ok {
		return goName, true
	}
	camel := snakeToCamel(name)
	if _, ok := s.modelType.FieldByName(camel); ok {
		return camel, true
	}
	lower := strings.ToLower(name[:1]) + name[1:]
	if _, ok := s.modelType.FieldByName(lower); ok {
		return lower, true
	}
	for dbName, goName := range s.dbToGo {
		if strings.EqualFold(dbName, name) || strings.EqualFold(goName, name) {
			return goName, true
		}
	}
	return "", false
}

func (s *userSchema) mustResolve(name, fallback string) string {
	if resolved, ok := s.resolve(name); ok {
		return resolved
	}
	if resolved, ok := s.resolve(fallback); ok {
		return resolved
	}
	return name
}

func (s *userSchema) column(goName string) string {
	if column, ok := s.goToDB[goName]; ok {
		return column
	}
	var builder strings.Builder
	for index, char := range goName {
		if char >= 'A' && char <= 'Z' {
			if index > 0 {
				builder.WriteByte('_')
			}
			builder.WriteRune(char - 'A' + 'a')
			continue
		}
		builder.WriteRune(char)
	}
	return builder.String()
}

func (s *userSchema) newUser() any {
	return reflect.New(s.modelType).Interface()
}

func (s *userSchema) field(user any, goName string) reflect.Value {
	value := reflect.ValueOf(user)
	for value.Kind() == reflect.Ptr {
		if value.IsNil() {
			return reflect.Value{}
		}
		value = value.Elem()
	}
	return value.FieldByName(goName)
}

func (s *userSchema) stringField(user any, goName string) string {
	field := s.field(user, goName)
	if !field.IsValid() || !field.CanInterface() {
		return ""
	}
	if field.Kind() == reflect.Ptr {
		if field.IsNil() {
			return ""
		}
		field = field.Elem()
	}
	if field.Kind() == reflect.String {
		return field.String()
	}
	return fmt.Sprint(field.Interface())
}

func (s *userSchema) setString(user any, goName, value string) error {
	field := s.field(user, goName)
	if !field.IsValid() || !field.CanSet() {
		return fmt.Errorf("goauth: field %s is not settable", goName)
	}
	if field.Kind() == reflect.Ptr {
		if field.IsNil() {
			field.Set(reflect.New(field.Type().Elem()))
		}
		field = field.Elem()
	}
	switch field.Kind() {
	case reflect.String:
		field.SetString(value)
	default:
		return fmt.Errorf("goauth: field %s must be a string", goName)
	}
	return nil
}

func (s *userSchema) stringSliceField(user any, goName string) []string {
	field := s.field(user, goName)
	if !field.IsValid() || !field.CanInterface() {
		return nil
	}
	if field.Kind() == reflect.Ptr {
		if field.IsNil() {
			return nil
		}
		field = field.Elem()
	}
	if field.Kind() != reflect.Slice {
		return nil
	}
	result := []string{}
	for index := 0; index < field.Len(); index++ {
		item := field.Index(index)
		if item.Kind() == reflect.String {
			result = append(result, item.String())
		}
	}
	return result
}

func (s *userSchema) intField(user any, goName string) int64 {
	field := s.field(user, goName)
	if !field.IsValid() || !field.CanInterface() {
		return 0
	}
	if field.Kind() == reflect.Ptr {
		if field.IsNil() {
			return 0
		}
		field = field.Elem()
	}
	switch field.Kind() {
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		return field.Int()
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		return int64(field.Uint())
	}
	return 0
}

func (s *userSchema) setInt(user any, goName string, value int64) error {
	field := s.field(user, goName)
	if !field.IsValid() || !field.CanSet() {
		return fmt.Errorf("goauth: field %s is not settable", goName)
	}
	if field.Kind() == reflect.Ptr {
		if field.IsNil() {
			field.Set(reflect.New(field.Type().Elem()))
		}
		field = field.Elem()
	}
	switch field.Kind() {
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		field.SetInt(value)
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		field.SetUint(uint64(value))
	default:
		return fmt.Errorf("goauth: field %s must be numeric", goName)
	}
	return nil
}

func (s *userSchema) timeField(user any, goName string) *time.Time {
	field := s.field(user, goName)
	if !field.IsValid() || !field.CanInterface() {
		return nil
	}
	if field.Kind() == reflect.Ptr {
		if field.IsNil() {
			return nil
		}
		field = field.Elem()
	}
	if value, ok := field.Interface().(time.Time); ok {
		return &value
	}
	return nil
}

func (s *userSchema) setTime(user any, goName string, value *time.Time) error {
	field := s.field(user, goName)
	if !field.IsValid() || !field.CanSet() {
		return fmt.Errorf("goauth: field %s is not settable", goName)
	}
	if field.Kind() == reflect.Ptr {
		if value == nil {
			field.Set(reflect.Zero(field.Type()))
			return nil
		}
		if field.IsNil() {
			field.Set(reflect.New(field.Type().Elem()))
		}
		field = field.Elem()
	}
	if _, ok := field.Interface().(time.Time); ok {
		if value == nil {
			field.Set(reflect.Zero(field.Type()))
		} else {
			field.Set(reflect.ValueOf(*value))
		}
		return nil
	}
	return fmt.Errorf("goauth: field %s must be time.Time", goName)
}

func (s *userSchema) boolField(user any, goName string) bool {
	field := s.field(user, goName)
	if !field.IsValid() || !field.CanInterface() {
		return false
	}
	if field.Kind() == reflect.Ptr {
		if field.IsNil() {
			return false
		}
		field = field.Elem()
	}
	if field.Kind() == reflect.Bool {
		return field.Bool()
	}
	return false
}

func (s *userSchema) setBool(user any, goName string, value bool) error {
	field := s.field(user, goName)
	if !field.IsValid() || !field.CanSet() {
		return fmt.Errorf("goauth: field %s is not settable", goName)
	}
	if field.Kind() == reflect.Ptr {
		if field.IsNil() {
			field.Set(reflect.New(field.Type().Elem()))
		}
		field = field.Elem()
	}
	if field.Kind() == reflect.Bool {
		field.SetBool(value)
		return nil
	}
	return fmt.Errorf("goauth: field %s must be bool", goName)
}

func (s *userSchema) newUsers() any {
	return reflect.New(reflect.SliceOf(s.modelType)).Interface()
}

func (s *userSchema) primaryKey(user any) any {
	field := s.field(user, s.pkGoName)
	if !field.IsValid() || !field.CanInterface() {
		return nil
	}
	return field.Interface()
}

func (s *userSchema) convertID(raw string) any {
	switch s.pkKind {
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		value, err := strconv.ParseInt(raw, 10, 64)
		if err == nil {
			return value
		}
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		value, err := strconv.ParseUint(raw, 10, 64)
		if err == nil {
			return value
		}
	}
	return raw
}

func snakeToCamel(name string) string {
	parts := strings.Split(name, "_")
	for index, part := range parts {
		if part == "" {
			continue
		}
		parts[index] = strings.ToUpper(part[:1]) + part[1:]
	}
	return strings.Join(parts, "")
}
