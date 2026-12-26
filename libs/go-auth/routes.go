package goauth

import (
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
	goerror "github.com/nigussolomon/go-util/libs/go-error"
)

// RegisterRoutes wires the auth endpoints onto a gin router group.
// Mount it with r.Group("/auth") to get /auth/... paths. Each endpoint delegates
// to a named handler on *Service — those handlers carry the swag annotations that
// generate the OpenAPI document (see docs/PLAN-SWAGGER.md).
func RegisterRoutes(rg *gin.RouterGroup, s *Service) {
	jwt := s.JWTMiddleware()
	admin := func(permission string) []gin.HandlerFunc {
		return []gin.HandlerFunc{jwt, s.Require(permission)}
	}
	withAdmin := func(permission string, handler gin.HandlerFunc) []gin.HandlerFunc {
		return append(admin(permission), handler)
	}

	if s.opts.RateLimit != nil && s.opts.RateLimit.Enabled {
		rg.Use(s.rateLimitMiddleware("global", s.opts.RateLimit.Global))
	}
	if enabled(s, "register") {
		rg.POST("/register", s.rateLimitMiddleware("register", rateOr(s.opts.RateLimit, func() RateLimit { return s.opts.RateLimit.Register })), s.handleRegister)
	}
	if s.telegramEnabled() {
		rg.POST("/telegram/verify", s.handleTelegramVerify)
		rg.POST("/telegram/login", s.handleTelegramLogin)
		rg.POST("/telegram/link", jwt, s.handleTelegramLink)
	}
	if enabled(s, "login") {
		rg.POST("/login", s.rateLimitMiddleware("login", rateOr(s.opts.RateLimit, func() RateLimit { return s.opts.RateLimit.Login })), s.handleLogin)
	}
	if enabled(s, "refresh") {
		rg.POST("/refresh", s.rateLimitMiddleware("refresh", rateOr(s.opts.RateLimit, func() RateLimit { return s.opts.RateLimit.Refresh })), s.handleRefresh)
	}
	if enabled(s, "logout") {
		rg.POST("/logout", jwt, s.handleLogout)
		rg.POST("/logout-all", jwt, s.handleLogoutAll)
	}
	if enabled(s, "me") {
		rg.GET("/me", jwt, s.handleMe)
		rg.GET("/me/permissions", jwt, s.handleMePermissions)
		rg.GET("/me/sessions", jwt, s.handleListMySessions)
		rg.DELETE("/me/sessions/:sessionId", jwt, s.handleRevokeMySession)
	}
	if enabled(s, "update-password") {
		rg.POST("/update-password", jwt, s.handleUpdatePassword)
	}

	if s.opts.OTP != nil && s.opts.OTP.Enabled {
		rg.GET("/mfa", jwt, s.handleMFAStatus)
		rg.POST("/mfa/enable", jwt, s.handleEnableMFA)
		rg.POST("/mfa/disable", jwt, s.handleDisableMFA)
		if enabled(s, "otp/request") {
			rg.POST("/otp/request", s.rateLimitMiddleware("otp/request", rateOr(s.opts.RateLimit, func() RateLimit { return s.opts.RateLimit.OTPRequest })), s.handleRequestOTP)
		}
		if enabled(s, "otp/login") {
			rg.POST("/otp/login", s.rateLimitMiddleware("otp/login", rateOr(s.opts.RateLimit, func() RateLimit { return s.opts.RateLimit.OTPLogin })), s.handleOTPLogin)
		}
	}

	if s.googleEnabled() {
		rg.GET("/oauth/google", s.handleGoogleStart)
		rg.GET("/oauth/google/callback", s.handleGoogleCallback)
	}
	if s.impersonationEnabled() {
		rg.POST("/impersonate/stop", jwt, s.handleStopImpersonation)
		rg.GET("/impersonate/status", jwt, s.handleImpersonationStatus)
		rg.POST("/impersonate/:userId", jwt, s.handleStartImpersonation)
	}
	rg.GET("/oauth/connections", jwt, s.handleOAuthConnections)
	rg.DELETE("/oauth/connections/:provider", jwt, s.handleUnlinkOAuth)
	rg.GET("/config", s.handleAuthConfig)
	rg.GET("/security-questions", s.handleSecurityQuestions)
	rg.POST("/security-questions", jwt, s.handleSaveSecurityAnswers)
	rg.POST("/mfa/recover", s.rateLimitMiddleware("mfa/recover", rateOr(s.opts.RateLimit, func() RateLimit { return s.opts.RateLimit.MFARecover })), s.handleRecoverMFA)

	if s.opts.PasswordReset != nil && s.opts.PasswordReset.Enabled {
		if enabled(s, "password-reset/request") {
			rg.POST("/password-reset/request", s.rateLimitMiddleware("password-reset/request", rateOr(s.opts.RateLimit, func() RateLimit { return s.opts.RateLimit.PasswordResetRequest })), s.handleRequestPasswordReset)
		}
		if enabled(s, "password-reset/reset") {
			rg.POST("/password-reset/reset", s.rateLimitMiddleware("password-reset/reset", rateOr(s.opts.RateLimit, func() RateLimit { return s.opts.RateLimit.PasswordResetReset })), s.handleResetPassword)
		}
	}

	if s.opts.Verification != nil && s.opts.Verification.Enabled {
		if enabled(s, "verify") {
			rg.POST("/verify", s.rateLimitMiddleware("verify", rateOr(s.opts.RateLimit, func() RateLimit { return s.opts.RateLimit.Verify })), s.handleVerify)
		}
		if enabled(s, "verify/resend") {
			rg.POST("/verify/resend", s.rateLimitMiddleware("verify/resend", rateOr(s.opts.RateLimit, func() RateLimit { return s.opts.RateLimit.VerifyResend })), s.handleResendVerification)
		}
	}

	if s.opts.Onboarding != nil && s.opts.Onboarding.Enabled {
		if enabled(s, "onboarding/start") {
			rg.POST("/onboarding/start", withAdmin("onboarding.start", s.handleOnboardingStart)...)
		}
		if enabled(s, "onboarding/complete") {
			rg.POST("/onboarding/complete", withAdmin("onboarding.complete", s.handleOnboardingComplete)...)
		}
		if enabled(s, "onboarding/user") {
			rg.POST("/onboarding/user", s.OnboardingJWTMiddleware(), s.handleOnboardingUser)
		}
	}

	if enabled(s, "permissions") {
		rg.GET("/permissions", withAdmin("admin.access", s.handlePermissions)...)
	}

	if enabled(s, "roles") {
		userPerm := "admin.access"
		if s.opts.UserManagement != nil && s.opts.UserManagement.Permission != "" {
			userPerm = s.opts.UserManagement.Permission
		}
		rg.GET("/roles", jwt, s.requireAnyPermission(s.superAdminPermission(), userPerm), s.handleListRoles)
		group := rg.Group("/roles", admin(s.superAdminPermission())...)
		group.POST("", s.handleCreateRole)
		group.POST("/:roleId/permissions", s.handleAssignRolePermissions)
		group.DELETE("/:roleId/permissions", s.handleRemoveRolePermissions)
	}

	if enabled(s, "users") {
		permission := "admin.access"
		if s.opts.UserManagement != nil && s.opts.UserManagement.Permission != "" {
			permission = s.opts.UserManagement.Permission
		}
		group := rg.Group("/users", admin(permission)...)
		if s.opts.UserManagement != nil && s.opts.UserManagement.Enabled {
			group.GET("", s.handleListUsers)
			group.POST("", s.handleCreateUser)
			group.GET("/:userId", s.handleGetUser)
			group.PATCH("/:userId", s.handleUpdateUser)
			group.DELETE("/:userId", s.handleDeleteUser)
			group.POST("/:userId/activate", s.handleActivateUser)
			group.POST("/:userId/deactivate", s.handleDeactivateUser)
		}
		group.POST("/:userId/roles/:roleId", s.handleAssignUserRole)
		group.DELETE("/:userId/roles/:roleId", s.handleRemoveUserRole)
		group.GET("/:userId/roles", s.handleListUserRoles)
		group.GET("/:userId/sessions", s.handleListUserSessions)
		group.DELETE("/:userId/sessions/:sessionId", s.handleRevokeUserSession)
	}

	if s.opts.UserManagement != nil && s.opts.UserManagement.Enabled && enabled(s, "me") {
		permission := s.opts.UserManagement.ProfilePermission
		handlers := append([]gin.HandlerFunc{jwt}, s.Require(permission))
		handlers = append(handlers, s.handleUpdateMe)
		rg.PATCH("/me", handlers...)
	}

	if s.opts.APIKey != nil && s.opts.APIKey.Enabled {
		// API key management is admin-only: every route below requires
		// admin.access. There is no user-facing self-service key management.
		group := rg.Group("/api-keys", admin("admin.access")...)
		group.POST("", s.handleCreateAPIKey)
		group.GET("", s.handleListAPIKeys)
		group.DELETE("/:keyId", s.handleRevokeAPIKey)
		group.POST("/:keyId/rotate", s.handleRotateAPIKey)
		group.POST("/:keyId/roles/:roleId", s.handleAssignAPIKeyRole)
		group.DELETE("/:keyId/roles/:roleId", s.handleRemoveAPIKeyRole)
	}
}

