package goauth

import (
	"fmt"
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"
	goerror "github.com/nigussolomon/go-util/libs/go-error"
	"gorm.io/gorm"
)

// ResolvePermissions merges direct permissions on the user with the permissions
// of all assigned roles.
//
// Performance note: this performs one DB read of the user→role links (and a
// role lookup only when a link's Role was not preloaded). Callers that resolve
// permissions repeatedly within a single request should reuse the resolved slice
// rather than calling this in a hot loop — `validateAPIKey`, for example, stores
// the result on `AuthUser.Permissions` and the middleware reads it from there. A
// process-wide cache is intentionally not used so that permission changes take
// effect on the next request without a stale-permission window.
func (s *Service) ResolvePermissions(user *AuthUser) []string {
	if user == nil {
		return nil
	}
	links, err := s.loadUserRoleLinks(s.db, user.ID)
	if err != nil {
		links = nil
	}
	return s.resolvePermissionsWithLinks(user, links)
}

func (s *Service) resolvePermissionsWithLinks(user *AuthUser, links []UserRole) []string {
	if user == nil {
		return nil
	}
	seen := map[string]bool{}
	result := []string{}
	add := func(permissions []string) {
		for _, permission := range permissions {
			if permission != "" && !seen[permission] {
				seen[permission] = true
				result = append(result, permission)
			}
		}
	}

	add(user.Permissions)
	if user.Raw != nil {
		key := "permissions"
		if s.opts.RBAC != nil && s.opts.RBAC.DirectPermissionsKey != "" {
			key = s.opts.RBAC.DirectPermissionsKey
		}
		if resolved, ok := s.schema.resolve(key); ok {
			add(s.schema.stringSliceField(user.Raw, resolved))
		}
	}

	for _, link := range links {
		if link.Role != nil {
			add(link.Role.Permissions)
		} else {
			var role Role
			if err := s.db.First(&role, link.RoleID).Error; err == nil {
				add(role.Permissions)
			}
		}
	}
	return result
}

func (s *Service) loadUserRoleLinks(db *gorm.DB, userID any) ([]UserRole, error) {
	var links []UserRole
	if err := db.Preload("Role").Where("user_id = ?", fmt.Sprint(userID)).Find(&links).Error; err != nil {
		return nil, err
	}
	return links, nil
}

func (s *Service) superAdminPermission() string {
	if s.opts.RBAC != nil && s.opts.RBAC.SuperAdminPermission != "" {
		return s.opts.RBAC.SuperAdminPermission
	}
	return "admin.access"
}

func (s *Service) roleIsPrivileged(roleID any) (bool, error) {
	var role Role
	if err := s.db.First(&role, roleID).Error; err != nil {
		return false, err
	}
	if NormalizeRoleType(role.Type) == RoleTypeSystem {
		return true, nil
	}
	super := s.superAdminPermission()
	for _, p := range role.Permissions {
		if p == super {
			return true, nil
		}
	}
	return false, nil
}

func (s *Service) userIsSuperAdmin(userID any) (bool, error) {
	links, err := s.loadUserRoleLinks(s.db, userID)
	if err != nil {
		return false, err
	}
	super := s.superAdminPermission()
	for _, link := range links {
		if link.Role == nil {
			continue
		}
		if NormalizeRoleType(link.Role.Type) == RoleTypeSystem {
			return true, nil
		}
		for _, p := range link.Role.Permissions {
			if p == super {
				return true, nil
			}
		}
	}
	return false, nil
}

func (s *Service) CreateRole(name string, permissions []string) (*Role, error) {
	// Backwards compatibility: a role created with the super-admin permission is an
	// administrative role unless a type is supplied explicitly.
	roleType := RoleTypeUser
	super := s.superAdminPermission()
	for _, permission := range permissions {
		if permission == super {
			roleType = RoleTypeSystem
			break
		}
	}
	return s.CreateRoleWithType(name, permissions, string(roleType), "")
}

// CreateRoleWithType creates a role scoped to one of the three role types. Only
// system roles may carry admin.access, so a non-system role never grants access
// to the admin dashboard even if a caller supplies that permission.
func (s *Service) CreateRoleWithType(name string, permissions []string, roleType, description string) (*Role, error) {
	var existing Role
	if err := s.db.Where("name = ?", name).First(&existing).Error; err == nil {
		return nil, goerror.Keyed(http.StatusConflict, goerror.AuthRoleAlreadyExists, nil)
	}
	kind := NormalizeRoleType(roleType)
	super := s.superAdminPermission()
	scoped := make([]string, 0, len(permissions))
	for _, permission := range permissions {
		if permission == super && kind != RoleTypeSystem {
			continue
		}
		scoped = append(scoped, permission)
	}
	role := &Role{Name: name, Description: description, Permissions: scoped, Type: string(kind)}
	if err := s.db.Create(role).Error; err != nil {
		return nil, err
	}
	return role, nil
}

