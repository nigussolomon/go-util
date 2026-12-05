package gocrud

import (
	"fmt"
	"net/http"
	"reflect"
	"strings"

	"github.com/gin-gonic/gin"
	goerror "github.com/nigussolomon/go-error"
)

// Transition is a directed status edge with optional permission and action.
type Transition struct {
	From       string
	To         []string
	Permission string
	Action     func(*TransitionContext) error
}

// TransitionContext is passed to status actions and onTransition.
type TransitionContext struct {
	ID     any
	Entity any
	From   string
	To     string
	User   *OwnershipUser
}

// StatusPipelineConfig declares the status field and its transition graph.
type StatusPipelineConfig struct {
	Field               string
	Initial             string
	Transitions         []Transition
	TransitionsMap      map[string][]string
	AllowCreateStatuses []string
	OnTransition        func(*TransitionContext) error
}

func (s *Service[E, C, U]) statusFieldName() string {
	if s.opts.StatusPipeline == nil {
		return ""
	}
	return s.opts.StatusPipeline.Field
}

func statusOf(entity any, field string) string {
	value := ownershipField(entity, field)
	if !value.IsValid() || !value.CanInterface() {
		return ""
	}
	if value.Kind() == reflect.Ptr {
		if value.IsNil() {
			return ""
		}
		value = value.Elem()
	}
	if value.Kind() == reflect.String {
		return value.String()
	}
	return fmt.Sprint(value.Interface())
}

func (s *Service[E, C, U]) edges() []Transition {
	pipeline := s.opts.StatusPipeline
	edges := append([]Transition{}, pipeline.Transitions...)
	for from, targets := range pipeline.TransitionsMap {
		edges = append(edges, Transition{From: from, To: targets})
	}
	return edges
}

func (s *Service[E, C, U]) allowedTargets(from string) []string {
	targets := []string{}
	for _, edge := range s.edges() {
		if edge.From == from {
			targets = append(targets, edge.To...)
		}
	}
	return targets
}

func (s *Service[E, C, U]) edgeFor(from, to string) (Transition, bool) {
	for _, edge := range s.edges() {
		if edge.From != from {
			continue
		}
		for _, target := range edge.To {
			if target == to {
				return edge, true
			}
		}
	}
	return Transition{}, false
}

func (s *Service[E, C, U]) applyStatusOnCreate(entity *E) error {
	pipeline := s.opts.StatusPipeline
	field := s.statusFieldName()
	if field == "" || pipeline.Initial == "" {
		return nil
	}
	current := statusOf(entity, field)
	if current != "" {
		allowed := append([]string{pipeline.Initial}, pipeline.AllowCreateStatuses...)
		for _, value := range allowed {
			if value == current {
				return nil
			}
		}
		return goerror.Keyed(http.StatusBadRequest, goerror.CRUDStatusInvalidTransition,
			map[string]any{"allowed": strings.Join(allowed, ",")})
	}
	return setFieldValue(ownershipField(entity, field), pipeline.Initial)
}

func (s *Service[E, C, U]) validateStatusUpdate(entity *E, payload map[string]any, user *OwnershipUser) error {
	field := s.statusFieldName()
	if field == "" {
		return nil
	}
	current := statusOf(entity, field)
	incoming := ""
	for key, value := range payload {
		if ownershipFieldName(key) == ownershipFieldName(field) {
			incoming = fmt.Sprint(value)
		}
	}
	if incoming == "" || incoming == current {
		return nil
	}
	return s.checkTransition(current, incoming, user)
}

func (s *Service[E, C, U]) checkTransition(from, to string, user *OwnershipUser) error {
	edge, ok := s.edgeFor(from, to)
	if !ok {
		return goerror.Keyed(http.StatusBadRequest, goerror.CRUDStatusInvalidTransition,
			map[string]any{"allowed": strings.Join(s.allowedTargets(from), ",")})
	}
	if edge.Permission != "" {
		allowed := false
		if user != nil {
			for _, permission := range user.Permissions {
				if permission == edge.Permission {
					allowed = true
				}
			}
			if s.opts.SuperAdminPermission != "" {
				for _, permission := range user.Permissions {
					if permission == s.opts.SuperAdminPermission {
						allowed = true
					}
				}
			}
		}
		if !allowed {
			return goerror.Keyed(http.StatusForbidden, goerror.AuthPermissionDenied, nil)
		}
	}
	return nil
}

// ChangeStatus applies a declared transition and runs its side effects.
func (s *Service[E, C, U]) ChangeStatus(c *gin.Context, id any, status string) (E, error) {
	var zero E
	if s.opts.StatusPipeline == nil {
		return zero, goerror.Keyed(http.StatusNotFound, goerror.NotFound, nil)
	}
	entity, err := s.findForMutation(c, id)
	if err != nil {
		return zero, err
	}
	user := s.currentUser(c)
	field := s.statusFieldName()
	from := statusOf(entity, field)
	if err := s.checkTransition(from, status, user); err != nil {
		return zero, err
	}
	if err := setFieldValue(ownershipField(&entity, field), status); err != nil {
		return zero, err
	}
	if err := s.db.Save(&entity).Error; err != nil {
		return zero, err
	}

	edge, _ := s.edgeFor(from, status)
	context := &TransitionContext{ID: id, Entity: &entity, From: from, To: status, User: user}
	if edge.Action != nil {
		if err := edge.Action(context); err != nil {
			return zero, err
		}
	}
	if s.opts.StatusPipeline.OnTransition != nil {
		if err := s.opts.StatusPipeline.OnTransition(context); err != nil {
			return zero, err
		}
	}
	return entity, nil
}

func ownershipFieldName(name string) string {
	var builder strings.Builder
	for index, char := range name {
		if char >= 'A' && char <= 'Z' {
			if index > 0 {
				builder.WriteByte('_')
			}
			builder.WriteRune(char - 'A' + 'a')
			continue
		}
		builder.WriteRune(char)
	}
	return strings.TrimSuffix(builder.String(), "_")
}