// abortError reports the error to gin and aborts the chain.
func abortError(c *gin.Context, err error) {
	if err != nil {
		c.Error(err)
		c.Abort()
	}
}

// --- Authentication handlers -------------------------------------------------

// handleRegister godoc
// @Summary      Register a new user
// @Description  Creates a user account and returns JWT access/refresh tokens.
// @Tags         authentication
// @Accept       json
// @Produce      json
// @Param        payload body RegisterDTO true "Registration payload"
// @Success      201 {object} Tokens "Access and refresh tokens"
// @Failure      400 {object} goerror.AppError "Validation failed"
// @Failure      409 {object} goerror.AppError "Email already registered"
// @Failure      403 {object} goerror.AppError "Registration is disabled"
// @Router       /auth/register [post]
func (s *Service) isCookieBrowserRequest(c *gin.Context) bool {
	return s.opts.Cookies != nil && c.GetHeader("X-Portal-Id") != ""
}

func (s *Service) authTokenPayload(c *gin.Context, tokens Tokens) any {
	if s.isCookieBrowserRequest(c) {
		return map[string]any{"authenticated": true}
	}
	return tokens
}

func (s *Service) handleListMySessions(c *gin.Context) {
	user, err := userFromContext(c)
	if err != nil {
		abortError(c, err)
		return
	}
	sessions, err := s.ListUserSessions(fmt.Sprint(user.ID))
	if err != nil {
		abortError(c, err)
		return
	}
	respond(c, http.StatusOK, "Sessions fetched successfully", sessions)
}

func (s *Service) handleRevokeMySession(c *gin.Context) {
	user, err := userFromContext(c)
	if err != nil {
		abortError(c, err)
		return
	}
	if err := s.RevokeUserSession(fmt.Sprint(user.ID), c.Param("sessionId")); err != nil {
		abortError(c, err)
		return
	}
	respond(c, http.StatusOK, "Session revoked successfully", nil)
}

func (s *Service) handleRegister(c *gin.Context) {
	tokens, err := s.Register(c)
	if err != nil {
		s.emitAudit(c, "register", false)
		abortError(c, err)
		return
	}
	s.emitAudit(c, "register", true)
	s.setSessionCookies(c, tokens)
	respond(c, http.StatusCreated, "User registered successfully", s.authTokenPayload(c, tokens))
}

// handleLogin godoc
// @Summary      Login and obtain tokens
// @Description  Authenticates a user and returns JWT access/refresh tokens.
// @Tags         authentication
// @Accept       json
// @Produce      json
// @Param        payload body LoginDTO true "Login credentials"
// @Success      200 {object} Tokens "Access and refresh tokens"
// @Failure      400 {object} goerror.AppError "Validation failed"
// @Failure      401 {object} goerror.AppError "Invalid credentials"
// @Router       /auth/login [post]
func (s *Service) handleLogin(c *gin.Context) {
	tokens, err := s.Login(c)
	if errors.Is(err, ErrMFARequired) {
		s.emitAudit(c, "login.mfa", true)
		respond(c, http.StatusOK, "MFA verification required", map[string]any{"mfaRequired": true})
		return
	}
	if err != nil {
		s.emitAudit(c, "login", false)
		abortError(c, err)
		return
	}
	s.emitAudit(c, "login", true)
	s.setSessionCookies(c, tokens)
	respond(c, http.StatusOK, "Login successful", s.authTokenPayload(c, tokens))
}

