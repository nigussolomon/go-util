package gocrud

import (
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/nigussolomon/go-util/libs/go-error"
	"gorm.io/gorm"
)

// FilterCondition is a single parsed filter[field_operator]=value pair.
type FilterCondition struct {
	Field    string
	Operator string
	Value    string
}

// FilterGroup is a nested and/or group of conditions.
type FilterGroup struct {
	Logic      string // "and" | "or"
	Conditions []FilterCondition
}

// ListQuery is the parsed query for list endpoints.
type ListQuery struct {
	Page           int    `form:"page"`
	Limit          int    `form:"limit"`
	OrderBy        string `form:"orderBy"`
	OrderDirection string `form:"orderDirection"`
	IncludeTotal   bool   `form:"includeTotal"`
	Cursor         string `form:"cursor"` // Phase 6

	Conditions []FilterCondition
	Groups     []FilterGroup
}

const operators = "eq|ne|cont|notcont|starts|ends|gte|lte|gt|lt|in|nin|isnull"

var (
	identifierRE = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_]*$`)
	filterKeyRE  = regexp.MustCompile(`^filter\[([A-Za-z][A-Za-z0-9_]*)_(` + operators + `)\]$`)
	groupKeyRE   = regexp.MustCompile(`^filter\[(and|or)\]\[(\d+)\]\[([A-Za-z][A-Za-z0-9_]*)_(` + operators + `)\]$`)
)

// ParseListQuery binds pagination params and extracts filter[...] keys from the
// raw URL query (gin's default binder cannot parse bracketed keys).
func ParseListQuery(c *gin.Context) (ListQuery, error) {
	var query ListQuery
	if err := c.ShouldBindQuery(&query); err != nil {
		return query, goerror.Keyed(400, goerror.CRUDInvalidFilter, nil)
	}
	if query.Page <= 0 {
		query.Page = 1
	}
	if query.Limit <= 0 {
		query.Limit = 10
	}
	if query.Limit > 100 {
		query.Limit = 100
	}

	groups := map[string]map[int]FilterCondition{}
	for key, values := range c.Request.URL.Query() {
		value := ""
		if len(values) > 0 {
			value = values[0]
		}
		if match := groupKeyRE.FindStringSubmatch(key); match != nil {
			index, err := strconv.Atoi(match[2])
			if err != nil {
				continue
			}
			if groups[match[1]] == nil {
				groups[match[1]] = map[int]FilterCondition{}
			}
			groups[match[1]][index] = FilterCondition{Field: match[3], Operator: match[4], Value: value}
			continue
		}
		if match := filterKeyRE.FindStringSubmatch(key); match != nil {
			query.Conditions = append(query.Conditions,
				FilterCondition{Field: match[1], Operator: match[2], Value: value})
		}
	}

	for _, logic := range []string{"and", "or"} {
		if indexed, ok := groups[logic]; ok {
			indexes := make([]int, 0, len(indexed))
			for index := range indexed {
				indexes = append(indexes, index)
			}
			sort.Ints(indexes)
			group := FilterGroup{Logic: logic}
			for _, index := range indexes {
				group.Conditions = append(group.Conditions, indexed[index])
			}
			query.Groups = append(query.Groups, group)
		}
	}

	return query, nil
}

func (s *Service[E, C, U]) applyFilters(db *gorm.DB, query ListQuery) (*gorm.DB, error) {
	parts := []string{}
	args := []any{}

	for _, condition := range query.Conditions {
		clause, values, ok := s.buildCondition(condition)
		if !ok {
			continue
		}
		parts = append(parts, clause)
		args = append(args, values...)
	}
	for _, group := range query.Groups {
		clause, values := s.buildGroup(group)
		if clause == "" {
			continue
		}
		parts = append(parts, clause)
		args = append(args, values...)
	}

	if len(parts) > 0 {
		db = db.Where("("+strings.Join(parts, " AND ")+")", args...)
	}
	return db, nil
}

func (s *Service[E, C, U]) buildGroup(group FilterGroup) (string, []any) {
	parts := []string{}
	args := []any{}
	for _, condition := range group.Conditions {
		clause, values, ok := s.buildCondition(condition)
		if !ok {
			continue
		}
		parts = append(parts, clause)
		args = append(args, values...)
	}
	if len(parts) == 0 {
		return "", nil
	}
	separator := " AND "
	if group.Logic == "or" {
		separator = " OR "
	}
	return "(" + strings.Join(parts, separator) + ")", args
}

func (s *Service[E, C, U]) buildCondition(condition FilterCondition) (string, []any, bool) {
	if !identifierRE.MatchString(condition.Field) || !s.isFilterAllowed(condition.Field) {
		return "", nil, false
	}
	column := toSnakeCase(condition.Field)
	value := condition.Value

	switch condition.Operator {
	case "eq":
		return fmt.Sprintf("%s = ?", column), []any{value}, true
	case "ne":
		return fmt.Sprintf("%s <> ?", column), []any{value}, true
	case "cont":
		return fmt.Sprintf("%s %s ? ESCAPE '\\'", column, s.likeOperator()), []any{"%" + escapeLike(value) + "%"}, true
	case "notcont":
		return fmt.Sprintf("%s NOT %s ? ESCAPE '\\'", column, s.likeOperator()), []any{"%" + escapeLike(value) + "%"}, true
	case "starts":
		return fmt.Sprintf("%s %s ? ESCAPE '\\'", column, s.likeOperator()), []any{escapeLike(value) + "%"}, true
	case "ends":
		return fmt.Sprintf("%s %s ? ESCAPE '\\'", column, s.likeOperator()), []any{"%" + escapeLike(value)}, true
	case "gte":
		return fmt.Sprintf("%s >= ?", column), []any{value}, true
	case "lte":
		return fmt.Sprintf("%s <= ?", column), []any{value}, true
	case "gt":
		return fmt.Sprintf("%s > ?", column), []any{value}, true
	case "lt":
		return fmt.Sprintf("%s < ?", column), []any{value}, true
	case "in", "nin":
		items := []string{}
		for _, item := range strings.Split(value, ",") {
			if trimmed := strings.TrimSpace(item); trimmed != "" {
				items = append(items, trimmed)
			}
		}
		if len(items) == 0 {
			return "", nil, false
		}
		if condition.Operator == "in" {
			return fmt.Sprintf("%s IN ?", column), []any{items}, true
		}
		return fmt.Sprintf("%s NOT IN ?", column), []any{items}, true
	case "isnull":
		if strings.EqualFold(value, "true") || value == "1" {
			return fmt.Sprintf("%s IS NULL", column), nil, true
		}
		return fmt.Sprintf("%s IS NOT NULL", column), nil, true
	}
	return "", nil, false
}

func (s *Service[E, C, U]) isFilterAllowed(field string) bool {
	for _, allowed := range s.opts.AllowedFilters {
		if allowed == field || toSnakeCase(allowed) == toSnakeCase(field) {
			return true
		}
	}
	return false
}

func (s *Service[E, C, U]) likeOperator() string {
	if s.db.Dialector != nil && s.db.Dialector.Name() == "postgres" {
		return "ILIKE"
	}
	return "LIKE"
}

// escapeLike escapes the SQL LIKE wildcards (% and _) and the escape character
// itself, so a search value is matched literally rather than as a pattern. The
// queries above pair this with `ESCAPE '\'`.
func escapeLike(value string) string {
	var builder strings.Builder
	for _, runeValue := range value {
		if runeValue == '\\' || runeValue == '%' || runeValue == '_' {
			builder.WriteByte('\\')
		}
		builder.WriteRune(runeValue)
	}
	return builder.String()
}

