package gocrud

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
	goerror "github.com/nigussolomon/go-util/libs/go-error"
	"gorm.io/gorm"
)

// ApprovalModification is a requested change to one field.
type ApprovalModification struct {
	Field            string `json:"field" example:"title"`
	CurrentValue     any    `json:"currentValue,omitempty"`
	CurrentValueHash string `json:"currentValueHash,omitempty" example:"a1b2c3d4e5f6"`
	WantedValue      any    `json:"wantedValue,omitempty"`
	Note             string `json:"note,omitempty" example:"Please fix the typo"`
}

// ApprovalStatus is the current review state of a record.
type ApprovalStatus struct {
	ID                   uint                   `gorm:"primaryKey" json:"id"`
	Entity               string                 `gorm:"index:idx_approval_entity_status,priority:1" json:"entity"`
	EntityID             string                 `gorm:"index:idx_approval_entity_status,priority:2" json:"entityId"`
	Status               string                 `gorm:"index:idx_approval_entity_status,priority:3" json:"status"`
	RequestedBy          string                 `json:"requestedBy,omitempty"`
	DecidedBy            string                 `json:"decidedBy,omitempty"`
	DecidedAt            *time.Time             `json:"decidedAt,omitempty"`
	CurrentModifications []ApprovalModification `gorm:"type:jsonb;serializer:json" json:"currentModifications,omitempty"`
	CreatedAt            time.Time              `json:"createdAt"`
	UpdatedAt            time.Time              `json:"updatedAt"`
}

func (ApprovalStatus) TableName() string { return "approval_statuses" }

// ApprovalModificationHistory is an immutable record of every modification request.
type ApprovalModificationHistory struct {
	ID               uint      `gorm:"primaryKey" json:"id"`
	ApprovalID       uint      `gorm:"index" json:"approvalId"`
	Field            string    `json:"field"`
	CurrentValue     any       `gorm:"type:jsonb;serializer:json" json:"currentValue,omitempty"`
	CurrentValueHash string    `json:"currentValueHash,omitempty"`
	WantedValue      any       `gorm:"type:jsonb;serializer:json" json:"wantedValue,omitempty"`
	Note             string    `json:"note,omitempty"`
	CreatedAt        time.Time `json:"createdAt"`
}

func (ApprovalModificationHistory) TableName() string { return "approval_modification_history" }

type ApprovalPermissions struct {
	Submit, Approve, Reject, RequestModification, Resubmit string
}

type ApprovalHookContext struct {
	ID             any
	User           *OwnershipUser
	Approval       *ApprovalStatus
	PreviousStatus string
	Modifications  []ApprovalModification
	Note           string
}

type ApprovalHooks struct {
	BeforeSubmit, AfterSubmit                           func(*ApprovalHookContext) error
	BeforeApprove, AfterApprove                         func(*ApprovalHookContext) error
	BeforeReject, AfterReject                           func(*ApprovalHookContext) error
	BeforeRequestModification, AfterRequestModification func(*ApprovalHookContext) error
	BeforeResubmit, AfterResubmit                       func(*ApprovalHookContext) error
}

type ResubmitCheckContext struct {
	Modifications []ApprovalModification
	Satisfied     map[string]bool
	Entity        any
}

type ResubmitCheck struct {
	Mode          string // "all" (default) | "any"
	IgnoreFields  []string
	CustomChecker func(ResubmitCheckContext) bool
}

type ApprovalPipelineConfig struct {
	Enabled         bool
	InitialStatus   string // "draft" (default) | "submitted"
	Permissions     ApprovalPermissions
	VisibleStatuses []string
	ResubmitCheck   *ResubmitCheck
	Hooks           ApprovalHooks
}

type RequestModificationPayload struct {
	Modifications []ApprovalModification `json:"modifications"`
	Note          string                 `json:"note" example:"Please update the title."`
}

// ApprovalView bundles the current status with its modification history.
type ApprovalView struct {
	Approval *ApprovalStatus               `json:"approval"`
	History  []ApprovalModificationHistory `json:"history"`
}

