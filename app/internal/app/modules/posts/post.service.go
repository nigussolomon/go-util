package posts

import (
	goauth "github.com/nigussolomon/go-util/libs/go-auth"
	gocrud "github.com/nigussolomon/go-util/libs/go-crud"
	"gorm.io/gorm"

	"github.com/nigussolomon/go-util-demo/internal/model"
)

// Service is the go-crud service for Post. Keeping the alias here means the
// controller and route files don't repeat the generic type arguments.
type Service = gocrud.Service[model.Post, CreatePostDTO, UpdatePostDTO]

// NewService wires the generic go-crud service for Post, including ownership,
// author relation, status pipeline, and approval pipeline.
func NewService(db *gorm.DB, auditSvc *gocrud.AuditService, requireCreateIdempotency bool) *Service {
	service := gocrud.New[model.Post, CreatePostDTO, UpdatePostDTO](db, gocrud.Options[model.Post]{
		AllowedFilters:             []string{"title", "authorId", "status"},
		AllowedSortFields:          []string{"createdAt", "title"},
		UserOwnershipField:         "authorId",
		EnforceOwnership:           true,
		OwnershipBypassPermissions: []string{"admin.access"},
		SuperAdminPermission:       "admin.access",
		// Resolve authorId against the user table on create/update. A nonexistent
		// author yields 404 CRUD_RELATION_NOT_FOUND even for ownership-bypass admins.
		Relations: []gocrud.RelationConfig{{Property: "Author", Repo: db.Model(&model.User{})}},
		StatusPipeline: &gocrud.StatusPipelineConfig{
			Field: "status", Initial: "draft",
			Transitions: []gocrud.Transition{
				{From: "draft", To: []string{"pending"}},
				{From: "pending", To: []string{"approved", "rejected"}, Permission: "posts.approve"},
				{From: "rejected", To: []string{"pending"}},
			},
		},
		ApprovalPipeline: &gocrud.ApprovalPipelineConfig{InitialStatus: "submitted"},
		AuditService:     auditSvc,
		Idempotency:      gocrud.IdempotencyOptions{Required: requireCreateIdempotency, Store: gocrud.GORMIdempotencyStore{}},
	})
	service.RegisterAuditHandler(gocrud.ConsoleHandler{})
	service.SetDisplayNames("post", "posts", "")
	return service
}

// BuildPermissions maps go-crud endpoint keys to permission strings.
func BuildPermissions(registry *goauth.PermissionRegistry) map[string]string {
	perms := goauth.BuildCRUDPermissions(registry, "posts", nil, true)
	out := make(map[string]string, len(perms))
	for endpoint, permission := range perms {
		out[endpoint] = permission
	}
	return out
}
