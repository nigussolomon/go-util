package goauth

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"reflect"
	"time"

	"github.com/gin-gonic/gin"
	goerror "github.com/nigussolomon/go-util/libs/go-error"
	"gorm.io/gorm"
)

const minSecretBytes = 32

// Service provides authentication operations for one consumer user model.
type Service struct {
	db                *gorm.DB
	opts              Options
	schema            *userSchema
	identifierGoName  string
	identifierGoNames []string
	passkeyGoName     string
	refreshGoName     string
	accessGoName      string
	limiter           *rateLimiter
}

// New validates configuration and builds the auth service.
func New(opts Options) (*Service, error) {
	if opts.DB == nil {
		return nil, errors.New("goauth: DB is required")
	}
	if opts.JWTSecret == "" {
		return nil, errors.New("goauth: JWTSecret is required")
	}
	if len(opts.JWTSecret) < minSecretBytes {
		return nil, fmt.Errorf("goauth: JWTSecret must be at least %d bytes", minSecretBytes)
	}
	if opts.RefreshTokenSecret != "" && len(opts.RefreshTokenSecret) < minSecretBytes {
		return nil, fmt.Errorf("goauth: RefreshTokenSecret must be at least %d bytes", minSecretBytes)
	}
	if opts.TrustedClientIPHops < 0 {
		return nil, errors.New("goauth: TrustedClientIPHops must not be negative")
	}
	if opts.IdentifierField == "" {
		opts.IdentifierField = "email"
	}
	if opts.PasskeyField == "" {
		opts.PasskeyField = "password"
	}
	if opts.ExpiresIn == 0 {
		opts.ExpiresIn = time.Hour
	}
	if opts.RefreshTokenExpiresIn == 0 {
		opts.RefreshTokenExpiresIn = 7 * 24 * time.Hour
	}
	if opts.RefreshTokenSecret == "" {
		opts.RefreshTokenSecret = opts.JWTSecret
	}
	if opts.RefreshTokenField == "" {
		opts.RefreshTokenField = "refresh_token"
	}
	if opts.AccessTokenField == "" {
		opts.AccessTokenField = "access_token"
	}
	if opts.RefreshTokenHeaderName == "" {
		opts.RefreshTokenHeaderName = "x-refresh-token"
	}
	if opts.RateLimit != nil {
		switch opts.RateLimit.OnStoreError {
		case "", StoreErrorOpen, StoreErrorClosed:
		default:
			return nil, fmt.Errorf("goauth: invalid RateLimit.OnStoreError %q", opts.RateLimit.OnStoreError)
		}
		// A typed nil assigned to an interface is non-nil, so the store would
		// be used and panic on its first call. Reject it at construction.
		if opts.RateLimit.Store != nil {
			value := reflect.ValueOf(opts.RateLimit.Store)
			switch value.Kind() {
			case reflect.Chan, reflect.Func, reflect.Interface, reflect.Map, reflect.Pointer, reflect.Slice:
				if value.IsNil() {
					return nil, errors.New("goauth: RateLimit.Store must not be a nil value")
				}
			}
		}
		for operation := range opts.RateLimit.PrincipalLimits {
			switch operation {
			case PrincipalLogin, PrincipalOTPLogin, PrincipalPasswordReset, PrincipalMFARecover:
			default:
				return nil, fmt.Errorf("goauth: unknown PrincipalLimits operation %q", operation)
			}
		}
	}
	if err := applyDefaults(&opts); err != nil {
		return nil, err
	}

	schema, err := newUserSchema(opts.DB, opts.UserEntity)
	if err != nil {
		return nil, err
	}

	service := &Service{db: opts.DB, opts: opts, schema: schema, limiter: newRateLimiter()}
	service.identifierGoName = schema.mustResolve(opts.IdentifierField, "email")
	service.identifierGoNames = []string{service.identifierGoName}
	if len(opts.IdentifierFields) > 0 {
		service.identifierGoNames = nil
		for _, field := range opts.IdentifierFields {
			if resolved, ok := schema.resolve(field); ok {
				service.identifierGoNames = append(service.identifierGoNames, resolved)
			}
		}
		if len(service.identifierGoNames) == 0 {
			service.identifierGoNames = []string{service.identifierGoName}
		}
	}
	service.passkeyGoName = schema.mustResolve(opts.PasskeyField, "password")
	service.refreshGoName = schema.mustResolve(opts.RefreshTokenField, "refresh_token")
	service.accessGoName = schema.mustResolve(opts.AccessTokenField, "access_token")
	return service, nil
}

