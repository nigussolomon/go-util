package gocrud

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"reflect"
	"strings"

	"github.com/gin-gonic/gin"
	goerror "github.com/nigussolomon/go-util/libs/go-error"
	"gorm.io/gorm"
)

func requestContext(c *gin.Context) context.Context {
	if c != nil && c.Request != nil {
		return c.Request.Context()
	}
	return context.Background()
}

func (s *Service[E, C, U]) dbWithContext(c *gin.Context) *gorm.DB {
	return s.db.WithContext(requestContext(c))
}

func (s *Service[E, C, U]) logger() *slog.Logger {
	if s.opts.Logger != nil {
		return s.opts.Logger
	}
	return slog.Default()
}

func normalizeListQuery(q *ListQuery) {
	if q.Page <= 0 {
		q.Page = 1
	}
	if q.Limit <= 0 {
		q.Limit = 10
	}
	if q.Limit > 100 {
		q.Limit = 100
	}
}

// Service is a typed CRUD engine for one GORM entity.
type Service[E any, C any, U any] struct {
	db                  *gorm.DB
	opts                Options[E]
	pkDBName            string
	pkGoName            string
	events              *EventBus
	updateAllowedFields map[string]bool
	cursorStrat         CursorStrategy

	// display names, populated from RouteOptions (see SetDisplayNames). They
	// drive success messages and audit labels and the standalone handlers.
	entitySingular  string
	entityPlural    string
	responseMessage string
}

// New builds a CRUD service. E is the entity struct type; C and U are the
// create and update DTO types.
func New[E any, C any, U any](db *gorm.DB, opts Options[E]) *Service[E, C, U] {
	if opts.DB != nil {
		db = opts.DB
	}
	service := &Service[E, C, U]{db: db, opts: opts, events: NewEventBus()}
	service.detectPrimaryKey()
	service.updateAllowedFields = buildAllowedDTOFields[U](opts.Relations)
	if opts.CursorStrategy != nil {
		service.cursorStrat = *opts.CursorStrategy
	} else {
		service.cursorStrat = DetectCursorStrategy(db, newModel[E]())
	}
	service.entitySingular = entityName[E]()
	service.entityPlural = pluralize(service.entitySingular)
	return service
}

// SetDisplayNames overrides the singular/plural entity names and the success
// message used in responses. RegisterRoutes applies these from RouteOptions; call
// this directly when wiring the standalone handlers (see docs/PLAN-SWAGGER.md §5.3).
func (s *Service[E, C, U]) SetDisplayNames(singular, plural, responseMessage string) {
	if singular != "" {
		s.entitySingular = singular
	}
	if plural != "" {
		s.entityPlural = plural
	}
	s.responseMessage = responseMessage
}

func newModel[E any]() *E {
	var model E
	return &model
}

func (s *Service[E, C, U]) detectPrimaryKey() {
	model := newModel[E]()
	statement := &gorm.Statement{DB: s.db}
	_ = statement.Parse(model)
	if statement.Schema != nil && len(statement.Schema.PrimaryFields) > 0 {
		s.pkGoName = statement.Schema.PrimaryFields[0].Name
		s.pkDBName = statement.Schema.PrimaryFields[0].DBName
	}

	if s.opts.PrimaryKeyField != "" {
		if statement.Schema != nil {
			for _, field := range statement.Schema.Fields {
				if field.Name == s.opts.PrimaryKeyField || field.DBName == s.opts.PrimaryKeyField {
					s.pkGoName = field.Name
					s.pkDBName = field.DBName
					break
				}
			}
		}
		if s.pkDBName == "" || (s.pkGoName != s.opts.PrimaryKeyField && s.pkDBName != s.opts.PrimaryKeyField) {
			s.pkDBName = s.opts.PrimaryKeyField
		}
	}
	if s.pkDBName == "" {
		s.pkDBName = "id"
		s.pkGoName = "ID"
	}
}

func entityName[E any]() string {
	typeOf := reflect.TypeOf(*new(E))
	name := typeOf.Name()
	if name == "" {
		return "Resource"
	}
	return strings.ToLower(name[:1]) + name[1:]
}

