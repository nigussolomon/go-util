package goauth

import (
	"encoding/json"
	"fmt"
	"net/http"
	"reflect"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"
	goerror "github.com/nigussolomon/go-util/libs/go-error"
	"gorm.io/gorm"
)

type userListResult struct {
	Data []map[string]any `json:"data"`
	Meta map[string]any   `json:"meta"`
}

func (s *Service) sensitiveFields() map[string]bool {
	sensitive := map[string]bool{
		s.schema.pkGoName: true,
		s.passkeyGoName:   true,
		s.accessGoName:    true,
		s.refreshGoName:   true,
	}
	for _, field := range s.identifierGoNames {
		sensitive[field] = true
	}
	// Always protect default security columns even when optional sub-configs are
	// nil or leave custom column names empty.
	defaultSensitive := []string{
		"otp_code_hash", "otp_code_expires_at", "otp_request_attempts", "otp_last_sent_at", "otp_locked_until",
		"password_reset_token_hash", "password_reset_token_expires_at", "password_reset_attempts",
		"password_reset_locked_until", "password_reset_last_requested_at",
		"is_verified", "verified_at", "verification_code_hash", "verification_code_expires_at",
		"verification_attempts", "verification_last_sent_at", "verification_locked_until",
		"login_attempts", "login_locked_until", "mfa_enabled",
	}
	for _, f := range defaultSensitive {
		if resolved, ok := s.schema.resolve(f); ok {
			sensitive[resolved] = true
		}
	}
	if s.opts.OTP != nil {
		otpCode, otpExp, otpAtt, otpSent, otpLock, _ := s.otpFields()
		for _, f := range []string{otpCode, otpExp, otpAtt, otpSent, otpLock} {
			if resolved, ok := s.schema.resolve(f); ok {
				sensitive[resolved] = true
			}
		}
	}
	if s.opts.PasswordReset != nil {
		resetTok, resetExp, resetAtt, resetLock, resetReq := s.resetFields()
		for _, f := range []string{resetTok, resetExp, resetAtt, resetLock, resetReq} {
			if resolved, ok := s.schema.resolve(f); ok {
				sensitive[resolved] = true
			}
		}
	}
	if s.opts.Verification != nil {
		verFlag, verAt, verHash, verExp, verAtt, verSent, verLock := s.verificationFields()
		for _, f := range []string{verFlag, verAt, verHash, verExp, verAtt, verSent, verLock} {
			if resolved, ok := s.schema.resolve(f); ok {
				sensitive[resolved] = true
			}
		}
	}
	if s.opts.LoginAttempts != nil {
		for _, pair := range [][2]string{
			{s.opts.LoginAttempts.AttemptsField, "login_attempts"},
			{s.opts.LoginAttempts.LockUntilField, "login_locked_until"},
		} {
			if resolved, ok := s.schema.resolve(s.schema.mustResolve(pair[0], pair[1])); ok {
				sensitive[resolved] = true
			}
		}
	}
	if active, ok := s.resolveActiveField(); ok {
		sensitive[active] = true
	}
	directKey := "permissions"
	if s.opts.RBAC != nil && s.opts.RBAC.DirectPermissionsKey != "" {
		directKey = s.opts.RBAC.DirectPermissionsKey
	}
	if resolved, ok := s.schema.resolve(directKey); ok {
		sensitive[resolved] = true
	}
	sensitive["Permissions"] = true
	return sensitive
}

func (s *Service) allowedField(key string, whitelist []string, allowIdentifier bool) (string, bool) {
	resolved, ok := s.schema.resolve(key)
	if !ok {
		return "", false
	}
	if len(whitelist) > 0 {
		for _, allowed := range whitelist {
			if name, ok := s.schema.resolve(allowed); ok && name == resolved {
				// Even if whitelisted, never allow writing passkey/token/pk/security columns.
				if allowIdentifier {
					for _, id := range s.identifierGoNames {
						if resolved == id {
							return resolved, true
						}
					}
				}
				if s.sensitiveFields()[resolved] {
					return "", false
				}
				return resolved, true
			}
		}
		return "", false
	}
	if allowIdentifier {
		for _, identifier := range s.identifierGoNames {
			if resolved == identifier {
				return resolved, true
			}
		}
	}
	if s.sensitiveFields()[resolved] {
		return "", false
	}
	return resolved, true
}