// handleRefresh godoc
// @Summary      Refresh access token
// @Description  Exchanges a refresh token for a new access/refresh pair.
// @Tags         authentication
// @Accept       json
// @Produce      json
// @Param        payload body RefreshDTO true "Refresh token"
// @Success      200 {object} Tokens "New access and refresh tokens"
// @Failure      401 {object} goerror.AppError "Invalid or expired refresh token"
// @Router       /auth/refresh [post]
func (s *Service) handleRefresh(c *gin.Context) {
	tokens, err := s.Refresh(c)
	if err != nil {
		s.emitAudit(c, "refresh", false)
		abortError(c, err)
		return
	}
	s.emitAudit(c, "refresh", true)
	s.setSessionCookies(c, tokens)
	respond(c, http.StatusOK, "Token refreshed successfully", s.authTokenPayload(c, tokens))
}

// handleLogout godoc
// @Summary      Logout
// @Description  Invalidates the current user's refresh token.
// @Tags         authentication
// @Produce      json
// @Security     Bearer
// @Success      200 {object} map[string]any "Logout confirmed"
// @Failure      401 {object} goerror.AppError "Unauthorized"
// @Router       /auth/logout [post]
func (s *Service) handleLogout(c *gin.Context) {
	if err := s.Logout(c); err != nil {
		s.emitAudit(c, "logout", false)
		abortError(c, err)
		return
	}
	s.emitAudit(c, "logout", true)
	s.clearSessionCookies(c)
	respond(c, http.StatusOK, "Logged out successfully", nil)
}

// handleLogoutAll godoc
// @Summary      Logout from all sessions
// @Description  Revokes every session of the current user. In single-session mode
// @Description  this clears the stored nonces; in multi-session mode it revokes all
// @Description  session rows.
// @Tags         authentication
// @Produce      json
// @Security     Bearer
// @Success      200 {object} map[string]any "Logout confirmed"
// @Failure      401 {object} goerror.AppError "Unauthorized"
// @Router       /auth/logout-all [post]
func (s *Service) handleLogoutAll(c *gin.Context) {
	if err := s.LogoutAll(c); err != nil {
		s.emitAudit(c, "logout-all", false)
		abortError(c, err)
		return
	}
	s.emitAudit(c, "logout-all", true)
	s.clearSessionCookies(c)
	respond(c, http.StatusOK, "Logged out of all sessions successfully", nil)
}

// handleMe godoc
// @Summary      Get current user
// @Description  Returns the authenticated user's profile.
// @Tags         authentication
// @Produce      json
// @Security     Bearer
// @Success      200 {object} map[string]any "Current user profile"
// @Failure      401 {object} goerror.AppError "Unauthorized"
// @Router       /auth/me [get]
func (s *Service) handleMe(c *gin.Context) {
	user, err := s.Me(c)
	if err != nil {
		abortError(c, err)
		return
	}
	respond(c, http.StatusOK, "User fetched successfully", user)
}

// handleMePermissions godoc
// @Summary      Get current user permissions
// @Description  Returns the authenticated user's resolved permission set.
// @Tags         authentication
// @Produce      json
// @Security     Bearer
// @Success      200 {array} string "Permissions"
// @Failure      401 {object} goerror.AppError "Unauthorized"
// @Router       /auth/me/permissions [get]
func (s *Service) handleMePermissions(c *gin.Context) {
	user := CurrentUser(c)
	if user == nil {
		abortError(c, goerror.Keyed(http.StatusUnauthorized, goerror.AuthUnauthorized, nil))
		return
	}
	if user.Permissions != nil {
		respond(c, http.StatusOK, "Permissions fetched successfully", user.Permissions)
		return
	}
	respond(c, http.StatusOK, "Permissions fetched successfully", s.ResolvePermissions(user))
}

// handleUpdatePassword godoc
// @Summary      Update current user password
// @Description  Changes the authenticated user's password.
// @Tags         authentication
// @Accept       json
// @Produce      json
// @Security     Bearer
// @Param        payload body UpdatePasswordDTO true "Password change"
// @Success      200 {object} map[string]any "Password updated"
// @Failure      400 {object} goerror.AppError "Invalid payload"
// @Failure      401 {object} goerror.AppError "Unauthorized"
// @Router       /auth/update-password [post]
func (s *Service) handleUpdatePassword(c *gin.Context) {
	if err := s.ChangePassword(c); err != nil {
		s.emitAudit(c, "change-password", false)
		abortError(c, err)
		return
	}
	s.emitAudit(c, "change-password", true)
	respond(c, http.StatusOK, "Password updated successfully", nil)
}

// --- OTP handlers -----------------------------------------------------------

// handleRequestOTP godoc
// @Summary      Request an OTP login code
// @Description  Sends a one-time code to the user's identifier for OTP login.
// @Tags         authentication
// @Accept       json
// @Produce      json
// @Param        payload body OTPRequestDTO true "Identifier"
// @Success      200 {object} map[string]any "OTP request accepted"
// @Failure      400 {object} goerror.AppError "Validation failed"
// @Router       /auth/otp/request [post]
func (s *Service) handleRequestOTP(c *gin.Context) {
	if err := s.RequestOTP(c); err != nil {
		s.emitAudit(c, "otp-request", false)
		abortError(c, err)
		return
	}
	s.emitAudit(c, "otp-request", true)
	respond(c, http.StatusOK, "OTP sent successfully", nil)
}

// handleOTPLogin godoc
// @Summary      Login with OTP code
// @Description  Authenticates using an identifier and a one-time code.
// @Tags         authentication
// @Accept       json
// @Produce      json
// @Param        payload body OTPLoginDTO true "Identifier and OTP code"
// @Success      200 {object} Tokens "Access and refresh tokens"
// @Failure      400 {object} goerror.AppError "Validation failed"
// @Failure      401 {object} goerror.AppError "Invalid or expired code"
// @Router       /auth/otp/login [post]
func (s *Service) handleOTPLogin(c *gin.Context) {
	tokens, err := s.LoginWithOTP(c)
	if err != nil {
		s.emitAudit(c, "otp-login", false)
		abortError(c, err)
		return
	}
	s.emitAudit(c, "otp-login", true)
	s.setSessionCookies(c, tokens)
	respond(c, http.StatusOK, "Login successful", tokens)
}

