package gocrud

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"reflect"
	"strings"

	goerror "github.com/nigussolomon/go-util/libs/go-error"
	"gorm.io/gorm"
)

// decodeEntity converts a typed DTO into the entity using JSON field tags.
func decodeEntity[E any, C any](payload C) (E, error) {
	var entity E
	data, err := json.Marshal(payload)
	if err != nil {
		return entity, err
	}
	if err := json.Unmarshal(data, &entity); err != nil {
		return entity, err
	}
	return entity, nil
}

// rawPayload returns the DTO as a generic map, used for relation resolution
// and partial updates.
func rawPayload[C any](payload C, raw []byte) (map[string]any, []byte, error) {
	result := map[string]any{}
	bytes := raw
	if len(bytes) == 0 {
		encoded, err := json.Marshal(payload)
		if err != nil {
			return nil, nil, err
		}
		bytes = encoded
	}
	if err := json.Unmarshal(bytes, &result); err != nil {
		return nil, nil, err
	}
	return result, bytes, nil
}

// resolveRelations assigns {Property}ID payload values to their related entities.
func (s *Service[E, C, U]) resolveRelations(ctx context.Context, entity *E, payload map[string]any) error {
	for _, relation := range s.opts.Relations {
		candidates := []string{relation.IDField}
		if relation.IDField == "" {
			snake := toSnakeCase(relation.Property) + "_id"
			candidates = []string{relation.Property + "ID", snake}
			// Guard the first-letter slice so an empty Property can never panic on
			// Property[:1]; a 1-char Property degrades to a duplicate candidate.
			if len(relation.Property) > 0 {
				lower := strings.ToLower(relation.Property[:1]) + relation.Property[1:]
				candidates = append(candidates,
					lower+"ID",
					lower+"Id",
					snakeToCamel(toSnakeCase(relation.Property)),
				)
			}
		}
		value, exists := any(nil), false
		for _, candidate := range candidates {
			if candidate == "" {
				continue
			}
			if found, ok := payload[candidate]; ok {
				value, exists = found, true
				break
			}
		}
		if !exists || value == nil || value == "" {
			continue
		}
		if number, ok := value.(float64); ok && number == 0 {
			continue
		}
		if number, ok := value.(int64); ok && number == 0 {
			continue
		}
		if relation.Repo == nil || relation.Repo.Statement.Model == nil {
			return fmt.Errorf("gocrud: relation %s has no scoped repository", relation.Property)
		}

		modelType := reflect.TypeOf(relation.Repo.Statement.Model)
		for modelType.Kind() == reflect.Ptr {
			modelType = modelType.Elem()
		}
		target := reflect.New(modelType)
		// Clone a fresh GORM session so relation.Repo's shared Statement is never
		// mutated across concurrent or sequential requests.
		if err := relation.Repo.Session(&gorm.Session{}).WithContext(ctx).First(target.Interface(), normalizeID(value)).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				// The resource name comes from the configured model (never from user
				// input), so it is safe to interpolate into the client message. The
				// raw id is kept in SafeDetails, which is only emitted in debug mode.
				resource := modelType.Name()
				return goerror.Keyed(http.StatusNotFound, goerror.CRUDRelationNotFound,
					map[string]any{"resource": resource},
					fmt.Sprintf("%s with id %v not found", resource, value))
			}
			return err
		}

		destination := reflect.ValueOf(entity).Elem().FieldByName(relation.Property)
		if !destination.IsValid() || !destination.CanSet() {
			return fmt.Errorf("gocrud: relation field %s not found on entity", relation.Property)
		}
		if destination.Kind() == reflect.Ptr {
			pointer := reflect.New(destination.Type().Elem())
			pointer.Elem().Set(target.Elem())
			destination.Set(pointer)
			continue
		}
		destination.Set(target.Elem())
	}
	return nil
}

func normalizeID(value any) any {
	if number, ok := value.(float64); ok && number == float64(int64(number)) {
		return int64(number)
	}
	return value
}

// applyIncludes adds GORM Preload clauses for configured relations.
func (s *Service[E, C, U]) applyIncludes(db *gorm.DB) *gorm.DB {
	for _, include := range s.opts.Include {
		db = db.Preload(include)
	}
	return db
}
