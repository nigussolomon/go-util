package app

import (
	"fmt"

	"golang.org/x/crypto/bcrypt"
	"gorm.io/gorm"

	goauth "github.com/nigussolomon/go-util/libs/go-auth"

	"github.com/nigussolomon/go-util-demo/internal/config"
	"github.com/nigussolomon/go-util-demo/internal/model"
)

// SeedResult exposes the seeded role ids for registration hooks.
type SeedResult struct {
	AdminRoleID uint
	UserRoleID  uint
}

// Seed is idempotent: it always converges roles and permissions. The demo
// admin@example.com / password123 account is created ONLY when SEED_DEMO_DATA=true.
// Outside dev, set SEED_ADMIN_EMAIL and SEED_ADMIN_PASSWORD to bootstrap an
// initial admin account.
func Seed(cfg config.Config, db *gorm.DB) (SeedResult, error) {
	adminPermissions := []string{
		"admin.access", "onboarding.start", "onboarding.complete",
		"posts.read", "posts.create", "posts.update", "posts.delete", "posts.audit",
		"posts.changeStatus", "posts.submit", "posts.approve", "posts.reject",
		"files.create", "files.read", "files.delete",
		"profile.edit", "admin.impersonate", "users.manage", "audit.read", "accessControl.read",
		"notify.devices", "notify.push", "notify.email", "notify.history", "notify.mine",
	}
	adminPermissions = append(adminPermissions, GeneratedAdminPermissions()...)

	userPermissions := []string{
		"posts.read", "posts.create", "posts.update", "posts.delete", "posts.submit",
		"files.create", "files.read", "files.delete",
		"profile.edit",
		"notify.devices", "notify.push", "notify.history", "notify.mine",
	}
	userPermissions = append(userPermissions, GeneratedUserPermissions()...)

	apiPermissions := []string{
		"files.create", "files.read",
		"posts.read",
	}

	upsertRole := func(name, description string, roleType goauth.RoleType, permissions []string) (goauth.Role, error) {
		var role goauth.Role
		err := db.Where(goauth.Role{Name: name}).First(&role).Error
		if err == gorm.ErrRecordNotFound {
			role = goauth.Role{
				Name:        name,
				Description: description,
				Type:        string(roleType),
				Permissions: permissions,
			}
			return role, db.Create(&role).Error
		}
		if err != nil {
			return role, err
		}
		// Only overwrite existing role permissions when SEED_DEMO_DATA=true so
		// production runtime RBAC edits are preserved across restarts.
		if cfg.SeedDemoData {
			role.Description = description
			role.Permissions = permissions
			role.Type = string(roleType)
			return role, db.Save(&role).Error
		}
		return role, nil
	}

	adminRole, err := upsertRole("admin", "Full administrative access", goauth.RoleTypeSystem, adminPermissions)
	if err != nil {
		return SeedResult{}, err
	}
	userRole, err := upsertRole("user", "Regular workspace user", goauth.RoleTypeUser, userPermissions)
	if err != nil {
		return SeedResult{}, err
	}
	if _, err := upsertRole("api", "Machine access for API keys", goauth.RoleTypeAPI, apiPermissions); err != nil {
		return SeedResult{}, err
	}

	adminEmail := cfg.SeedAdminEmail
	adminPassword := cfg.SeedAdminPassword
	adminName := "Admin"
	if adminEmail == "" && cfg.SeedDemoData {
		adminEmail = "admin@example.com"
		adminPassword = "password123"
		adminName = "Demo Admin"
	}
	if adminEmail != "" && adminPassword != "" {
		hash, err := bcrypt.GenerateFromPassword([]byte(adminPassword), bcrypt.DefaultCost)
		if err != nil {
			return SeedResult{}, err
		}
		admin := model.User{Email: adminEmail, Name: adminName}
		if err := db.Where(model.User{Email: admin.Email}).
			Attrs(model.User{
				Password:   string(hash),
				UserFields: goauth.UserFields{IsActive: true, IsVerified: true},
			}).
			FirstOrCreate(&admin).Error; err != nil {
			return SeedResult{}, err
		}
		adminID := fmt.Sprint(admin.ID)
		if err := db.Where(goauth.UserRole{UserID: adminID, RoleID: adminRole.ID}).
			FirstOrCreate(&goauth.UserRole{UserID: adminID, RoleID: adminRole.ID}).Error; err != nil {
			return SeedResult{}, err
		}
	}

	return SeedResult{AdminRoleID: adminRole.ID, UserRoleID: userRole.ID}, nil
}
