package goauth

import (
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"sort"
	"strings"

	"github.com/gin-gonic/gin"
	goerror "github.com/nigussolomon/go-util/libs/go-error"
)

const permissionsHashHeader = "X-Permissions-Hash"

func setPermissionsHashHeader(c *gin.Context, perms []string) {
	sorted := make([]string, len(perms))
	copy(sorted, perms)
	sort.Strings(sorted)
	sum := sha256.Sum256([]byte(strings.Join(sorted, "\x00")))
	c.Header(permissionsHashHeader, hex.EncodeToString(sum[:8]))
}

// AuthUser is the sanitized authenticated principal placed on gin.Context.
// The raw user row is kept in Raw but is never serialized.
type AuthUser struct {
	ID             any      `json:"id"`
	Identifier     string   `json:"identifier"`
	Permissions    []string `json:"permissions,omitempty"`
	SessionID      string   `json:"-"`
	Raw            any      `json:"-"`
	ImpersonatedBy string   `json:"-"`
	Portal         string   `json:"-"`
}

const currentUserKey = "goauth.user"

func SetCurrentUser(c *gin.Context, user *AuthUser) {
	c.Set(currentUserKey, user)
}

func CurrentUser(c *gin.Context) *AuthUser {
	value, exists := c.Get(currentUserKey)
	if !exists {
		return nil
	}
	user, ok := value.(*AuthUser)
	if !ok {
		return nil
	}
	return user
}

func userFromContext(c *gin.Context) (*AuthUser, error) {
	if user := CurrentUser(c); user != nil {
		return user, nil
	}
	return nil, goerror.Keyed(http.StatusUnauthorized, goerror.AuthUnauthorized, nil)
}

// JWTMiddleware validates the Bearer access token and sets the current user.
func (s *Service) JWTMiddleware() gin.HandlerFunc {
	return func(c *gin.Context) {
		if s.opts.APIKey != nil && s.opts.APIKey.Enabled {
			if apiKey := c.GetHeader(s.opts.APIKey.HeaderName); apiKey != "" {
				user, err := s.validateAPIKey(c, apiKey)
				if err != nil {
					c.Error(goerror.Keyed(http.StatusUnauthorized, goerror.AuthUnauthorized, nil))
					c.Abort()
					return
				}
				SetCurrentUser(c, user)
				c.Next()
				return
			}
		}

		raw := extractBearer(c)
		if raw == "" {
			raw = s.cookieToken(c, false)
		}
		if raw == "" {
			c.Error(goerror.Keyed(http.StatusUnauthorized, goerror.AuthUnauthorized, nil))
			c.Abort()
			return
		}
		if s.impersonationEnabled() {
			if impersonated, ok := s.impersonationAuth(raw); ok {
				if !s.allowImpersonated(c, impersonated) {
					return
				}
				SetCurrentUser(c, impersonated)
				c.Next()
				return
			}
		}
		claims, user, err := s.validateToken(raw, "access")
		if err != nil {
			c.Error(goerror.Keyed(http.StatusUnauthorized, goerror.AuthUnauthorized, nil))
			c.Abort()
			return
		}
		authUser := &AuthUser{
			ID:         convertID(s.schema, claims.UserID),
			Identifier: s.schema.stringField(user, s.identifierGoName),
			SessionID:  claims.Sid,
			Raw:        user,
		}
		links, err := s.loadUserRoleLinks(s.dbWithContext(c), authUser.ID)
		if err != nil {
			c.Error(goerror.Keyed(http.StatusServiceUnavailable, goerror.InternalError, nil))
			c.Abort()
			return
		}
		if !s.portalAllowedWithLinks(c, links) {
			c.Error(goerror.Keyed(http.StatusForbidden, goerror.AuthPermissionDenied, nil))
			c.Abort()
			return
		}
		authUser.Permissions = s.resolvePermissionsWithLinks(authUser, links)
		setPermissionsHashHeader(c, authUser.Permissions)
		SetCurrentUser(c, authUser)
		c.Next()
	}
}