func (s *Service[E, C, U]) primaryKeyValue(entity E) any {
	value := reflect.ValueOf(entity)
	if value.Kind() == reflect.Ptr {
		value = value.Elem()
	}
	if !value.IsValid() || s.pkGoName == "" {
		return nil
	}
	field := value.FieldByName(s.pkGoName)
	if !field.IsValid() {
		return nil
	}
	return field.Interface()
}

// FindAll returns a page of entities with pagination metadata.
func (s *Service[E, C, U]) FindAll(c *gin.Context, query ListQuery) (ListResult[E], error) {
	normalizeListQuery(&query)
	db := s.dbWithContext(c)
	countQuery, err := s.applyFilters(db.Model(newModel[E]()), query)
	if err != nil {
		return ListResult[E]{}, err
	}
	countQuery, err = s.applyVisibleStatuses(countQuery)
	if err != nil {
		return ListResult[E]{}, err
	}
	countQuery, err = s.scopeToOwner(countQuery, s.currentUser(c))
	if err != nil {
		return ListResult[E]{}, err
	}
	var total int64
	// Offset pagination includes totals by default (per the go-crud spec); cursor
	// pagination (FindAllWithCursor) keeps total opt-in via ?includeTotal=true.
	countTotal := query.IncludeTotal || query.Cursor == ""
	if countTotal {
		if err := countQuery.Count(&total).Error; err != nil {
			return ListResult[E]{}, err
		}
	}

	listQuery, err := s.applyFilters(db.Model(newModel[E]()), query)
	if err != nil {
		return ListResult[E]{}, err
	}
	listQuery, err = s.applyVisibleStatuses(listQuery)
	if err != nil {
		return ListResult[E]{}, err
	}
	listQuery, err = s.scopeToOwner(listQuery, s.currentUser(c))
	if err != nil {
		return ListResult[E]{}, err
	}
	listQuery, err = s.applyPagination(listQuery, query)
	if err != nil {
		return ListResult[E]{}, err
	}
	listQuery = s.applyIncludes(listQuery)

	var entities []E
	if err := listQuery.Find(&entities).Error; err != nil {
		return ListResult[E]{}, err
	}

	meta := PaginationMeta{Page: query.Page, Limit: query.Limit, Total: total}
	if countTotal {
		meta.TotalPages = int((total + int64(query.Limit) - 1) / int64(query.Limit))
	}
	return ListResult[E]{Data: entities, Meta: meta}, nil
}

// FindOne returns a single entity by primary key. When any lifecycle hook is
// configured with Transaction=true (including Before/AfterFindOne), the load and
// both hooks run inside a single DB transaction, so hook-side writes are isolated
// and roll back with the operation.
func (s *Service[E, C, U]) FindOne(c *gin.Context, id any) (E, error) {
	var zero E
	hookContext := &HookContext[E]{ID: id}
	var entity E
	operation := func(tx *gorm.DB) error {
		if err := s.runHook(s.opts.Hooks.BeforeFindOne, hookContext, tx); err != nil {
			return err
		}
		loaded, err := s.findForMutationWithDB(c, id, tx)
		if err != nil {
			return err
		}
		entity = loaded
		hookContext.Entity = &entity
		return s.runHook(s.opts.Hooks.AfterFindOne, hookContext, tx)
	}
	if s.hasTransactionalHooks() {
		if err := s.transactionWithContext(requestContext(c), operation); err != nil {
			return zero, err
		}
	} else {
		if err := operation(s.dbWithContext(c)); err != nil {
			return zero, err
		}
	}
	return entity, nil
}

// findForMutation loads an entity, applying ownership scoping when enabled.
// Non-owned records are indistinguishable from missing ones (404).
func (s *Service[E, C, U]) findForMutation(c *gin.Context, id any) (E, error) {
	return s.findForMutationWithDB(c, id, s.dbWithContext(c))
}