// roleOfType loads a role and verifies its type. A missing role or wrong type
// yields a permission-denied error without leaking which one failed.
func (s *Service) roleOfType(tx *gorm.DB, roleID any, expected RoleType) error {
	var role Role
	if err := tx.First(&role, roleID).Error; err != nil {
		return goerror.Keyed(http.StatusBadRequest, goerror.AuthPermissionDenied, nil)
	}
	if NormalizeRoleType(role.Type) != expected {
		return goerror.Keyed(http.StatusBadRequest, goerror.AuthPermissionDenied, nil)
	}
	return nil
}

// ValidateUserRole allows system (administrative) and user roles, but never
// api roles, which exist only for API keys.
func (s *Service) ValidateUserRole(roleID any) error {
	var role Role
	if err := s.db.First(&role, roleID).Error; err != nil {
		return goerror.Keyed(http.StatusBadRequest, goerror.AuthPermissionDenied, nil)
	}
	if NormalizeRoleType(role.Type) == RoleTypeAPI {
		return goerror.Keyed(http.StatusBadRequest, goerror.AuthPermissionDenied, nil)
	}
	return nil
}

// ValidateAPIKeyRole accepts only roles created specifically for API keys.
func (s *Service) ValidateAPIKeyRole(roleID any) error {
	return s.roleOfType(s.db, roleID, RoleTypeAPI)
}

func (s *Service) GetAllRoles() ([]Role, error) {
	var roles []Role
	err := s.db.Order("id ASC").Find(&roles).Error
	return roles, err
}

func (s *Service) AssignPermissionsToRole(roleID any, permissions []string) error {
	var role Role
	if err := s.db.First(&role, roleID).Error; err != nil {
		return err
	}
	merged := append([]string{}, role.Permissions...)
	super := s.superAdminPermission()
	canAdmin := NormalizeRoleType(role.Type) == RoleTypeSystem
	for _, permission := range permissions {
		if permission == super && !canAdmin {
			continue
		}
		found := false
		for _, existing := range merged {
			if existing == permission {
				found = true
			}
		}
		if !found {
			merged = append(merged, permission)
		}
	}
	// Save the full struct so GORM honours the `serializer:json` tag. A raw
	// single-column Update with a []string emits a Postgres record literal, which
	// is invalid for the jsonb column. Save is portable across GORM dialects.
	role.Permissions = merged
	return s.db.Save(&role).Error
}

func (s *Service) RemovePermissionsFromRole(roleID any, permissions []string) error {
	var role Role
	if err := s.db.First(&role, roleID).Error; err != nil {
		return err
	}
	removed := map[string]bool{}
	for _, permission := range permissions {
		removed[permission] = true
	}
	kept := []string{}
	for _, permission := range role.Permissions {
		if !removed[permission] {
			kept = append(kept, permission)
		}
	}
	role.Permissions = kept
	return s.db.Save(&role).Error
}

func (s *Service) AssignRoleToUser(userID, roleID any) error {
	if err := s.ValidateUserRole(roleID); err != nil {
		return err
	}
	link := UserRole{UserID: fmt.Sprint(userID), RoleID: uintID(roleID)}
	return s.db.Where("user_id = ? AND role_id = ?", link.UserID, link.RoleID).
		FirstOrCreate(&link).Error
}

// assignRoleToUserByIDOrName resolves a role by numeric id or by name and links it
// to the user. It backs RegisterHookContext.AssignRole so AfterRegister hooks can
// assign a role by name without reaching into internal APIs.
func (s *Service) assignRoleToUserByIDOrName(userID, roleIDOrName any) error {
	return s.assignRoleToUserByIDOrNameWithDB(s.db, userID, roleIDOrName)
}

func (s *Service) assignRoleToUserByIDOrNameWithDB(db *gorm.DB, userID, roleIDOrName any) error {
	name, ok := roleIDOrName.(string)
	if !ok {
		return assignRoleToUserWithDB(db, userID, roleIDOrName)
	}
	var role Role
	if id, err := strconv.ParseUint(name, 10, 64); err == nil {
		if err := db.Where("id = ?", id).First(&role).Error; err != nil {
			return err
		}
	} else {
		if err := db.Where("name = ?", name).First(&role).Error; err != nil {
			return err
		}
	}
	return assignRoleToUserWithDB(db, userID, role.ID)
}

// AssignRoleToUserWithDB links a role using the caller's transaction. Use it
// inside RegisterHooks, where the service connection is already held by the
// registration transaction.
func (s *Service) AssignRoleToUserWithDB(db *gorm.DB, userID, roleID any) error {
	return assignRoleToUserWithDB(db, userID, roleID)
}

func assignRoleToUserWithDB(db *gorm.DB, userID, roleID any) error {
	link := UserRole{UserID: fmt.Sprint(userID), RoleID: uintID(roleID)}
	return db.Where("user_id = ? AND role_id = ?", link.UserID, link.RoleID).
		FirstOrCreate(&link).Error
}

func (s *Service) RemoveRoleFromUser(userID, roleID any) error {
	return s.db.Where("user_id = ? AND role_id = ?", fmt.Sprint(userID), uintID(roleID)).
		Delete(&UserRole{}).Error
}