// --- Password reset handlers -------------------------------------------------

// handleRequestPasswordReset godoc
// @Summary      Request a password reset
// @Description  Sends a password reset token to the account if it exists.
// @Tags         authentication
// @Accept       json
// @Produce      json
// @Param        payload body PasswordResetRequestDTO true "Identifier"
// @Success      200 {object} map[string]any "Reset request accepted"
// @Failure      400 {object} goerror.AppError "Validation failed"
// @Router       /auth/password-reset/request [post]
func (s *Service) handleRequestPasswordReset(c *gin.Context) {
	if err := s.RequestPasswordReset(c); err != nil {
		s.emitAudit(c, "password-reset-request", false)
		abortError(c, err)
		return
	}
	s.emitAudit(c, "password-reset-request", true)
	respond(c, http.StatusOK, "If the account exists, a reset token has been sent", nil)
}

// handleResetPassword godoc
// @Summary      Reset password
// @Description  Sets a new password using a valid reset token.
// @Tags         authentication
// @Accept       json
// @Produce      json
// @Param        payload body PasswordResetDTO true "Reset token and new password"
// @Success      200 {object} map[string]any "Password reset"
// @Failure      400 {object} goerror.AppError "Invalid or expired token"
// @Router       /auth/password-reset/reset [post]
func (s *Service) handleResetPassword(c *gin.Context) {
	if err := s.ResetPassword(c); err != nil {
		s.emitAudit(c, "password-reset", false)
		abortError(c, err)
		return
	}
	s.emitAudit(c, "password-reset", true)
	respond(c, http.StatusOK, "Password reset successfully", nil)
}

// --- Verification handlers ---------------------------------------------------

// handleVerify godoc
// @Summary      Verify account
// @Description  Verifies an account using the emailed OTP code.
// @Tags         authentication
// @Accept       json
// @Produce      json
// @Param        payload body VerificationVerifyDTO true "Identifier and code"
// @Success      200 {object} Tokens "Verified; tokens returned"
// @Failure      400 {object} goerror.AppError "Validation failed"
// @Failure      401 {object} goerror.AppError "Invalid or expired code"
// @Router       /auth/verify [post]
func (s *Service) handleVerify(c *gin.Context) {
	tokens, err := s.VerifyAccount(c)
	if err != nil {
		abortError(c, err)
		return
	}
	s.setSessionCookies(c, tokens)
	respond(c, http.StatusOK, "Account verified successfully", tokens)
}

// handleResendVerification godoc
// @Summary      Resend verification code
// @Description  Re-sends the account verification OTP code.
// @Tags         authentication
// @Accept       json
// @Produce      json
// @Param        payload body VerifyResendDTO true "Identifier"
// @Success      200 {object} map[string]any "Code sent"
// @Failure      400 {object} goerror.AppError "Validation failed"
// @Router       /auth/verify/resend [post]
func (s *Service) handleResendVerification(c *gin.Context) {
	if err := s.ResendVerification(c); err != nil {
		abortError(c, err)
		return
	}
	respond(c, http.StatusOK, "If the account exists, a code has been sent", nil)
}

// --- Onboarding handlers -----------------------------------------------------

// handleOnboardingStart godoc
// @Summary      Start assisted onboarding
// @Description  Agent-only: starts an onboarding attempt and sends an OTP.
// @Tags         onboarding
// @Accept       json
// @Produce      json
// @Security     Bearer
// @Param        payload body OnboardingStartDTO true "Identifier"
// @Success      200 {object} map[string]any "Onboarding attempt created"
// @Failure      401 {object} goerror.AppError "Unauthorized"
// @Failure      403 {object} goerror.AppError "Missing onboarding.start permission"
// @Failure      409 {object} goerror.AppError "Identifier already exists"
// @Router       /auth/onboarding/start [post]
func (s *Service) handleOnboardingStart(c *gin.Context) {
	if err := s.StartOnboarding(c); err != nil {
		abortError(c, err)
		return
	}
	respond(c, http.StatusOK, "Onboarding started", nil)
}

// handleOnboardingComplete godoc
// @Summary      Complete assisted onboarding
// @Description  Agent-only: verifies the OTP and issues an onboarding token.
// @Tags         onboarding
// @Accept       json
// @Produce      json
// @Security     Bearer
// @Param        payload body OnboardingCompleteDTO true "Identifier and code"
// @Success      200 {object} map[string]any "Onboarding token issued"
// @Failure      401 {object} goerror.AppError "Invalid or expired code"
// @Failure      403 {object} goerror.AppError "Missing onboarding.complete permission"
// @Router       /auth/onboarding/complete [post]
func (s *Service) handleOnboardingComplete(c *gin.Context) {
	token, err := s.CompleteOnboarding(c)
	if err != nil {
		abortError(c, err)
		return
	}
	respond(c, http.StatusOK, "Onboarding completed", map[string]any{"onboardingToken": token})
}

// handleOnboardingUser godoc
// @Summary      Create the onboarded user
// @Description  Creates the user using an onboarding token issued by an agent.
// @Tags         onboarding
// @Accept       json
// @Produce      json
// @Security     Bearer
// @Param        payload body OnboardingCreateUserDTO true "User details"
// @Success      201 {object} Tokens "Access and refresh tokens"
// @Failure      401 {object} goerror.AppError "Invalid or used onboarding token"
// @Router       /auth/onboarding/user [post]
func (s *Service) handleOnboardingUser(c *gin.Context) {
	tokens, err := s.CreateUserFromOnboarding(c)
	if err != nil {
		abortError(c, err)
		return
	}
	s.setSessionCookies(c, tokens)
	respond(c, http.StatusCreated, "User created successfully", tokens)
}