func (s *Service[E, C, U]) findForMutationWithDB(c *gin.Context, id any, db *gorm.DB) (E, error) {
	var entity E
	query := s.applyIncludes(db.Where(s.pkDBName+" = ?", id))
	scoped, err := s.scopeToOwner(query, s.currentUser(c))
	if err != nil {
		return entity, err
	}
	if err := scoped.First(&entity).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			if s.opts.EnforceOwnership {
				return entity, ownershipNotFound()
			}
			return entity, goerror.Keyed(http.StatusNotFound, goerror.CRUDEntityNotFound, nil)
		}
		return entity, err
	}
	return entity, nil
}

// enforceCreateOwnership auto-assigns the owner or rejects impersonation.
func (s *Service[E, C, U]) enforceCreateOwnership(c *gin.Context, entity *E, payload map[string]any) error {
	if !s.opts.EnforceOwnership || s.opts.UserOwnershipField == "" {
		return nil
	}
	user := s.currentUser(c)
	if user == nil {
		return goerror.Keyed(http.StatusForbidden, goerror.CRUDOwnershipForbidden, nil)
	}
	// Bypass users may create records owned by anyone (including themselves),
	// but ownership is still recorded — a record with no owner can never be
	// fetched via /mine and is effectively orphaned.
	if provided, exists := ownershipFromPayload(payload, s.opts.UserOwnershipField); exists {
		if !s.isOwnershipBypass(user) && !sameValue(provided, user.ID) {
			return ownershipNotFound()
		}
		return s.setOwnershipValue(entity, provided)
	}
	return s.setOwnershipValue(entity, user.ID)
}

// FindMine returns user-scoped records. It requires UserOwnershipField or
// FindMineQuery; enforcement is inherent to the endpoint.
func (s *Service[E, C, U]) FindMine(c *gin.Context, userID any, query ListQuery) (ListResult[E], error) {
	normalizeListQuery(&query)
	user := s.currentUser(c)
	if user == nil {
		return ListResult[E]{}, unauthorized()
	}

	db := s.dbWithContext(c)
	base, err := s.findMineQuery(db.Model(newModel[E]()), userID)
	if err != nil {
		return ListResult[E]{}, err
	}
	base, err = s.applyFilters(base, query)
	if err != nil {
		return ListResult[E]{}, err
	}
	base, err = s.applyVisibleStatuses(base)
	if err != nil {
		return ListResult[E]{}, err
	}
	var total int64
	countTotal := query.IncludeTotal || query.Cursor == ""
	if countTotal {
		if err := base.Session(&gorm.Session{}).Count(&total).Error; err != nil {
			return ListResult[E]{}, err
		}
	}

	scoped, err := s.findMineQuery(db.Model(newModel[E]()), userID)
	if err != nil {
		return ListResult[E]{}, err
	}
	scoped, err = s.applyFilters(scoped, query)
	if err != nil {
		return ListResult[E]{}, err
	}
	scoped, err = s.applyVisibleStatuses(scoped)
	if err != nil {
		return ListResult[E]{}, err
	}
	scoped, err = s.applyPagination(scoped, query)
	if err != nil {
		return ListResult[E]{}, err
	}
	scoped = s.applyIncludes(scoped)

	var entities []E
	if err := scoped.Find(&entities).Error; err != nil {
		return ListResult[E]{}, err
	}
	meta := PaginationMeta{Page: query.Page, Limit: query.Limit, Total: total}
	if countTotal {
		meta.TotalPages = int((total + int64(query.Limit) - 1) / int64(query.Limit))
	}
	return ListResult[E]{Data: entities, Meta: meta}, nil
}