func (s *Service) logger() *slog.Logger {
	if s.opts.Logger != nil {
		return s.opts.Logger
	}
	return slog.Default()
}

func (s *Service) dbWithContext(c *gin.Context) *gorm.DB {
	if c != nil && c.Request != nil {
		return s.db.WithContext(c.Request.Context())
	}
	return s.db.WithContext(context.Background())
}

func (s *Service) findByIdentifier(identifier string) (any, error) {
	return s.findByIdentifierWithDB(s.db, identifier)
}

func (s *Service) findByIdentifierWithDB(db *gorm.DB, identifier string) (any, error) {
	for _, field := range s.identifierGoNames {
		user := s.schema.newUser()
		column := s.schema.column(field)
		err := db.Where(column+" = ?", identifier).First(user).Error
		if err == nil {
			return user, nil
		}
		if !errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, err
		}
	}
	return nil, gorm.ErrRecordNotFound
}

func (s *Service) userByID(id any) (any, error) {
	user := s.schema.newUser()
	if err := s.db.Where(s.schema.pkDBName+" = ?", id).First(user).Error; err != nil {
		return nil, err
	}
	return user, nil
}

func invalidCredentials() error {
	return goerror.Keyed(http.StatusUnauthorized, goerror.AuthInvalidCredentials, nil)
}

