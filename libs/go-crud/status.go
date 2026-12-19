package gocrud

import (
	"fmt"
	"net/http"
	"reflect"
	"strings"

	"github.com/gin-gonic/gin"
	goerror "github.com/nigussolomon/go-util/libs/go-error"
	"gorm.io/gorm"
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

func (s *Service[E, C, U]) validateStatusUpdate(statusBefore string, payload map[string]any, user *OwnershipUser) error {
	field := s.statusFieldName()
	if field == "" {
		return nil
	}
	incoming := ""
	target := toSnakeCase(field)
	for key, value := range payload {
		if toSnakeCase(key) == target {
			incoming = fmt.Sprint(value)
		}
	}
	if incoming == "" || incoming == statusBefore {
		return nil
	}
	return s.checkTransition(statusBefore, incoming, user)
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

func (s *Service[E, C, U]) hasStatusTransitionCallbacks() bool {
	if s.opts.StatusPipeline == nil {
		return false
	}
	if s.opts.StatusPipeline.OnTransition != nil {
		return true
	}
	for _, edge := range s.opts.StatusPipeline.Transitions {
		if edge.Action != nil {
			return true
		}
	}
	return false
}

func (s *Service[E, C, U]) runStatusTransitionCallbacks(id any, entity *E, from, to string, user *OwnershipUser) error {
	if s.opts.StatusPipeline == nil || from == to || to == "" {
		return nil
	}
	edge, _ := s.edgeFor(from, to)
	tctx := &TransitionContext{ID: id, Entity: entity, From: from, To: to, User: user}
	if edge.Action != nil {
		if err := edge.Action(tctx); err != nil {
			return err
		}
	}
	if s.opts.StatusPipeline.OnTransition != nil {
		if err := s.opts.StatusPipeline.OnTransition(tctx); err != nil {
			return err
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
	var entity E
	err := s.transactionWithContext(requestContext(c), func(tx *gorm.DB) error {
		loaded, err := s.findForMutationWithDB(c, id, tx)
		if err != nil {
			return err
		}
		entity = loaded
		user := s.currentUser(c)
		field := s.statusFieldName()
		from := statusOf(entity, field)
		if err := s.checkTransition(from, status, user); err != nil {
			return err
		}
		if err := setFieldValue(ownershipField(&entity, field), status); err != nil {
			return err
		}
		if err := tx.Save(&entity).Error; err != nil {
			return err
		}

		return s.runStatusTransitionCallbacks(id, &entity, from, status, user)
	})
	if err != nil {
		return zero, err
	}
	return entity, nil
}