// Create inserts a new entity. raw optionally carries the original JSON body so
// PATCH-style partial updates and relation fields are preserved exactly.
func (s *Service[E, C, U]) Create(c *gin.Context, payload C, raw ...json.RawMessage) (E, error) {
	var zero E
	rawBytes := firstRaw(raw)
	payloadMap, _, err := rawPayload(payload, rawBytes)
	if err != nil {
		return zero, err
	}

	hookContext := &HookContext[E]{Payload: payload}
	var entity E
	operation := func(tx *gorm.DB) error {
		var beforeHook []byte
		if s.opts.Hooks.BeforeCreate.Handler != nil {
			beforeHook, _ = json.Marshal(hookContext.Payload)
		}
		if err := s.runHook(s.opts.Hooks.BeforeCreate, hookContext, tx); err != nil {
			return err
		}
		if mutated, ok := hookContext.Payload.(C); ok {
			var afterHook []byte
			afterHook, err = json.Marshal(mutated)
			if err != nil {
				return err
			}
			if err := json.Unmarshal(afterHook, &entity); err != nil {
				return err
			}
			if s.opts.Hooks.BeforeCreate.Handler != nil && !bytes.Equal(beforeHook, afterHook) {
				var newMap map[string]any
				if mapErr := json.Unmarshal(afterHook, &newMap); mapErr == nil {
					if len(rawBytes) == 0 || payloadMap == nil {
						payloadMap = newMap
					} else {
						for k, v := range newMap {
							payloadMap[k] = v
						}
					}
				}
			}
		}
		if err := s.resolveRelations(requestContext(c), &entity, payloadMap); err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return goerror.Keyed(http.StatusNotFound, goerror.CRUDEntityNotFound, nil)
			}
			return err
		}
		if err := s.enforceCreateOwnership(c, &entity, payloadMap); err != nil {
			return err
		}
		if err := s.applyStatusOnCreate(&entity); err != nil {
			return err
		}
		if err := tx.Create(&entity).Error; err != nil {
			return err
		}
		if err := s.createApproval(tx, &entity, s.currentUser(c)); err != nil {
			return err
		}
		hookContext.Entity = &entity
		return s.runHook(s.opts.Hooks.AfterCreate, hookContext, tx)
	}

	requestBody := firstRaw(raw)
	if len(requestBody) == 0 {
		requestBody, err = json.Marshal(payload)
		if err != nil {
			return zero, err
		}
	}
	idempotencyRequest, idempotent, idempotencyErr := s.idempotencyRequest(c, requestBody)
	if idempotencyErr != nil {
		return zero, idempotencyErr
	}
	if idempotent {
		options := s.opts.Idempotency.defaults()
		var replay bool
		err = s.transactionWithContext(requestContext(c), func(tx *gorm.DB) error {
			decision, beginErr := options.Store.Begin(tx, idempotencyRequest)
			if beginErr != nil {
				return goerror.Keyed(http.StatusServiceUnavailable, goerror.IdempotencyStoreUnavailable, nil, beginErr)
			}
			if decisionErr := s.idempotencyError(decision); decisionErr != nil {
				return decisionErr
			}
			if decision.Kind == IdempotencyReplay {
				if unmarshalErr := json.Unmarshal(decision.Response, &entity); unmarshalErr != nil {
					return goerror.Keyed(http.StatusServiceUnavailable, goerror.IdempotencyStoreUnavailable, nil, unmarshalErr)
				}
				replay = true
				return nil
			}
			if operationErr := operation(tx); operationErr != nil {
				return operationErr
			}
			response, marshalErr := json.Marshal(entity)
			if marshalErr != nil {
				return marshalErr
			}
			if len(response) > options.MaxResponseBytes {
				return goerror.Keyed(http.StatusUnprocessableEntity, goerror.IdempotencyResponseTooLarge, nil)
			}
			return options.Store.Complete(tx, idempotencyRequestReservation(idempotencyRequest), http.StatusCreated, response)
		})
		if err != nil {
			return zero, err
		}
		if !replay {
			s.audit(c, "create", "", fmt.Sprint(s.primaryKeyValue(entity)), nil, snapshot(entity))
		}
		return entity, nil
	}

	if s.hasTransactionalHooks() || s.opts.ApprovalPipeline != nil {
		err = s.transactionWithContext(requestContext(c), operation)
	} else {
		err = operation(s.dbWithContext(c))
	}
	if err != nil {
		return zero, err
	}

	s.audit(c, "create", "", fmt.Sprint(s.primaryKeyValue(entity)), nil, snapshot(entity))
	return entity, nil
}

