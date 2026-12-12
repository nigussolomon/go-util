package app

import (
	"fmt"

	"golang.org/x/crypto/bcrypt"
	"gorm.io/gorm"

	goauth "github.com/nigussolomon/go-util/libs/go-auth"

	"github.com/nigussolomon/go-util-demo/internal/model"
)

// SeedResult exposes the seeded role ids for registration hooks.
type SeedResult struct {
	AdminRoleID uint
	UserRoleID  uint
}

// Seed is idempotent: it creates demo roles, an admin user, and role links.
func Seed(db *gorm.DB) (SeedResult, error) {
	adminPermissions := []string{
		"admin.access", "onboarding.start", "onboarding.complete",
		"posts.read", "posts.create", "posts.update", "posts.delete", "posts.audit",
		"posts.changeStatus", "posts.submit", "posts.approve", "posts.reject",
		"files.create", "files.read", "files.delete", "profile.edit",
		"admin.impersonate", "users.read", "users.write", "audit.read", "accessControl.read",
		"files.read", "files.write", "portal.business.access", "portal.support.access",
	}
	userPermissions := []string{
		"posts.read", "posts.create", "posts.update", "posts.delete", "posts.submit",
		"files.create", "files.read", "files.delete", "profile.edit",
		"users.read", "audit.read",
	}
	apiPermissions := []string{"files.create", "files.read", "posts.read"}

	adminRole := goauth.Role{Name: "admin", Description: "Full administrative access", Type: string(goauth.RoleTypeSystem)}
	if err := db.Where(goauth.Role{Name: "admin"}).FirstOrCreate(&adminRole).Error; err != nil {
		return SeedResult{}, err
	}
	// Save the full struct (not Attrs) so permissions converge on every boot even
	// when the role row already exists; this also honours the jsonb serializer.
	adminRole.Description = "Full administrative access"
	adminRole.Permissions = adminPermissions
	adminRole.Type = string(goauth.RoleTypeSystem)
	if err := db.Save(&adminRole).Error; err != nil {
		return SeedResult{}, err
	}
	userRole := goauth.Role{Name: "user", Description: "Regular workspace user", Type: string(goauth.RoleTypeUser)}
	if err := db.Where(goauth.Role{Name: "user"}).FirstOrCreate(&userRole).Error; err != nil {
		return SeedResult{}, err
	}
	userRole.Description = "Regular workspace user"
	userRole.Permissions = userPermissions
	userRole.Type = string(goauth.RoleTypeUser)
	if err := db.Save(&userRole).Error; err != nil {
		return SeedResult{}, err
	}
	apiRole := goauth.Role{Name: "api", Description: "Machine access for API keys", Type: string(goauth.RoleTypeAPI)}
	if err := db.Where(goauth.Role{Name: "api"}).FirstOrCreate(&apiRole).Error; err != nil {
		return SeedResult{}, err
	}
	apiRole.Description = "Machine access for API keys"
	apiRole.Permissions = apiPermissions
	apiRole.Type = string(goauth.RoleTypeAPI)
	if err := db.Save(&apiRole).Error; err != nil {
		return SeedResult{}, err
	}

	hash, err := bcrypt.GenerateFromPassword([]byte("password123"), bcrypt.DefaultCost)
	if err != nil {
		return SeedResult{}, err
	}
	admin := model.User{Email: "admin@example.com", Name: "Demo Admin"}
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

	return SeedResult{AdminRoleID: adminRole.ID, UserRoleID: userRole.ID}, nil
}