// handlePermissions godoc
// @Summary      List all permissions
// @Description  Returns every permission defined in the permission registry.
// @Tags         rbac
// @Produce      json
// @Security     Bearer
// @Success      200 {array} string "Permission names"
// @Failure      401 {object} goerror.AppError "Unauthorized"
// @Failure      403 {object} goerror.AppError "Missing admin.access permission"
// @Router       /auth/permissions [get]
func (s *Service) handlePermissions(c *gin.Context) {
	permissions := []string{}
	if s.opts.PermissionRegistry != nil {
		for _, resource := range s.opts.PermissionRegistry.Resources {
			for _, permission := range resource.Permissions {
				// Prefix with the resource so the catalog mirrors the
				// resource.permission strings used by BuildCRUDPermissions and RBAC.
				permissions = append(permissions, resource.Resource+"."+permission)
			}
		}
	}
	if q := strings.TrimSpace(c.Query("q")); q != "" {
		filtered := make([]string, 0, len(permissions))
		for _, permission := range permissions {
			if strings.Contains(strings.ToLower(permission), strings.ToLower(q)) {
				filtered = append(filtered, permission)
			}
		}
		permissions = filtered
	}
	if resource := strings.TrimSpace(c.Query("resource")); resource != "" {
		prefix := strings.ToLower(resource) + "."
		filtered := make([]string, 0, len(permissions))
		for _, permission := range permissions {
			if strings.HasPrefix(strings.ToLower(permission), prefix) {
				filtered = append(filtered, permission)
			}
		}
		permissions = filtered
	}
	respond(c, http.StatusOK, "Permissions fetched successfully", permissions)
}

// --- Role handlers -----------------------------------------------------------

// handleCreateRole godoc
// @Summary      Create a role
// @Description  Creates a role with an optional set of permissions.
// @Tags         rbac
// @Accept       json
// @Produce      json
// @Security     Bearer
// @Param        payload body CreateRoleDTO true "Role definition"
// @Success      201 {object} Role "Created role"
// @Failure      400 {object} goerror.AppError "Validation failed"
// @Failure      403 {object} goerror.AppError "Missing admin.access permission"
// @Router       /auth/roles [post]
func (s *Service) handleCreateRole(c *gin.Context) {
	rawDTO, _, err := bindDTO(c, nil, CreateRoleDTO{})
	if err != nil {
		abortError(c, err)
		return
	}
	dto := rawDTO.(*CreateRoleDTO)
	role, err := s.CreateRoleWithType(dto.Name, dto.Permissions, dto.Type, dto.Description)
	if err != nil {
		s.emitManagementAudit(c, "role.create", "role", "", false, nil)
		abortError(c, err)
		return
	}
	s.emitManagementAudit(c, "role.create", "role", auditEntityID(role), true, map[string]any{
		"roleName": role.Name, "permissionCount": len(role.Permissions),
	})
	respond(c, http.StatusCreated, "Role created successfully", role)
}

// handleListRoles godoc
// @Summary      List roles
// @Description  Returns all roles.
// @Tags         rbac
// @Produce      json
// @Security     Bearer
// @Success      200 {array} Role "Roles"
// @Failure      403 {object} goerror.AppError "Missing admin.access permission"
// @Router       /auth/roles [get]
func (s *Service) handleListRoles(c *gin.Context) {
	roles, err := s.GetAllRoles()
	if err != nil {
		abortError(c, err)
		return
	}
	actor := CurrentUser(c)
	isSuper := actor != nil && hasPermission(actor, s.superAdminPermission())
	filtered := make([]Role, 0, len(roles))
	for _, role := range roles {
		if !isSuper && NormalizeRoleType(role.Type) != RoleTypeUser {
			continue
		}
		if q := strings.TrimSpace(c.Query("q")); q != "" &&
			!strings.Contains(strings.ToLower(role.Name), strings.ToLower(q)) {
			continue
		}
		if kind := strings.TrimSpace(c.Query("type")); kind != "" &&
			NormalizeRoleType(role.Type) != NormalizeRoleType(kind) {
			continue
		}
		filtered = append(filtered, role)
	}
	respond(c, http.StatusOK, "Roles fetched successfully", filtered)
}

// handleAssignRolePermissions godoc
// @Summary      Assign role permissions
// @Description  Replaces a role's permissions with the provided set.
// @Tags         rbac
// @Accept       json
// @Produce      json
// @Security     Bearer
// @Param        roleId path string true "Role ID" example(2)
// @Param        payload body RolePermissionsDTO true "Permissions"
// @Success      200 {object} map[string]any "Permissions assigned"
// @Failure      400 {object} goerror.AppError "Validation failed"
// @Failure      403 {object} goerror.AppError "Missing admin.access permission"
// @Router       /auth/roles/{roleId}/permissions [post]
func (s *Service) handleAssignRolePermissions(c *gin.Context) {
	rawDTO, _, err := bindDTO(c, nil, RolePermissionsDTO{})
	if err != nil {
		abortError(c, err)
		return
	}
	dto := rawDTO.(*RolePermissionsDTO)
	if err := s.AssignPermissionsToRole(c.Param("roleId"), dto.Permissions); err != nil {
		s.emitManagementAudit(c, "role.permissions.assign", "role", c.Param("roleId"), false, nil)
		abortError(c, err)
		return
	}
	s.emitManagementAudit(c, "role.permissions.assign", "role", c.Param("roleId"), true,
		map[string]any{"permissionCount": len(dto.Permissions)})
	respond(c, http.StatusOK, "Permissions assigned successfully", nil)
}

// handleRemoveRolePermissions godoc
// @Summary      Remove role permissions
// @Description  Removes the provided permissions from a role.
// @Tags         rbac
// @Accept       json
// @Produce      json
// @Security     Bearer
// @Param        roleId path string true "Role ID" example(2)
// @Param        payload body RolePermissionsDTO true "Permissions"
// @Success      200 {object} map[string]any "Permissions removed"
// @Failure      403 {object} goerror.AppError "Missing admin.access permission"
// @Router       /auth/roles/{roleId}/permissions [delete]
func (s *Service) handleRemoveRolePermissions(c *gin.Context) {
	rawDTO, _, err := bindDTO(c, nil, RolePermissionsDTO{})
	if err != nil {
		abortError(c, err)
		return
	}
	dto := rawDTO.(*RolePermissionsDTO)
	if err := s.RemovePermissionsFromRole(c.Param("roleId"), dto.Permissions); err != nil {
		s.emitManagementAudit(c, "role.permissions.remove", "role", c.Param("roleId"), false, nil)
		abortError(c, err)
		return
	}
	s.emitManagementAudit(c, "role.permissions.remove", "role", c.Param("roleId"), true,
		map[string]any{"permissionCount": len(dto.Permissions)})
	respond(c, http.StatusOK, "Permissions removed successfully", nil)
}