// Require implements gocrud.Authorizer with RBAC, custom evaluators, and the
// super-admin bypass.
func (s *Service) Require(permission string) gin.HandlerFunc {
	return func(c *gin.Context) {
		user := CurrentUser(c)
		if user == nil {
			c.Error(goerror.Keyed(http.StatusUnauthorized, goerror.AuthUnauthorized, nil))
			c.Abort()
			return
		}
		if !s.allowImpersonated(c, user) {
			return
		}
		if s.opts.RBAC != nil {
			if s.opts.RBAC.SuperAdminPermission != "" && hasPermission(user, s.opts.RBAC.SuperAdminPermission) {
				c.Next()
				return
			}
			if s.opts.RBAC.PermissionEvaluator != nil {
				allowed, err := s.opts.RBAC.PermissionEvaluator(PermissionEvaluationContext{
					User: user, RequiredPermissions: []string{permission},
					ResolvedPermissions: user.Permissions,
				})
				if err == nil && allowed {
					c.Next()
					return
				}
			}
		}
		requireAll := s.requireAllPermissions()
		if hasAll([]string{permission}, user.Permissions, requireAll) {
			c.Next()
			return
		}
		c.Error(goerror.Keyed(http.StatusForbidden, goerror.AuthPermissionDenied, nil))
		c.Abort()
	}
}

// requireAllPermissions reports whether all required permissions must match.
// Defaults to true (per spec) when RBAC is unset or the option is nil.
func (s *Service) requireAllPermissions() bool {
	if s.opts.RBAC == nil || s.opts.RBAC.RequireAllPermissions == nil {
		return true
	}
	return *s.opts.RBAC.RequireAllPermissions
}

// PermissionsMiddleware guards a route with one or more required permissions,
// honoring RequireAllPermissions, the PermissionEvaluator hook, and the super-admin
// bypass. It is the multi-permission counterpart of Require.
func (s *Service) PermissionsMiddleware(perms ...string) gin.HandlerFunc {
	return func(c *gin.Context) {
		user := CurrentUser(c)
		if user == nil {
			c.Error(goerror.Keyed(http.StatusUnauthorized, goerror.AuthUnauthorized, nil))
			c.Abort()
			return
		}
		if !s.allowImpersonated(c, user) {
			return
		}
		if s.opts.RBAC != nil {
			if s.opts.RBAC.SuperAdminPermission != "" && hasPermission(user, s.opts.RBAC.SuperAdminPermission) {
				c.Next()
				return
			}
			if s.opts.RBAC.PermissionEvaluator != nil {
				allowed, err := s.opts.RBAC.PermissionEvaluator(PermissionEvaluationContext{
					User:                user,
					RequiredPermissions: perms,
					ResolvedPermissions: user.Permissions,
				})
				if err == nil && allowed {
					c.Next()
					return
				}
			}
		}
		if hasAll(perms, user.Permissions, s.requireAllPermissions()) {
			c.Next()
			return
		}
		c.Error(goerror.Keyed(http.StatusForbidden, goerror.AuthPermissionDenied, nil))
		c.Abort()
	}
}

// requireAnyPermission allows access when the authenticated user holds at least
// one of the supplied permissions (or the super-admin permission).
func (s *Service) requireAnyPermission(perms ...string) gin.HandlerFunc {
	return func(c *gin.Context) {
		user := CurrentUser(c)
		if user == nil {
			c.Error(goerror.Keyed(http.StatusUnauthorized, goerror.AuthUnauthorized, nil))
			c.Abort()
			return
		}
		if !s.allowImpersonated(c, user) {
			return
		}
		super := s.superAdminPermission()
		if super != "" && hasPermission(user, super) {
			c.Next()
			return
		}
		for _, perm := range perms {
			if perm != "" && hasPermission(user, perm) {
				c.Next()
				return
			}
		}
		c.Error(goerror.Keyed(http.StatusForbidden, goerror.AuthPermissionDenied, nil))
		c.Abort()
	}
}

func extractBearer(c *gin.Context) string {
	header := c.GetHeader("Authorization")
	if len(header) >= 7 && strings.EqualFold(header[:7], "Bearer ") {
		return strings.TrimSpace(header[7:])
	}
	return ""
}
