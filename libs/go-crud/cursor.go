package gocrud

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"reflect"
	"strconv"
	"time"

	"github.com/gin-gonic/gin"
	goerror "github.com/nigussolomon/go-util/libs/go-error"
	"gorm.io/gorm"
)

// CursorStrategy selects the cursor comparison used for pagination.
type CursorStrategy struct {
	Type            string // "integer" | "uuid"
	TimestampColumn string // for uuid: composite (timestamp, id) cursor
}

type cursorPayload struct {
	ID        any    `json:"id"`
	CreatedAt string `json:"createdAt,omitempty"`
}

// CursorMeta is the cursor pagination metadata.
type CursorMeta struct {
	Limit      int    `json:"limit"`
	HasMore    bool   `json:"hasMore"`
	NextCursor string `json:"nextCursor,omitempty"`
	Total      *int64 `json:"total,omitempty"`
}

// CursorResult is the cursor paginated payload.
type CursorResult[E any] struct {
	Data []E        `json:"data"`
	Meta CursorMeta `json:"meta"`
}

func EncodeCursor(payload any) string {
	encoded, err := json.Marshal(payload)
	if err != nil {
		return ""
	}
	return base64.RawURLEncoding.EncodeToString(encoded)
}

func DecodeCursor(cursor string) (cursorPayload, error) {
	var payload cursorPayload
	decoded, err := base64.RawURLEncoding.DecodeString(cursor)
	if err != nil {
		return payload, err
	}
	if err := json.Unmarshal(decoded, &payload); err != nil {
		return payload, err
	}
	return payload, nil
}

// DetectCursorStrategy inspects the model's primary key type.
func DetectCursorStrategy(db *gorm.DB, model any) CursorStrategy {
	statement := &gorm.Statement{DB: db}
	_ = statement.Parse(model)
	if statement.Schema == nil || len(statement.Schema.PrimaryFields) == 0 {
		return CursorStrategy{Type: "integer"}
	}
	field := statement.Schema.PrimaryFields[0]
	switch field.FieldType.Kind() {
	case reflect.String:
		return CursorStrategy{Type: "uuid", TimestampColumn: "created_at"}
	default:
		return CursorStrategy{Type: "integer"}
	}
}

func (s *Service[E, C, U]) cursorStrategy() CursorStrategy {
	if s.cursorStrat.Type != "" {
		return s.cursorStrat
	}
	if s.opts.CursorStrategy != nil {
		return *s.opts.CursorStrategy
	}
	return DetectCursorStrategy(s.db, newModel[E]())
}

// normalizeCursorID converts a decoded cursor id into the Go type that matches the
// order column, so the generated SQL binds a correctly-typed literal. For the
// "integer" strategy we return an int64 (never the string that canonicalID produces):
// binding a string against an integer PK column makes Postgres compare integer < text,
// which is both type-unsafe and wrong. The "uuid" strategy keeps the string form.
func normalizeCursorID(value any, strategy CursorStrategy) any {
	if strategy.Type == "integer" {
		switch typed := value.(type) {
		case float64:
			return int64(typed)
		case float32:
			return int64(typed)
		case int64:
			return typed
		case int:
			return int64(typed)
		case uint:
			return int64(typed)
		case uint64:
			return int64(typed)
		case string:
			if n, err := strconv.ParseInt(typed, 10, 64); err == nil {
				return n
			}
		}
		return value
	}
	return fmt.Sprint(value)
}

// ApplyCursorFilter scopes a query to rows after the cursor (descending order).
func ApplyCursorFilter(db *gorm.DB, payload cursorPayload, strategy CursorStrategy, orderColumn string) *gorm.DB {
	if strategy.Type == "integer" {
		return db.Where(orderColumn+" < ?", normalizeCursorID(payload.ID, strategy))
	}
	timestamp := strategy.TimestampColumn
	if timestamp == "" {
		timestamp = "created_at"
	}
	return db.Where("("+timestamp+" < ? OR ("+timestamp+" = ? AND "+orderColumn+" < ?))",
		payload.CreatedAt, payload.CreatedAt, fmt.Sprint(payload.ID))
}