// Migrate creates the library-owned audit and approval tables.
func Migrate(db *gorm.DB) error {
	return db.AutoMigrate(&AuditLog{}, &ApprovalStatus{}, &ApprovalModificationHistory{})
}

func canonicalJSON(value any) string {
	encoded, err := json.Marshal(value)
	if err != nil {
		return fmt.Sprint(value)
	}
	return string(encoded)
}

func hashValue(value any) string {
	sum := sha256.Sum256([]byte(canonicalJSON(value)))
	return hex.EncodeToString(sum[:])
}

func (s *Service[E, C, U]) approvalEntityName() string {
	return entityName[E]()
}

func (s *Service[E, C, U]) createApproval(tx *gorm.DB, entity *E, user *OwnershipUser) error {
	pipeline := s.opts.ApprovalPipeline
	if pipeline == nil {
		return nil
	}
	initial := pipeline.InitialStatus
	if initial == "" {
		initial = "draft"
	}
	row := &ApprovalStatus{
		Entity:    s.approvalEntityName(),
		EntityID:  fmt.Sprint(s.primaryKeyValue(*entity)),
		Status:    initial,
		CreatedAt: time.Now().UTC(),
		UpdatedAt: time.Now().UTC(),
	}
	if initial == "submitted" && user != nil {
		row.RequestedBy = fmt.Sprint(user.ID)
	}
	return tx.Create(row).Error
}

func (s *Service[E, C, U]) approvalFor(ctx context.Context, entityID any) (*ApprovalStatus, error) {
	var approval ApprovalStatus
	if err := s.db.WithContext(ctx).Where("entity = ? AND entity_id = ?", s.approvalEntityName(),
		fmt.Sprint(entityID)).Order("id DESC").First(&approval).Error; err != nil {
		return nil, err
	}
	return &approval, nil
}

func (s *Service[E, C, U]) checkApprovalPermission(user *OwnershipUser, permission string) error {
	if permission == "" {
		return nil
	}
	if user == nil {
		return goerror.Keyed(http.StatusForbidden, goerror.CRUDOwnershipForbidden, nil)
	}
	if hasPermission(user, permission) ||
		(s.opts.SuperAdminPermission != "" && hasPermission(user, s.opts.SuperAdminPermission)) {
		return nil
	}
	return goerror.Keyed(http.StatusForbidden, goerror.AuthPermissionDenied, nil)
}

func (s *Service[E, C, U]) runApprovalHook(hook func(*ApprovalHookContext) error, context *ApprovalHookContext) error {
	if hook == nil {
		return nil
	}
	return hook(context)
}

func (s *Service[E, C, U]) transitionApproval(c *gin.Context, id any, allowed []string, to string, action string, mutator func(*ApprovalStatus)) (*ApprovalStatus, error) {
	return s.transitionApprovalWithCheck(c, id, allowed, to, action, nil, mutator)
}