// Update applies a partial update to an existing entity.
func (s *Service[E, C, U]) Update(c *gin.Context, id any, payload U, raw ...json.RawMessage) (E, error) {
	var zero E
	entity, err := s.findForMutation(c, id)
	if err != nil {
		return zero, err
	}
	// Snapshot the pre-mutation state before hooks/payloads can change it.
	before := snapshot(entity)
	// Capture the resolved primary key: a raw PATCH body is unmarshalled straight
	// into the entity, so we must restore the id afterwards to prevent a forged
	// "id" field from redirecting Save to a different row (mass-assignment / IDOR).
	pkBefore := s.primaryKeyValue(entity)

	// Capture the ownership value so non-bypass users cannot reassign ownership via
	// PATCH (e.g. transfer a record to another user). Bypass (admin) users may set
	// it explicitly. When no ownership field is configured there is nothing to guard.
	var ownerField reflect.Value
	var ownerBefore any
	if s.opts.UserOwnershipField != "" {
		ownerField = ownershipField(&entity, s.opts.UserOwnershipField)
		if ownerField.IsValid() && ownerField.CanInterface() {
			ownerBefore = ownerField.Interface()
		}
	}

	// Capture status before unmarshaling so validateStatusUpdate compares the
	// persisted status against the incoming status instead of comparing the
	// already-overwritten entity against itself.
	statusBefore := statusOf(entity, s.statusFieldName())

	payloadMap, rawBytes, err := rawPayload(payload, firstRaw(raw))
	if err != nil {
		return zero, err
	}
	// Prevent mass assignment: restrict raw JSON unmarshaling to fields declared
	// on UpdateDTO (U) when U is a struct (allowing relation ID fields too).
	filteredBytes, err := filterBytesWithAllowed(rawBytes, payloadMap, s.updateAllowedFields)
	if err != nil {
		return zero, err
	}
	hookContext := &HookContext[E]{ID: id, Payload: payload, Entity: &entity}

	operation := func(tx *gorm.DB) error {
		if err := s.runHook(s.opts.Hooks.BeforeUpdate, hookContext, tx); err != nil {
			return err
		}
		if err := json.Unmarshal(filteredBytes, &entity); err != nil {
			return err
		}
		// Validate status transition on the actual decoded struct field rather
		// than raw JSON keys, preventing mixed-case key bypasses (e.g. "sTatus").
		if field := s.statusFieldName(); field != "" {
			if incoming := statusOf(entity, field); incoming != "" && incoming != statusBefore {
				if err := s.checkTransition(statusBefore, incoming, s.currentUser(c)); err != nil {
					return err
				}
			}
		}
		// Restore the primary key captured before the unmarshal (see above).
		if err := setFieldValue(ownershipField(&entity, s.pkGoName), pkBefore); err != nil {
			return err
		}
		var filteredMap map[string]any
		_ = json.Unmarshal(filteredBytes, &filteredMap)
		if err := s.resolveRelations(requestContext(c), &entity, filteredMap); err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return goerror.Keyed(http.StatusNotFound, goerror.CRUDEntityNotFound, nil)
			}
			return err
		}
		// Restore ownership AFTER resolveRelations for non-bypass users so
		// relation resolution cannot overwrite the owner foreign key.
		if s.opts.UserOwnershipField != "" && ownerField.IsValid() && ownerBefore != nil && !s.isOwnershipBypass(s.currentUser(c)) {
			_ = setFieldValue(ownerField, ownerBefore)
		}
		if err := tx.Save(&entity).Error; err != nil {
			return err
		}
		statusAfter := statusOf(entity, s.statusFieldName())
		if err := s.runStatusTransitionCallbacks(id, &entity, statusBefore, statusAfter, s.currentUser(c)); err != nil {
			return err
		}
		hookContext.Entity = &entity
		return s.runHook(s.opts.Hooks.AfterUpdate, hookContext, tx)
	}

	if s.hasTransactionalHooks() || s.hasStatusTransitionCallbacks() {
		err = s.transactionWithContext(requestContext(c), operation)
	} else {
		err = operation(s.dbWithContext(c))
	}
	if err != nil {
		return zero, err
	}

	s.audit(c, "update", "", fmt.Sprint(s.primaryKeyValue(entity)), before, snapshot(entity))
	return entity, nil
}