// Register creates a user and issues tokens.
func (s *Service) Register(c *gin.Context) (Tokens, error) {
	dto, body, err := bindDTO(c, s.opts.RegisterDTO, RegisterDTO{})
	if err != nil {
		return Tokens{}, err
	}
	if !s.portalRegistrationAllowed(c) {
		return Tokens{}, goerror.Keyed(http.StatusForbidden, goerror.AuthPermissionDenied, nil)
	}
	identifier := dtoString(dto, "Email", "Identifier", "Username")
	password := dtoString(dto, "Password", "Passkey")
	if identifier == "" || password == "" {
		return Tokens{}, goerror.Keyed(http.StatusBadRequest, goerror.ValidationFailed, nil)
	}
	var telegramIdentity *TelegramIdentity
	if linkToken := dtoString(dto, "TelegramLinkToken"); linkToken != "" {
		var err error
		telegramIdentity, err = s.verifyTelegramLinkToken(linkToken)
		if err != nil {
			return Tokens{}, goerror.Keyed(http.StatusUnauthorized, goerror.AuthUnauthorized, nil)
		}
	}
	db := s.dbWithContext(c)
	if _, err := s.findByIdentifierWithDB(db, identifier); err == nil {
		return Tokens{}, goerror.Keyed(http.StatusConflict, goerror.AuthUserAlreadyExists, nil)
	} else if !errors.Is(err, gorm.ErrRecordNotFound) {
		return Tokens{}, err
	}

	user := s.schema.newUser()
	hash, err := hashPassword(password)
	if err != nil {
		return Tokens{}, err
	}

	err = db.Transaction(func(tx *gorm.DB) error {
		hookContext := &RegisterHookContext{Payload: dtoMap(body), DB: tx}
		hookContext.AssignRole = func(roleIDOrName string) error {
			return s.assignRoleToUserByIDOrNameWithDB(tx, s.schema.primaryKey(user), roleIDOrName)
		}
		if s.opts.RegisterHooks.BeforeRegister != nil {
			if err := s.opts.RegisterHooks.BeforeRegister(hookContext); err != nil {
				return err
			}
		}
		// Always copy safe profile fields (name, phone, ...) from the payload.
		s.applyPayload(user, hookContext.Payload)

		if err := s.schema.setString(user, s.identifierGoName, identifier); err != nil {
			return err
		}
		if err := s.schema.setString(user, s.passkeyGoName, hash); err != nil {
			return err
		}
		// Set active BEFORE Create so multi-session mode (which does not re-save the
		// user row during token issuance) persists is_active = true immediately.
		s.setUserActive(user, true)

		if err := tx.Create(user).Error; err != nil {
			return err
		}
		if telegramIdentity != nil {
			var existing TelegramAccount
			err := tx.Where("bot_id = ? AND telegram_user_id = ? AND revoked_at IS NULL", telegramIdentity.BotID, telegramIdentity.TelegramUserID).First(&existing).Error
			if err == nil {
				return goerror.Keyed(http.StatusConflict, goerror.DBDuplicateEntry, nil)
			}
			if !errors.Is(err, gorm.ErrRecordNotFound) {
				return err
			}
			account := TelegramAccount{
				UserID:         fmt.Sprint(s.schema.primaryKey(user)),
				BotID:          telegramIdentity.BotID,
				TelegramUserID: telegramIdentity.TelegramUserID,
				Username:       telegramIdentity.Username,
				FirstName:      telegramIdentity.FirstName,
				LastName:       telegramIdentity.LastName,
				AuthDate:       telegramIdentity.AuthDate,
				LinkedAt:       time.Now().UTC(),
			}
			if err := tx.Create(&account).Error; err != nil {
				return err
			}
		}
		s.setAuditUser(c, user)

		if s.opts.RegisterHooks.AfterRegister != nil {
			hookContext.Entity = user
			hookContext.UserID = s.schema.primaryKey(user)
			if err := s.opts.RegisterHooks.AfterRegister(hookContext); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return Tokens{}, err
	}

	if !s.portalAllowed(c, user) {
		return Tokens{}, goerror.Keyed(http.StatusForbidden, goerror.AuthPermissionDenied, nil)
	}
	if s.opts.Verification != nil && s.opts.Verification.Enabled {
		verifiedField, _, _, _, _, _, _ := s.verificationFields()
		_ = s.schema.setBool(user, verifiedField, false)
		if err := s.db.Save(user).Error; err != nil {
			return Tokens{}, err
		}
		if err := s.sendVerificationCode(user, identifier); err != nil {
			return Tokens{}, err
		}
		return Tokens{}, nil
	}
	return s.issueTokens(user)
}

// isNilValue reports whether value is nil, including typed-nil pointers, maps,
// slices, interfaces, channels and funcs, so JSON null and hook-injected nil
// pointers are both skipped rather than stringified to "<nil>".
func isNilValue(value any) bool {
	if value == nil {
		return true
	}
	v := reflect.ValueOf(value)
	switch v.Kind() {
	case reflect.Ptr, reflect.Map, reflect.Slice, reflect.Interface, reflect.Chan, reflect.Func:
		return v.IsNil()
	}
	return false
}

// applyPayload copies safe string fields from a hook-mutated payload onto the user,
// skipping all sensitive/protected columns.
func (s *Service) applyPayload(user any, payload map[string]any) {
	sensitive := s.sensitiveFields()
	for key, value := range payload {
		if isNilValue(value) {
			continue
		}
		fieldName, ok := s.schema.resolve(key)
		if !ok || sensitive[fieldName] {
			continue
		}
		field := s.schema.field(user, fieldName)
		if !field.IsValid() || !field.CanSet() {
			continue
		}
		if field.Kind() == reflect.Ptr {
			if field.IsNil() {
				field.Set(reflect.New(field.Type().Elem()))
			}
			field = field.Elem()
		}
		if field.Kind() == reflect.String {
			field.SetString(fmt.Sprint(value))
		}
	}
}

// Login verifies credentials and issues a fresh token pair.
func (s *Service) Login(c *gin.Context) (Tokens, error) {
	dto, _, err := bindDTO(c, s.opts.LoginDTO, LoginDTO{})
	if err != nil {
		return Tokens{}, err
	}
	identifier := dtoString(dto, "Email", "Identifier", "Username")
	password := dtoString(dto, "Password", "Passkey")
	if identifier == "" || password == "" {
		return Tokens{}, invalidCredentials()
	}
	if !s.allowPrincipal(c, PrincipalLogin, identifier) {
		return Tokens{}, invalidCredentials()
	}

	user, err := s.findByIdentifier(identifier)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			// Burn a bcrypt comparison so an unknown identifier is indistinguishable
			// by timing from a wrong password (anti user-enumeration).
			equalizeLoginTiming(password)
			return Tokens{}, invalidCredentials()
		}
		return Tokens{}, err
	}
	if !s.isVerified(user) {
		equalizeLoginTiming(password)
		return Tokens{}, invalidCredentials()
	}
	if !s.isActive(user) {
		equalizeLoginTiming(password)
		return Tokens{}, invalidCredentials()
	}
	if s.opts.LoginAttempts != nil && s.opts.LoginAttempts.Enabled {
		attemptsField := s.schema.mustResolve(s.opts.LoginAttempts.AttemptsField, "login_attempts")
		lockField := s.schema.mustResolve(s.opts.LoginAttempts.LockUntilField, "login_locked_until")
		attemptsCol := s.schema.column(attemptsField)
		lockCol := s.schema.column(lockField)
		now := time.Now().UTC()
		if lock := s.schema.timeField(user, lockField); lock != nil && now.Before(*lock) {
			equalizeLoginTiming(password)
			return Tokens{}, invalidCredentials()
		}
		if !checkPassword(s.schema.stringField(user, s.passkeyGoName), password) {
			nextAttempts := s.schema.intField(user, attemptsField) + 1
			updates := map[string]any{
				attemptsCol: gorm.Expr(attemptsCol + " + 1"),
			}
			if nextAttempts >= int64(s.opts.LoginAttempts.MaxAttempts) {
				locked := now.Add(time.Duration(s.opts.LoginAttempts.LockSeconds) * time.Second)
				updates[lockCol] = &locked
			}
			if err := s.dbWithContext(c).Model(s.schema.newUser()).
				Where(s.schema.pkDBName+" = ?", s.schema.primaryKey(user)).
				Updates(updates).Error; err != nil {
				s.logger().ErrorContext(c.Request.Context(), "goauth: failed to update login attempts", "error", err)
			}
			return Tokens{}, invalidCredentials()
		}
		_ = s.schema.setInt(user, attemptsField, 0)
		_ = s.schema.setTime(user, lockField, nil)
		if s.multiSession() {
			if err := s.dbWithContext(c).Model(s.schema.newUser()).
				Where(s.schema.pkDBName+" = ?", s.schema.primaryKey(user)).
				Updates(map[string]any{attemptsCol: 0, lockCol: nil}).Error; err != nil {
				return Tokens{}, err
			}
		}
	} else if !checkPassword(s.schema.stringField(user, s.passkeyGoName), password) {
		return Tokens{}, invalidCredentials()
	}
	if !s.portalAllowed(c, user) {
		return Tokens{}, invalidCredentials()
	}
	s.setAuditUser(c, user)
	if s.mfaEnabled(user) {
		if s.opts.OTP == nil || !s.opts.OTP.Enabled {
			return Tokens{}, goerror.Keyed(http.StatusBadRequest, goerror.AuthPermissionDenied, nil)
		}
		if err := s.sendOTP(user, identifier); err != nil {
			return Tokens{}, err
		}
		return Tokens{}, ErrMFARequired
	}
	return s.issueTokens(user)
}