func (s *Service[E, C, U]) transitionApprovalWithCheck(
	c *gin.Context,
	id any,
	allowed []string,
	to string,
	action string,
	preCheck func(*gorm.DB, *E, *ApprovalStatus) error,
	mutator func(*ApprovalStatus),
) (*ApprovalStatus, error) {
	pipeline := s.opts.ApprovalPipeline
	if pipeline == nil {
		return nil, goerror.Keyed(http.StatusNotFound, goerror.NotFound, nil)
	}
	user := s.currentUser(c)
	if err := s.checkApprovalPermission(user, approvalPermission(pipeline.Permissions, action)); err != nil {
		return nil, err
	}
	var updated *ApprovalStatus
	err := s.transactionWithContext(requestContext(c), func(tx *gorm.DB) error {
		// Respect EnforceOwnership: non-owner, non-bypass callers get 404 (no
		// existence leak); bypass users (admin) pass through unscoped.
		entity, err := s.findForMutationWithDB(c, id, tx)
		if err != nil {
			return err
		}
		var approval ApprovalStatus
		if err := tx.Where("entity = ? AND entity_id = ?", s.approvalEntityName(), fmt.Sprint(id)).
			Order("id DESC").First(&approval).Error; err != nil {
			return goerror.Keyed(http.StatusNotFound, goerror.CRUDApprovalNotFound, nil)
		}
		if len(allowed) > 0 {
			permitted := false
			for _, status := range allowed {
				if approval.Status == status {
					permitted = true
				}
			}
			if !permitted {
				return goerror.Keyed(http.StatusBadRequest, goerror.CRUDApprovalIllegalTransition, nil)
			}
		}
		if preCheck != nil {
			if err := preCheck(tx, &entity, &approval); err != nil {
				return err
			}
		}
		hctx := &ApprovalHookContext{ID: id, User: user, Approval: &approval, PreviousStatus: approval.Status}
		if err := s.runApprovalHook(approvalBeforeHook(pipeline.Hooks, action), hctx); err != nil {
			return err
		}
		previousStatus := approval.Status
		mutator(&approval)
		approval.Status = to
		approval.UpdatedAt = time.Now().UTC()
		res := tx.Model(&ApprovalStatus{}).
			Where("id = ? AND status = ?", approval.ID, previousStatus).
			Updates(map[string]any{
				"status":                approval.Status,
				"requested_by":          approval.RequestedBy,
				"decided_by":            approval.DecidedBy,
				"decided_at":            approval.DecidedAt,
				"current_modifications": approval.CurrentModifications,
				"updated_at":            approval.UpdatedAt,
			})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected == 0 {
			return goerror.Keyed(http.StatusBadRequest, goerror.CRUDApprovalIllegalTransition, nil)
		}
		hctx.Approval = &approval
		if err := s.runApprovalHook(approvalAfterHook(pipeline.Hooks, action), hctx); err != nil {
			return err
		}
		updated = &approval
		return nil
	})
	if err != nil {
		return nil, err
	}
	return updated, nil
}

func approvalPermission(permissions ApprovalPermissions, action string) string {
	switch action {
	case "submit":
		return permissions.Submit
	case "approve":
		return permissions.Approve
	case "reject":
		return permissions.Reject
	case "requestModification":
		return permissions.RequestModification
	case "resubmit":
		return permissions.Resubmit
	}
	return ""
}

func approvalBeforeHook(hooks ApprovalHooks, action string) func(*ApprovalHookContext) error {
	switch action {
	case "submit":
		return hooks.BeforeSubmit
	case "approve":
		return hooks.BeforeApprove
	case "reject":
		return hooks.BeforeReject
	case "requestModification":
		return hooks.BeforeRequestModification
	case "resubmit":
		return hooks.BeforeResubmit
	}
	return nil
}

func approvalAfterHook(hooks ApprovalHooks, action string) func(*ApprovalHookContext) error {
	switch action {
	case "submit":
		return hooks.AfterSubmit
	case "approve":
		return hooks.AfterApprove
	case "reject":
		return hooks.AfterReject
	case "requestModification":
		return hooks.AfterRequestModification
	case "resubmit":
		return hooks.AfterResubmit
	}
	return nil
}

func (s *Service[E, C, U]) GetApproval(c *gin.Context, id any) (ApprovalView, error) {
	// Respect EnforceOwnership: non-owner, non-bypass callers get 404 (no existence
	// leak). Without this, any authenticated user could read another user's approval
	// state and the field values stored in CurrentModifications.
	if _, err := s.findForMutation(c, id); err != nil {
		return ApprovalView{}, err
	}
	approval, err := s.approvalFor(requestContext(c), id)
	if err != nil {
		return ApprovalView{}, goerror.Keyed(http.StatusNotFound, goerror.CRUDApprovalNotFound, nil)
	}
	var history []ApprovalModificationHistory
	if err := s.dbWithContext(c).Where("approval_id = ?", approval.ID).Order("id DESC").Find(&history).Error; err != nil {
		return ApprovalView{}, err
	}
	return ApprovalView{Approval: approval, History: history}, nil
}