// --- User management handlers -------------------------------------------------

// handleListUsers godoc
// @Summary      List users
// @Description  Returns a paginated user list (admin).
// @Tags         user-management
// @Produce      json
// @Security     Bearer
// @Success      200 {object} map[string]any "Paginated users"
// @Failure      403 {object} goerror.AppError "Missing required permission"
// @Router       /auth/users [get]
func (s *Service) handleListUsers(c *gin.Context) {
	result, err := s.ListUsers(c)
	if err != nil {
		abortError(c, err)
		return
	}
	respond(c, http.StatusOK, "Users fetched successfully", result)
}

// handleCreateUser godoc
// @Summary      Create a user
// @Description  Admin-created user account.
// @Tags         user-management
// @Accept       json
// @Produce      json
// @Security     Bearer
// @Param        payload body AdminUserDTO true "User payload"
// @Success      201 {object} map[string]any "Created user"
// @Failure      400 {object} goerror.AppError "Validation failed"
// @Failure      403 {object} goerror.AppError "Missing required permission"
// @Router       /auth/users [post]
func (s *Service) handleCreateUser(c *gin.Context) {
	user, err := s.CreateUser(c)
	if err != nil {
		s.emitManagementAudit(c, "user.create", "user", "", false, nil)
		abortError(c, err)
		return
	}
	s.emitManagementAudit(c, "user.create", "user", auditEntityID(user), true, nil)
	respond(c, http.StatusCreated, "User created successfully", user)
}

// handleGetUser godoc
// @Summary      Get a user
// @Tags         user-management
// @Produce      json
// @Security     Bearer
// @Param        userId path string true "User ID" example(1)
// @Success      200 {object} map[string]any "User"
// @Failure      403 {object} goerror.AppError "Missing required permission"
// @Failure      404 {object} goerror.AppError "User not found"
// @Router       /auth/users/{userId} [get]
func (s *Service) handleGetUser(c *gin.Context) {
	user, err := s.GetUser(c)
	if err != nil {
		abortError(c, err)
		return
	}
	respond(c, http.StatusOK, "User fetched successfully", user)
}

// handleUpdateUser godoc
// @Summary      Update a user
// @Tags         user-management
// @Accept       json
// @Produce      json
// @Security     Bearer
// @Param        userId path string true "User ID" example(1)
// @Param        payload body AdminUserDTO true "User payload"
// @Success      200 {object} map[string]any "Updated user"
// @Failure      403 {object} goerror.AppError "Missing required permission"
// @Failure      404 {object} goerror.AppError "User not found"
// @Router       /auth/users/{userId} [patch]
func (s *Service) handleUpdateUser(c *gin.Context) {
	user, err := s.UpdateUser(c)
	if err != nil {
		s.emitManagementAudit(c, "user.update", "user", c.Param("userId"), false, nil)
		abortError(c, err)
		return
	}
	s.emitManagementAudit(c, "user.update", "user", auditEntityID(user), true, nil)
	respond(c, http.StatusOK, "User updated successfully", user)
}

// handleDeleteUser godoc
// @Summary      Delete a user
// @Tags         user-management
// @Produce      json
// @Security     Bearer
// @Param        userId path string true "User ID" example(1)
// @Success      200 {object} map[string]any "User deleted"
// @Failure      403 {object} goerror.AppError "Missing required permission"
// @Failure      404 {object} goerror.AppError "User not found"
// @Router       /auth/users/{userId} [delete]
func (s *Service) handleDeleteUser(c *gin.Context) {
	if err := s.DeleteUser(c); err != nil {
		s.emitManagementAudit(c, "user.delete", "user", c.Param("userId"), false, nil)
		abortError(c, err)
		return
	}
	s.emitManagementAudit(c, "user.delete", "user", c.Param("userId"), true, nil)
	respond(c, http.StatusOK, "User deleted successfully", nil)
}

// handleActivateUser godoc
// @Summary      Activate a user
// @Tags         user-management
// @Produce      json
// @Security     Bearer
// @Param        userId path string true "User ID" example(1)
// @Success      200 {object} map[string]any "User activated"
// @Failure      403 {object} goerror.AppError "Missing required permission"
// @Router       /auth/users/{userId}/activate [post]
func (s *Service) handleActivateUser(c *gin.Context) {
	if err := s.setActive(c, true); err != nil {
		s.emitManagementAudit(c, "user.activate", "user", c.Param("userId"), false, nil)
		abortError(c, err)
		return
	}
	s.emitManagementAudit(c, "user.activate", "user", c.Param("userId"), true,
		map[string]any{"active": true})
	respond(c, http.StatusOK, "User activated successfully", nil)
}

// handleDeactivateUser godoc
// @Summary      Deactivate a user
// @Tags         user-management
// @Produce      json
// @Security     Bearer
// @Param        userId path string true "User ID" example(1)
// @Success      200 {object} map[string]any "User deactivated"
// @Failure      403 {object} goerror.AppError "Missing required permission"
// @Router       /auth/users/{userId}/deactivate [post]
func (s *Service) handleDeactivateUser(c *gin.Context) {
	if err := s.setActive(c, false); err != nil {
		s.emitManagementAudit(c, "user.deactivate", "user", c.Param("userId"), false, nil)
		abortError(c, err)
		return
	}
	s.emitManagementAudit(c, "user.deactivate", "user", c.Param("userId"), true,
		map[string]any{"active": false})
	respond(c, http.StatusOK, "User deactivated successfully", nil)
}