func (s *Service) applyFields(user any, payload map[string]any, whitelist []string, allowIdentifier bool) error {
	for key, value := range payload {
		fieldName, ok := s.allowedField(key, whitelist, allowIdentifier)
		if !ok {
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
		switch field.Kind() {
		case reflect.String:
			field.SetString(fmt.Sprint(value))
		case reflect.Bool:
			if parsed, ok := value.(bool); ok {
				field.SetBool(parsed)
			}
		case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
			if parsed, err := strconv.ParseInt(fmt.Sprint(value), 10, 64); err == nil {
				field.SetInt(parsed)
			}
		case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
			if parsed, err := strconv.ParseUint(fmt.Sprint(value), 10, 64); err == nil {
				field.SetUint(parsed)
			}
		}
	}
	return nil
}

func (s *Service) userToMap(user any, fields []string) map[string]any {
	result := map[string]any{"id": s.schema.primaryKey(user)}
	result[s.opts.IdentifierField] = s.schema.stringField(user, s.identifierGoNames[0])
	for _, field := range fields {
		if resolved, ok := s.schema.resolve(field); ok {
			value := s.schema.field(user, resolved)
			if value.IsValid() && value.CanInterface() {
				result[field] = value.Interface()
			}
		}
	}
	return result
}

func escapeLikePattern(value string) string {
	return strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(value)
}

func (s *Service) ListUsers(c *gin.Context) (userListResult, error) {
	opts := s.opts.UserManagement
	page, limit := 1, 20
	if value, err := strconv.Atoi(c.Query("page")); err == nil && value > 0 {
		page = value
	}
	if value, err := strconv.Atoi(c.Query("limit")); err == nil && value > 0 {
		limit = value
	}
	if limit > opts.MaxLimit {
		limit = opts.MaxLimit
	}

	query := s.db.Model(s.schema.newUser())
	if search := c.Query("q"); search != "" {
		escaped := escapeLikePattern(search)
		conditions := []string{}
		args := []any{}
		for _, field := range s.identifierGoNames {
			conditions = append(conditions, s.schema.column(field)+` LIKE ? ESCAPE '\'`)
			args = append(args, "%"+escaped+"%")
		}
		query = query.Where(strings.Join(conditions, " OR "), args...)
	}
	active := c.Query("active")
	if active != "" {
		field := s.schema.mustResolve(opts.ActiveField, "is_active")
		query = query.Where(s.schema.column(field)+" = ?", active == "true")
	}

	var count int64
	if err := query.Session(&gorm.Session{}).Count(&count).Error; err != nil {
		return userListResult{}, err
	}
	users := s.schema.newUsers()
	// Distinct guards against duplicate rows (e.g. when several identifier columns
	// match the same search term) so a page never double-counts a single user.
	if err := query.Distinct().Order(s.schema.pkDBName + " DESC").Offset((page - 1) * limit).Limit(limit).Find(users).Error; err != nil {
		return userListResult{}, err
	}

	list := reflect.ValueOf(users).Elem()
	data := []map[string]any{}
	for index := 0; index < list.Len(); index++ {
		data = append(data, s.userToMap(list.Index(index).Addr().Interface(), opts.ListFields))
	}
	meta := map[string]any{"page": page, "limit": limit, "total": count,
		"totalPages": int((count + int64(limit) - 1) / int64(limit))}
	return userListResult{Data: data, Meta: meta}, nil
}

func (s *Service) idParam(c *gin.Context) string {
	for _, key := range []string{"id", "userId"} {
		if value := c.Param(key); value != "" {
			return value
		}
	}
	return ""
}

func (s *Service) GetUser(c *gin.Context) (map[string]any, error) {
	user, err := s.userByID(convertID(s.schema, s.idParam(c)))
	if err != nil {
		return nil, goerror.Keyed(http.StatusNotFound, goerror.AuthUserNotFound, nil)
	}
	return s.userToMap(user, s.opts.UserManagement.ListFields), nil
}

func (s *Service) CreateUser(c *gin.Context) (map[string]any, error) {
	body, err := readBody(c)
	if err != nil {
		return nil, err
	}
	payload := dtoMap(body)
	opts := s.opts.UserManagement

	password := ""
	if value, ok := payload["password"].(string); ok {
		password = value
	}
	delete(payload, "password")

	identifier := ""
	for _, field := range s.identifierGoNames {
		for key, value := range payload {
			if resolved, ok := s.schema.resolve(key); ok && resolved == field {
				identifier = fmt.Sprint(value)
			}
		}
	}
	if identifier == "" {
		return nil, goerror.Keyed(http.StatusBadRequest, goerror.ValidationFailed, nil)
	}
	if _, err := s.findByIdentifier(identifier); err == nil {
		return nil, goerror.Keyed(http.StatusConflict, goerror.AuthUserAlreadyExists, nil)
	}

	user := s.schema.newUser()
	if err := s.applyFields(user, payload, opts.CreateFields, true); err != nil {
		return nil, err
	}
	if err := s.schema.setString(user, s.identifierGoName, identifier); err != nil {
		return nil, err
	}
	if password != "" && opts.AllowPassword {
		hash, err := hashPassword(password)
		if err != nil {
			return nil, err
		}
		if err := s.schema.setString(user, s.passkeyGoName, hash); err != nil {
			return nil, err
		}
	}
	activeField := s.schema.mustResolve(opts.ActiveField, "is_active")
	_ = s.schema.setBool(user, activeField, true)
	if err := s.db.Create(user).Error; err != nil {
		return nil, err
	}
	return s.userToMap(user, opts.ListFields), nil
}

func (s *Service) UpdateUser(c *gin.Context) (map[string]any, error) {
	user, err := s.userByID(convertID(s.schema, s.idParam(c)))
	if err != nil {
		return nil, goerror.Keyed(http.StatusNotFound, goerror.AuthUserNotFound, nil)
	}
	body, err := readBody(c)
	if err != nil {
		return nil, err
	}
	payload := dtoMap(body)
	delete(payload, "password")
	if err := s.applyFields(user, payload, s.opts.UserManagement.UpdateFields, true); err != nil {
		return nil, err
	}
	if err := s.db.Save(user).Error; err != nil {
		return nil, err
	}
	return s.userToMap(user, s.opts.UserManagement.ListFields), nil
}

// resolveActiveField returns the Go field name for the active flag, and whether the
// consumer's user model actually declares it. When UserManagement is disabled or the
// column is absent we degrade to "always active" so the feature is non-breaking.
func (s *Service) resolveActiveField() (string, bool) {
	if s.opts.UserManagement == nil {
		return "", false
	}
	activeField := s.opts.UserManagement.ActiveField
	if activeField == "" {
		activeField = "is_active"
	}
	goName, ok := s.schema.resolve(activeField)
	return goName, ok
}

// isActive reports whether a user may authenticate. Absent an active column (or
// UserManagement being disabled) every user is considered active.
func (s *Service) isActive(user any) bool {
	goName, ok := s.resolveActiveField()
	if !ok {
		return true
	}
	return s.schema.boolField(user, goName)
}

// setUserActive sets the active flag when present. It is a no-op when the column is
// not part of the consumer schema, so it is safe to call unconditionally.
func (s *Service) setUserActive(user any, active bool) {
	goName, ok := s.resolveActiveField()
	if !ok {
		return
	}
	_ = s.schema.setBool(user, goName, active)
}

func (s *Service) setActive(c *gin.Context, active bool) error {
	user, err := s.userByID(convertID(s.schema, s.idParam(c)))
	if err != nil {
		return goerror.Keyed(http.StatusNotFound, goerror.AuthUserNotFound, nil)
	}
	goName, ok := s.resolveActiveField()
	if !ok {
		return goerror.Keyed(http.StatusInternalServerError, goerror.InternalError, nil)
	}
	if err := s.schema.setBool(user, goName, active); err != nil {
		return err
	}
	if err := s.db.Save(user).Error; err != nil {
		return err
	}
	// Deactivating a user must revoke every active session so a held token/session
	// cannot be used after the account is disabled.
	if !active {
		if err := s.invalidateAllSessions(user); err != nil {
			return err
		}
	}
	return nil
}

func (s *Service) DeleteUser(c *gin.Context) error {
	user, err := s.userByID(convertID(s.schema, s.idParam(c)))
	if err != nil {
		return goerror.Keyed(http.StatusNotFound, goerror.AuthUserNotFound, nil)
	}
	uid := fmt.Sprint(s.schema.primaryKey(user))
	return s.dbWithContext(c).Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("user_id = ?", uid).Delete(&Session{}).Error; err != nil {
			return err
		}
		if err := tx.Where("user_id = ?", uid).Delete(&APIKey{}).Error; err != nil {
			return err
		}
		if err := tx.Where("user_id = ?", uid).Delete(&UserRole{}).Error; err != nil {
			return err
		}
		return tx.Delete(user).Error
	})
}