func (s *Service[E, C, U]) applyPagination(db *gorm.DB, query ListQuery) (*gorm.DB, error) {
	if query.OrderBy != "" {
		if !identifierRE.MatchString(query.OrderBy) || !s.isSortAllowed(query.OrderBy) {
			return db, goerror.Keyed(400, goerror.CRUDInvalidSort, nil)
		}
		direction := strings.ToUpper(query.OrderDirection)
		if direction != "ASC" && direction != "DESC" {
			direction = "DESC"
		}
		db = db.Order(toSnakeCase(query.OrderBy) + " " + direction)
	} else {
		db = db.Order(s.pkDBName + " DESC")
	}
	return db.Offset((query.Page - 1) * query.Limit).Limit(query.Limit), nil
}

func (s *Service[E, C, U]) isSortAllowed(field string) bool {
	if len(s.opts.AllowedSortFields) == 0 {
		return field == s.pkDBName || toSnakeCase(field) == s.pkDBName || field == s.pkGoName
	}
	for _, allowed := range s.opts.AllowedSortFields {
		if allowed == field || toSnakeCase(allowed) == toSnakeCase(field) {
			return true
		}
	}
	return false
}

func toSnakeCase(name string) string {
	runes := []rune(name)
	var builder strings.Builder
	for index, char := range runes {
		if char >= 'A' && char <= 'Z' {
			previous := rune(0)
			if index > 0 {
				previous = runes[index-1]
			}
			next := rune(0)
			if index+1 < len(runes) {
				next = runes[index+1]
			}
			if index > 0 && ((previous >= 'a' && previous <= 'z') ||
				(previous >= '0' && previous <= '9') ||
				(previous >= 'A' && previous <= 'Z' && next >= 'a' && next <= 'z')) {
				builder.WriteByte('_')
			}
			builder.WriteRune(char - 'A' + 'a')
			continue
		}
		builder.WriteRune(char)
	}
	return builder.String()
}