// handleAssignUserRole godoc
// @Summary      Assign a role to a user
// @Tags         user-management
// @Produce      json
// @Security     Bearer
// @Param        userId path string true "User ID" example(1)
// @Param        roleId path string true "Role ID" example(2)
// @Success      200 {object} map[string]any "Role assigned"
// @Failure      403 {object} goerror.AppError "Missing required permission"
// @Router       /auth/users/{userId}/roles/{roleId} [post]
func (s *Service) canMutateUserRole(c *gin.Context, targetUserID, roleID string) error {
	actor := CurrentUser(c)
	if actor == nil {
		return goerror.Keyed(http.StatusUnauthorized, goerror.AuthUnauthorized, nil)
	}
	if hasPermission(actor, s.superAdminPermission()) {
		return nil
	}
	if fmt.Sprint(actor.ID) == fmt.Sprint(targetUserID) {
		return goerror.Keyed(http.StatusForbidden, goerror.AuthPermissionDenied, nil)
	}
	privilegedRole, err := s.roleIsPrivileged(roleID)
	if err != nil {
		return goerror.Keyed(http.StatusBadRequest, goerror.AuthPermissionDenied, nil)
	}
	if privilegedRole {
		return goerror.Keyed(http.StatusForbidden, goerror.AuthPermissionDenied, nil)
	}
	targetSuper, err := s.userIsSuperAdmin(targetUserID)
	if err != nil {
		return err
	}
	if targetSuper {
		return goerror.Keyed(http.StatusForbidden, goerror.AuthPermissionDenied, nil)
	}
	return nil
}

func (s *Service) handleAssignUserRole(c *gin.Context) {
	userID, roleID := c.Param("userId"), c.Param("roleId")
	if err := s.canMutateUserRole(c, userID, roleID); err != nil {
		s.emitManagementAudit(c, "user.role.assign", "user", userID, false, nil)
		abortError(c, err)
		return
	}
	if err := s.AssignRoleToUser(userID, roleID); err != nil {
		s.emitManagementAudit(c, "user.role.assign", "user", userID, false, nil)
		abortError(c, err)
		return
	}
	s.emitManagementAudit(c, "user.role.assign", "user", userID, true,
		map[string]any{"roleId": roleID})
	respond(c, http.StatusOK, "Role assigned successfully", nil)
}

// handleRemoveUserRole godoc
// @Summary      Remove a role from a user
// @Tags         user-management
// @Produce      json
// @Security     Bearer
// @Param        userId path string true "User ID" example(1)
// @Param        roleId path string true "Role ID" example(2)
// @Success      200 {object} map[string]any "Role removed"
// @Failure      403 {object} goerror.AppError "Missing required permission"
// @Router       /auth/users/{userId}/roles/{roleId} [delete]
func (s *Service) handleRemoveUserRole(c *gin.Context) {
	userID, roleID := c.Param("userId"), c.Param("roleId")
	if err := s.canMutateUserRole(c, userID, roleID); err != nil {
		s.emitManagementAudit(c, "user.role.remove", "user", userID, false, nil)
		abortError(c, err)
		return
	}
	if err := s.RemoveRoleFromUser(userID, roleID); err != nil {
		s.emitManagementAudit(c, "user.role.remove", "user", userID, false, nil)
		abortError(c, err)
		return
	}
	s.emitManagementAudit(c, "user.role.remove", "user", userID, true,
		map[string]any{"roleId": roleID})
	respond(c, http.StatusOK, "Role removed successfully", nil)
}

// handleListUserRoles godoc
// @Summary      List a user's roles
// @Tags         user-management
// @Produce      json
// @Security     Bearer
// @Param        userId path string true "User ID" example(1)
// @Success      200 {array} Role "User roles"
// @Failure      403 {object} goerror.AppError "Missing required permission"
// @Router       /auth/users/{userId}/roles [get]
func (s *Service) handleListUserRoles(c *gin.Context) {
	roles, err := s.GetUserRoles(c.Param("userId"))
	if err != nil {
		abortError(c, err)
		return
	}
	respond(c, http.StatusOK, "Roles fetched successfully", roles)
}

// handleListUserSessions godoc
// @Summary      List a user's sessions
// @Description  Returns session metadata (never nonce hashes) for a user (admin).
// @Tags         user-management
// @Produce      json
// @Security     Bearer
// @Param        userId path string true "User ID" example(1)
// @Success      200 {array} SessionView "User sessions"
// @Failure      403 {object} goerror.AppError "Missing required permission"
// @Router       /auth/users/{userId}/sessions [get]
func (s *Service) handleListUserSessions(c *gin.Context) {
	sessions, err := s.ListUserSessions(c.Param("userId"))
	if err != nil {
		abortError(c, err)
		return
	}
	respond(c, http.StatusOK, "Sessions fetched successfully", sessions)
}

// handleRevokeUserSession godoc
// @Summary      Revoke a user's session
// @Description  Revokes one session of a user (admin).
// @Tags         user-management
// @Produce      json
// @Security     Bearer
// @Param        userId path string true "User ID" example(1)
// @Param        sessionId path string true "Session ID" example(3)
// @Success      200 {object} map[string]any "Session revoked"
// @Failure      403 {object} goerror.AppError "Missing required permission"
// @Failure      404 {object} goerror.AppError "Session not found"
// @Router       /auth/users/{userId}/sessions/{sessionId} [delete]
func (s *Service) handleRevokeUserSession(c *gin.Context) {
	if err := s.RevokeUserSession(c.Param("userId"), c.Param("sessionId")); err != nil {
		abortError(c, err)
		return
	}
	respond(c, http.StatusOK, "Session revoked successfully", nil)
}

// handleUpdateMe godoc
// @Summary      Update own profile
// @Description  Self-service profile update for the authenticated user.
// @Tags         user-management
// @Accept       json
// @Produce      json
// @Security     Bearer
// @Param        payload body AdminUserDTO true "Profile payload"
// @Success      200 {object} map[string]any "Updated profile"
// @Failure      401 {object} goerror.AppError "Unauthorized"
// @Router       /auth/me [patch]
func (s *Service) handleUpdateMe(c *gin.Context) {
	user, err := s.UpdateMe(c)
	if err != nil {
		abortError(c, err)
		return
	}
	respond(c, http.StatusOK, "Profile updated successfully", user)
}

// --- API key handlers --------------------------------------------------------