func (s *Service[E, C, U]) SubmitApproval(c *gin.Context, id any) (*ApprovalStatus, error) {
	user := s.currentUser(c)
	return s.transitionApproval(c, id, []string{"draft"}, "submitted", "submit", func(row *ApprovalStatus) {
		if user != nil {
			row.RequestedBy = fmt.Sprint(user.ID)
		}
	})
}

func (s *Service[E, C, U]) ApproveApproval(c *gin.Context, id any) (*ApprovalStatus, error) {
	return s.transitionApproval(c, id, []string{"submitted", "resubmitted"}, "approved", "approve", func(row *ApprovalStatus) {
		now := time.Now().UTC()
		row.DecidedAt = &now
		if user := s.currentUser(c); user != nil {
			row.DecidedBy = fmt.Sprint(user.ID)
		}
	})
}

func (s *Service[E, C, U]) RejectApproval(c *gin.Context, id any) (*ApprovalStatus, error) {
	return s.transitionApproval(c, id, []string{"submitted", "resubmitted"}, "rejected", "reject", func(row *ApprovalStatus) {
		now := time.Now().UTC()
		row.DecidedAt = &now
		if user := s.currentUser(c); user != nil {
			row.DecidedBy = fmt.Sprint(user.ID)
		}
	})
}

func (s *Service[E, C, U]) RequestModification(c *gin.Context, id any, payload RequestModificationPayload) (*ApprovalStatus, error) {
	pipeline := s.opts.ApprovalPipeline
	if pipeline == nil {
		return nil, goerror.Keyed(http.StatusNotFound, goerror.NotFound, nil)
	}
	user := s.currentUser(c)
	if err := s.checkApprovalPermission(user, pipeline.Permissions.RequestModification); err != nil {
		return nil, err
	}
	var updated *ApprovalStatus
	err := s.transactionWithContext(requestContext(c), func(tx *gorm.DB) error {
		entity, err := s.findForMutationWithDB(c, id, tx)
		if err != nil {
			return err
		}
		for index := range payload.Modifications {
			item := &payload.Modifications[index]
			if item.CurrentValue == nil {
				field := ownershipField(&entity, item.Field)
				if field.IsValid() && field.CanInterface() {
					item.CurrentValue = field.Interface()
				}
			}
			if item.CurrentValueHash == "" {
				item.CurrentValueHash = hashValue(item.CurrentValue)
			}
		}
		var approval ApprovalStatus
		if err := tx.Where("entity = ? AND entity_id = ?", s.approvalEntityName(), fmt.Sprint(id)).
			Order("id DESC").First(&approval).Error; err != nil {
			return goerror.Keyed(http.StatusNotFound, goerror.CRUDApprovalNotFound, nil)
		}
		permitted := false
		for _, status := range []string{"submitted", "resubmitted"} {
			if approval.Status == status {
				permitted = true
				break
			}
		}
		if !permitted {
			return goerror.Keyed(http.StatusBadRequest, goerror.CRUDApprovalIllegalTransition, nil)
		}
		previous := approval.Status
		hctx := &ApprovalHookContext{ID: id, User: user, Approval: &approval,
			PreviousStatus: previous, Modifications: payload.Modifications, Note: payload.Note}
		if err := s.runApprovalHook(pipeline.Hooks.BeforeRequestModification, hctx); err != nil {
			return err
		}
		approval.Status = "modification_requested"
		approval.CurrentModifications = payload.Modifications
		approval.UpdatedAt = time.Now().UTC()
		res := tx.Model(&ApprovalStatus{}).
			Where("id = ? AND status = ?", approval.ID, previous).
			Select("status", "current_modifications", "updated_at").
			Updates(&approval)
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected == 0 {
			return goerror.Keyed(http.StatusBadRequest, goerror.CRUDApprovalIllegalTransition, nil)
		}
		for _, item := range payload.Modifications {
			history := ApprovalModificationHistory{
				ApprovalID: approval.ID, Field: item.Field, CurrentValue: item.CurrentValue,
				CurrentValueHash: item.CurrentValueHash, WantedValue: item.WantedValue,
				Note: item.Note, CreatedAt: time.Now().UTC(),
			}
			if err := tx.Create(&history).Error; err != nil {
				return err
			}
		}
		hctx.Approval = &approval
		if err := s.runApprovalHook(pipeline.Hooks.AfterRequestModification, hctx); err != nil {
			return err
		}
		updated = &approval
		return nil
	})
	if err != nil {
		return nil, err
	}
	return updated, nil
}