func (s *Service) UpdateMe(c *gin.Context) (map[string]any, error) {
	if s.opts.UserManagement == nil || !s.opts.UserManagement.Enabled {
		return nil, goerror.Keyed(http.StatusNotFound, goerror.NotFound, nil)
	}
	authUser, err := userFromContext(c)
	if err != nil {
		return nil, err
	}
	user, err := s.userByID(convertID(s.schema, fmt.Sprint(authUser.ID)))
	if err != nil {
		return nil, err
	}
	body, err := readBodyLimit(c, s.opts.MaxBodyBytes)
	if err != nil {
		return nil, goerror.Keyed(http.StatusBadRequest, goerror.ValidationFailed, nil)
	}
	payload := dtoMap(body)
	delete(payload, "password")

	whitelist := s.opts.UserManagement.ProfileFields
	if len(whitelist) == 0 {
		whitelist = s.opts.UserManagement.UpdateFields
	}
	// Fail closed when neither ProfileFields nor UpdateFields is configured.
	if len(whitelist) == 0 {
		return nil, goerror.Keyed(http.StatusForbidden, goerror.AuthPermissionDenied, nil)
	}
	if err := s.applyFields(user, payload, whitelist, false); err != nil {
		return nil, err
	}
	if err := s.dbWithContext(c).Save(user).Error; err != nil {
		return nil, err
	}
	return s.userToMap(user, s.opts.UserManagement.ListFields), nil
}

// jsonDecode is used by DTO handlers that fall back to raw maps.
func jsonDecode(body []byte, target any) error {
	return json.Unmarshal(body, target)
}