func (s *Service) GetUserRoles(userID any) ([]Role, error) {
	var links []UserRole
	if err := s.db.Where("user_id = ?", fmt.Sprint(userID)).Preload("Role").Find(&links).Error; err != nil {
		return nil, err
	}
	roles := []Role{}
	for _, link := range links {
		if link.Role != nil {
			roles = append(roles, *link.Role)
		}
	}
	return roles, nil
}

func uintID(value any) uint {
	switch typed := value.(type) {
	case uint:
		return typed
	case int:
		return uint(typed)
	case float64:
		return uint(typed)
	case string:
		var result uint
		fmt.Sscanf(typed, "%d", &result)
		return result
	}
	return 0
}

// BuildCRUDPermissions generates endpoint -> permission strings from a registry.
func BuildCRUDPermissions(registry *PermissionRegistry, resource string, endpointActions map[string]string, strict bool) map[string]string {
	defaults := map[string]string{
		"findAll": "read", "findOne": "read", "findMine": "read",
		"create": "create", "update": "update", "remove": "delete",
		"findAuditLogs": "audit", "changeStatus": "changeStatus",
		"getApproval": "read", "submitApproval": "submit",
		"approveApproval": "approve", "rejectApproval": "reject",
		"requestModification": "update", "resubmitApproval": "update",
	}
	declared := map[string]bool{}
	if registry != nil {
		for _, entry := range registry.Resources {
			if entry.Resource == resource {
				for _, permission := range entry.Permissions {
					declared[permission] = true
				}
			}
		}
	}

	result := map[string]string{}
	for endpoint, action := range defaults {
		if custom, ok := endpointActions[endpoint]; ok && custom != "" {
			action = custom
		}
		permission := resource + "." + action
		if strict && len(declared) > 0 && !declared[action] {
			panic(fmt.Sprintf("goauth: BuildCRUDPermissions (strict): action %q for endpoint %q of resource %q is not declared in the PermissionRegistry", action, endpoint, resource))
		}
		result[endpoint] = permission
	}
	return result
}

func hasPermission(user *AuthUser, permission string) bool {
	if user == nil {
		return false
	}
	for _, granted := range user.Permissions {
		if granted == permission {
			return true
		}
	}
	return false
}

func hasAll(required, resolved []string, requireAll bool) bool {
	if len(required) == 0 {
		return true
	}
	available := map[string]bool{}
	for _, permission := range resolved {
		available[permission] = true
	}
	if !requireAll {
		for _, permission := range required {
			if available[permission] {
				return true
			}
		}
		return false
	}
	for _, permission := range required {
		if !available[permission] {
			return false
		}
	}
	return true
}

// userRoleTypes returns the normalized role types assigned to a user.
func (s *Service) userRoleTypes(db *gorm.DB, user any) []RoleType {
	links, err := s.loadUserRoleLinks(db, s.schema.primaryKey(user))
	if err != nil {
		return nil
	}
	return roleTypesFromLinks(links)
}

func roleTypesFromLinks(links []UserRole) []RoleType {
	types := []RoleType{}
	for _, link := range links {
		if link.Role != nil {
			types = append(types, NormalizeRoleType(link.Role.Type))
		}
	}
	return types
}

// portalAllowed checks the portal header against the configured role rules.
func (s *Service) portalAllowed(c *gin.Context, user any) bool {
	opts := s.opts.PortalAccess
	if opts == nil || !opts.Enabled {
		return true
	}
	links, err := s.loadUserRoleLinks(s.dbWithContext(c), s.schema.primaryKey(user))
	if err != nil {
		links = nil
	}
	return s.portalAllowedWithLinks(c, links)
}

// portalAllowedWithLinks checks the portal header against already-loaded role links.
func (s *Service) portalAllowedWithLinks(c *gin.Context, links []UserRole) bool {
	opts := s.opts.PortalAccess
	if opts == nil || !opts.Enabled {
		return true
	}
	header := opts.Header
	if header == "" {
		header = "X-Portal-Id"
	}
	portal := ""
	if c != nil && c.Request != nil {
		portal = c.GetHeader(header)
	}
	if portal == "" {
		return true
	}
	allowed, ok := opts.Roles[portal]
	if !ok || len(allowed) == 0 {
		return true
	}
	for _, actual := range roleTypesFromLinks(links) {
		for _, expected := range allowed {
			if actual == expected {
				return true
			}
		}
	}
	return false
}

// portalRegistrationAllowed rejects registration for portals that never accept
// user-role sign-ins (for example the system-only admin portal) before any
// user row is created.
func (s *Service) portalRegistrationAllowed(c *gin.Context) bool {
	opts := s.opts.PortalAccess
	if opts == nil || !opts.Enabled {
		return true
	}
	header := opts.Header
	if header == "" {
		header = "X-Portal-Id"
	}
	portal := ""
	if c != nil && c.Request != nil {
		portal = c.GetHeader(header)
	}
	if portal == "" {
		return true
	}
	allowed, ok := opts.Roles[portal]
	if !ok || len(allowed) == 0 {
		return true
	}
	for _, role := range allowed {
		if role == RoleTypeUser {
			return true
		}
	}
	return false
}