// Remove deletes an entity by primary key.
func (s *Service[E, C, U]) Remove(c *gin.Context, id any) (bool, error) {
	entity, err := s.findForMutation(c, id)
	if err != nil {
		return false, err
	}
	before := snapshot(entity)

	hookContext := &HookContext[E]{ID: id, Entity: &entity}
	operation := func(tx *gorm.DB) error {
		if err := s.runHook(s.opts.Hooks.BeforeRemove, hookContext, tx); err != nil {
			return err
		}
		if err := tx.Delete(&entity).Error; err != nil {
			return err
		}
		hookContext.Deleted = true
		return s.runHook(s.opts.Hooks.AfterRemove, hookContext, tx)
	}

	if s.hasTransactionalHooks() {
		err = s.transactionWithContext(requestContext(c), operation)
	} else {
		err = operation(s.dbWithContext(c))
	}
	if err != nil {
		return false, err
	}

	s.audit(c, "remove", "", fmt.Sprint(id), before, nil)
	return true, nil
}

// FindAuditLogs returns a page of the persistent audit trail.
func (s *Service[E, C, U]) FindAuditLogs(c *gin.Context, query AuditLogQuery) (ListResult[AuditLog], error) {
	return s.findAuditLogs(query)
}

func firstRaw(raw []json.RawMessage) []byte {
	if len(raw) > 0 {
		return raw[0]
	}
	return nil
}

// snapshot deep-copies an entity into a generic JSON map for audit before/after
// state. A fresh copy is essential: Update mutates the loaded entity in place.
func snapshot(entity any) any {
	if entity == nil {
		return nil
	}
	data, err := json.Marshal(entity)
	if err != nil {
		return nil
	}
	var copy any
	if err := json.Unmarshal(data, &copy); err != nil {
		return nil
	}
	return copy
}

func buildAllowedDTOFields[U any](relations []RelationConfig) map[string]bool {
	var zero U
	t := reflect.TypeOf(zero)
	if t == nil {
		return nil
	}
	for t.Kind() == reflect.Ptr {
		t = t.Elem()
	}
	if t.Kind() != reflect.Struct {
		return nil
	}
	allowed := map[string]bool{}
	collectJSONFields(t, allowed)
	for _, rel := range relations {
		idField := rel.IDField
		if idField == "" {
			idField = rel.Property + "ID"
		}
		allowed[strings.ToLower(idField)] = true
		allowed[strings.ToLower(toSnakeCase(idField))] = true
	}
	return allowed
}

func filterBytesWithAllowed(raw []byte, payloadMap map[string]any, allowed map[string]bool) ([]byte, error) {
	if allowed == nil {
		return raw, nil
	}
	filtered := make(map[string]any, len(payloadMap))
	for k, v := range payloadMap {
		if allowed[strings.ToLower(k)] || allowed[strings.ToLower(toSnakeCase(k))] {
			filtered[k] = v
		}
	}
	return json.Marshal(filtered)
}

// filterBytesForDTO restricts raw JSON update bytes to keys declared on the
// UpdateDTO struct type U (plus any configured relation ID fields) so callers
// cannot mass-assign entity-only fields omitted from UpdateDTO.
func filterBytesForDTO[U any](raw []byte, payloadMap map[string]any, relations []RelationConfig) ([]byte, error) {
	return filterBytesWithAllowed(raw, payloadMap, buildAllowedDTOFields[U](relations))
}

func collectJSONFields(t reflect.Type, out map[string]bool) {
	for i := 0; i < t.NumField(); i++ {
		f := t.Field(i)
		if !f.IsExported() {
			continue
		}
		if f.Anonymous {
			ft := f.Type
			for ft.Kind() == reflect.Ptr {
				ft = ft.Elem()
			}
			if ft.Kind() == reflect.Struct {
				collectJSONFields(ft, out)
				continue
			}
		}
		tag := f.Tag.Get("json")
		if tag == "-" {
			continue
		}
		name := strings.Split(tag, ",")[0]
		if name == "" {
			name = f.Name
		}
		out[strings.ToLower(name)] = true
		out[strings.ToLower(f.Name)] = true
		out[strings.ToLower(toSnakeCase(f.Name))] = true
	}
}