// Refresh rotates both tokens using a valid refresh token.
func (s *Service) Refresh(c *gin.Context) (Tokens, error) {
	raw := ""
	if c.Request != nil {
		raw = c.GetHeader(s.opts.RefreshTokenHeaderName)
	}
	if raw == "" {
		raw = s.cookieToken(c, true)
	}
	if raw == "" {
		body, err := readBody(c)
		if err != nil {
			return Tokens{}, invalidCredentials()
		}
		dto := newDTO(s.opts.RefreshDTO, RefreshDTO{})
		if err := json.Unmarshal(body, dto); err == nil {
			raw = dtoString(dto, "RefreshToken", "Token")
		}
	}
	if raw == "" {
		return Tokens{}, invalidCredentials()
	}

	claims, user, err := s.validateToken(raw, "refresh")
	if err != nil {
		return Tokens{}, invalidCredentials()
	}
	if s.multiSession() {
		tokens, err := s.rotateSession(claims)
		if err != nil {
			return Tokens{}, invalidCredentials()
		}
		return tokens, nil
	}
	tokens, err := s.rotateSingleSession(claims, user)
	if err != nil {
		return Tokens{}, invalidCredentials()
	}
	return tokens, nil
}

// Logout invalidates the current session's stored nonces.
func (s *Service) Logout(c *gin.Context) error {
	user, err := userFromContext(c)
	if err != nil {
		return err
	}
	if s.multiSession() {
		return s.revokeSession(fmt.Sprint(user.ID), user.SessionID)
	}
	stored, err := s.userByID(convertID(s.schema, fmt.Sprint(user.ID)))
	if err != nil {
		return invalidCredentials()
	}
	return s.clearTokens(stored)
}