// handleCreateAPIKey godoc
// @Summary      Create an API key
// @Description  Admin-only. Creates a server-to-server API key (returns the secret once).
// @Tags         api-keys
// @Accept       json
// @Produce      json
// @Security     Bearer
// @Param        payload body CreateAPIKeyDTO true "API key definition"
// @Success      201 {object} APIKeyWithRaw "Created key (includes raw secret)"
// @Failure      400 {object} goerror.AppError "Validation failed"
// @Failure      403 {object} goerror.AppError "Missing admin.access permission"
// @Router       /auth/api-keys [post]
func (s *Service) handleCreateAPIKey(c *gin.Context) {
	key, err := s.CreateAPIKey(c)
	if err != nil {
		s.emitManagementAudit(c, "api-key.create", "api_key", "", false, nil)
		abortError(c, err)
		return
	}
	s.emitManagementAudit(c, "api-key.create", "api_key", fmt.Sprint(key.ID), true, nil)
	respond(c, http.StatusCreated, "API key created successfully", key)
}

// handleRotateAPIKey godoc
// @Summary      Rotate an API key secret
// @Description  Admin-only. Replaces the secret and returns the new one once.
// @Tags         api-keys
// @Produce      json
// @Security     Bearer
// @Param        keyId path string true "API key ID" example(1)
// @Success      200 {object} APIKeyWithRaw "Rotated key (includes the new raw secret)"
// @Failure      403 {object} goerror.AppError "Missing admin.access permission"
// @Failure      404 {object} goerror.AppError "Key not found"
// @Router       /auth/api-keys/{keyId}/rotate [post]
func (s *Service) handleRotateAPIKey(c *gin.Context) {
	user := CurrentUser(c)
	if user == nil {
		abortError(c, goerror.Keyed(http.StatusUnauthorized, goerror.AuthUnauthorized, nil))
		return
	}
	rotated, err := s.RotateAPIKey(user.ID, c.Param("keyId"))
	if err != nil {
		s.emitManagementAudit(c, "api-key.rotate", "api_key", c.Param("keyId"), false, nil)
		abortError(c, err)
		return
	}
	s.emitManagementAudit(c, "api-key.rotate", "api_key", c.Param("keyId"), true, nil)
	respond(c, http.StatusOK, "API key rotated", rotated)
}

// handleListAPIKeys godoc
// @Summary      List API keys
// @Description  Admin-only. Lists the current admin's API keys (secrets omitted).
// @Tags         api-keys
// @Produce      json
// @Security     Bearer
// @Success      200 {array} APIKey "API keys"
// @Failure      403 {object} goerror.AppError "Missing admin.access permission"
// @Router       /auth/api-keys [get]
func (s *Service) handleListAPIKeys(c *gin.Context) {
	user := CurrentUser(c)
	keys, err := s.ListAPIKeys(user.ID)
	if err != nil {
		abortError(c, err)
		return
	}
	respond(c, http.StatusOK, "API keys fetched successfully", keys)
}

// handleRevokeAPIKey godoc
// @Summary      Revoke an API key
// @Tags         api-keys
// @Produce      json
// @Security     Bearer
// @Param        keyId path string true "API key ID" example(1)
// @Success      200 {object} map[string]any "Key revoked"
// @Failure      403 {object} goerror.AppError "Missing admin.access permission"
// @Failure      404 {object} goerror.AppError "Key not found"
// @Router       /auth/api-keys/{keyId} [delete]
func (s *Service) handleRevokeAPIKey(c *gin.Context) {
	user := CurrentUser(c)
	if err := s.RevokeAPIKey(user.ID, c.Param("keyId")); err != nil {
		s.emitManagementAudit(c, "api-key.revoke", "api_key", c.Param("keyId"), false, nil)
		abortError(c, err)
		return
	}
	s.emitManagementAudit(c, "api-key.revoke", "api_key", c.Param("keyId"), true, nil)
	respond(c, http.StatusOK, "API key revoked successfully", nil)
}

// handleAssignAPIKeyRole godoc
// @Summary      Assign a role to an API key
// @Tags         api-keys
// @Produce      json
// @Security     Bearer
// @Param        keyId path string true "API key ID" example(1)
// @Param        roleId path string true "Role ID" example(2)
// @Success      200 {object} map[string]any "Role assigned"
// @Failure      403 {object} goerror.AppError "Missing admin.access permission"
// @Router       /auth/api-keys/{keyId}/roles/{roleId} [post]
func (s *Service) handleAssignAPIKeyRole(c *gin.Context) {
	if err := s.AssignRoleToAPIKey(c.Param("keyId"), c.Param("roleId")); err != nil {
		s.emitManagementAudit(c, "api-key.role.assign", "api_key", c.Param("keyId"), false, nil)
		abortError(c, err)
		return
	}
	s.emitManagementAudit(c, "api-key.role.assign", "api_key", c.Param("keyId"), true, nil)
	respond(c, http.StatusOK, "Role assigned successfully", nil)
}

// handleRemoveAPIKeyRole godoc
// @Summary      Remove a role from an API key
// @Tags         api-keys
// @Produce      json
// @Security     Bearer
// @Param        keyId path string true "API key ID" example(1)
// @Param        roleId path string true "Role ID" example(2)
// @Success      200 {object} map[string]any "Role removed"
// @Failure      403 {object} goerror.AppError "Missing admin.access permission"
// @Router       /auth/api-keys/{keyId}/roles/{roleId} [delete]
func (s *Service) handleRemoveAPIKeyRole(c *gin.Context) {
	if err := s.RemoveRoleFromAPIKey(c.Param("keyId"), c.Param("roleId")); err != nil {
		s.emitManagementAudit(c, "api-key.role.remove", "api_key", c.Param("keyId"), false, nil)
		abortError(c, err)
		return
	}
	s.emitManagementAudit(c, "api-key.role.remove", "api_key", c.Param("keyId"), true, nil)
	respond(c, http.StatusOK, "Role removed successfully", nil)
}

func enabled(s *Service, route string) bool {
	for _, disabled := range s.opts.DisabledRoutes {
		if disabled == route {
			return false
		}
	}
	return true
}

func rateOr(opts *RateLimitOptions, getter func() RateLimit) RateLimit {
	if opts == nil {
		return RateLimit{Limit: 0, TTLSeconds: 0}
	}
	return getter()
}

func passthrough(c *gin.Context) { c.Next() }