// BuildNextCursor creates the cursor for the last row of a page.
func BuildNextCursor(entities any, strategy CursorStrategy, pkGoName string) string {
	list := reflect.ValueOf(entities)
	if list.Kind() != reflect.Slice || list.Len() == 0 {
		return ""
	}
	last := list.Index(list.Len() - 1)
	if last.Kind() == reflect.Ptr {
		last = last.Elem()
	}
	idField := last.FieldByName(pkGoName)
	if !idField.IsValid() || !idField.CanInterface() {
		return ""
	}
	payload := cursorPayload{ID: idField.Interface()}
	if strategy.Type == "uuid" {
		tsField := "CreatedAt"
		if strategy.TimestampColumn != "" {
			tsField = strategy.TimestampColumn
		}
		created := ownershipField(last.Addr().Interface(), tsField)
		if !created.IsValid() {
			created = last.FieldByName("CreatedAt")
		}
		if created.IsValid() && created.CanInterface() {
			if timestamp, ok := created.Interface().(time.Time); ok {
				payload.CreatedAt = timestamp.UTC().Format(time.RFC3339Nano)
			}
		}
	}
	return EncodeCursor(payload)
}

// FindAllWithCursor returns a cursor page. Pass ?cursor=<opaque> for subsequent pages.
func (s *Service[E, C, U]) FindAllWithCursor(c *gin.Context, query ListQuery) (CursorResult[E], error) {
	normalizeListQuery(&query)
	strategy := s.cursorStrategy()
	orderExpr := s.pkDBName + " DESC"
	if strategy.Type == "uuid" {
		orderColumn := "created_at"
		if strategy.TimestampColumn != "" {
			orderColumn = strategy.TimestampColumn
		}
		orderExpr = orderColumn + " DESC, " + s.pkDBName + " DESC"
	}

	baseDB := s.dbWithContext(c)
	db, err := s.applyFilters(baseDB.Model(newModel[E]()), query)
	if err != nil {
		return CursorResult[E]{}, err
	}
	db, err = s.applyVisibleStatuses(db)
	if err != nil {
		return CursorResult[E]{}, err
	}
	db, err = s.scopeToOwner(db, s.currentUser(c))
	if err != nil {
		return CursorResult[E]{}, err
	}
	if query.Cursor != "" {
		payload, err := DecodeCursor(query.Cursor)
		if err != nil {
			return CursorResult[E]{}, goInvalidCursor(err)
		}
		db = ApplyCursorFilter(db, payload, strategy, s.pkDBName)
	}
	db = s.applyIncludes(db.Order(orderExpr).Limit(query.Limit + 1))

	var rows []E
	if err := db.Find(&rows).Error; err != nil {
		return CursorResult[E]{}, err
	}

	hasMore := len(rows) > query.Limit
	if hasMore {
		rows = rows[:query.Limit]
	}
	next := ""
	if hasMore && len(rows) > 0 {
		next = BuildNextCursor(rows, strategy, s.pkGoName)
	}

	meta := CursorMeta{Limit: query.Limit, HasMore: hasMore, NextCursor: next}
	if query.IncludeTotal {
		countQuery, err := s.applyFilters(baseDB.Model(newModel[E]()), query)
		if err != nil {
			return CursorResult[E]{}, err
		}
		countQuery, err = s.applyVisibleStatuses(countQuery)
		if err != nil {
			return CursorResult[E]{}, err
		}
		countQuery, err = s.scopeToOwner(countQuery, s.currentUser(c))
		if err != nil {
			return CursorResult[E]{}, err
		}
		var total int64
		if err := countQuery.Count(&total).Error; err != nil {
			return CursorResult[E]{}, err
		}
		meta.Total = &total
	}
	return CursorResult[E]{Data: rows, Meta: meta}, nil
}

func goInvalidCursor(err error) error {
	return goerror.Keyed(http.StatusBadRequest, goerror.CRUDInvalidFilter, nil)
}