// Me returns a sanitized view of the current user (never the raw user row).
func (s *Service) Me(c *gin.Context) (map[string]any, error) {
	user, err := userFromContext(c)
	if err != nil {
		return nil, err
	}
	stored, err := s.userByID(convertID(s.schema, fmt.Sprint(user.ID)))
	if err != nil {
		return nil, invalidCredentials()
	}
	result := map[string]any{
		"id":         fmt.Sprint(user.ID),
		"identifier": user.Identifier,
	}
	if len(user.Permissions) > 0 {
		result["permissions"] = user.Permissions
	}
	for _, field := range s.opts.MeFields {
		if resolved, ok := s.schema.resolve(field); ok {
			result[field] = s.schema.stringField(stored, resolved)
		}
	}
	return result, nil
}

// ChangePassword updates the caller's password and invalidates their sessions.
func (s *Service) ChangePassword(c *gin.Context) error {
	dto, _, err := bindDTO(c, nil, UpdatePasswordDTO{})
	if err != nil {
		return err
	}
	current := dtoString(dto, "CurrentPassword", "OldPassword")
	next := dtoString(dto, "NewPassword", "Password")
	if current == "" || next == "" {
		return goerror.Keyed(http.StatusBadRequest, goerror.ValidationFailed, nil)
	}

	authUser, err := userFromContext(c)
	if err != nil {
		return err
	}
	user, err := s.userByID(convertID(s.schema, fmt.Sprint(authUser.ID)))
	if err != nil {
		return invalidCredentials()
	}
	if !checkPassword(s.schema.stringField(user, s.passkeyGoName), current) {
		return invalidCredentials()
	}
	hash, err := hashPassword(next)
	if err != nil {
		return err
	}
	if err := s.schema.setString(user, s.passkeyGoName, hash); err != nil {
		return err
	}
	return s.invalidateAllSessions(user)
}

func convertID(schema *userSchema, raw string) any {
	return schema.convertID(raw)
}