func (s *Service[E, C, U]) ResubmitApproval(c *gin.Context, id any) (*ApprovalStatus, error) {
	pipeline := s.opts.ApprovalPipeline
	if pipeline == nil {
		return nil, goerror.Keyed(http.StatusNotFound, goerror.NotFound, nil)
	}
	return s.transitionApprovalWithCheck(
		c,
		id,
		[]string{"modification_requested"},
		"resubmitted",
		"resubmit",
		func(_ *gorm.DB, entity *E, approval *ApprovalStatus) error {
			if check := pipeline.ResubmitCheck; check != nil {
				if !s.resubmitSatisfied(check, approval, entity) {
					return goerror.Keyed(http.StatusBadRequest, goerror.CRUDApprovalResubmitNotSatisfied, nil)
				}
			}
			return nil
		},
		func(row *ApprovalStatus) {
			row.CurrentModifications = nil
		},
	)
}

func (s *Service[E, C, U]) resubmitSatisfied(check *ResubmitCheck, approval *ApprovalStatus, entity *E) bool {
	if check.CustomChecker != nil {
		satisfied := map[string]bool{}
		for _, item := range approval.CurrentModifications {
			satisfied[item.Field] = s.fieldChanged(item, entity)
		}
		return check.CustomChecker(ResubmitCheckContext{
			Modifications: approval.CurrentModifications, Satisfied: satisfied, Entity: entity,
		})
	}
	changed, unchanged := 0, 0
	for _, item := range approval.CurrentModifications {
		if ignored(item.Field, check.IgnoreFields) {
			continue
		}
		if s.fieldChanged(item, entity) {
			changed++
		} else {
			unchanged++
		}
	}
	if check.Mode == "any" {
		return changed > 0
	}
	return unchanged == 0
}

func (s *Service[E, C, U]) fieldChanged(item ApprovalModification, entity *E) bool {
	field := ownershipField(entity, item.Field)
	if !field.IsValid() || !field.CanInterface() {
		return false
	}
	current := hashValue(field.Interface())
	if item.CurrentValueHash != "" {
		return current != item.CurrentValueHash
	}
	return canonicalJSON(field.Interface()) != canonicalJSON(item.CurrentValue)
}

func ignored(field string, fields []string) bool {
	for _, name := range fields {
		if name == field {
			return true
		}
	}
	return false
}

// applyVisibleStatuses filters reads to records whose approval status is visible.
func (s *Service[E, C, U]) applyVisibleStatuses(db *gorm.DB) (*gorm.DB, error) {
	pipeline := s.opts.ApprovalPipeline
	if pipeline == nil || len(pipeline.VisibleStatuses) == 0 {
		return db, nil
	}
	// Push the visibility filter into the database as a subquery instead of loading
	// every approval row into memory. entity_id is stored as text (the stringified
	// primary key), so cast the entity PK to text to compare safely across integer
	// and text PK types.
	sub := s.db.Model(&ApprovalStatus{}).
		Select("entity_id").
		Where("entity = ? AND status IN ?", s.approvalEntityName(), pipeline.VisibleStatuses)
	return db.Where("CAST("+s.pkDBName+" AS TEXT) IN (?)", sub), nil
}
