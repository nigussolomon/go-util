package goerror

import (
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"net/http"
	"reflect"
	"runtime/debug"
	"time"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

// ErrorBody is the standardized JSON error response.
type ErrorBody struct {
	Status     string `json:"status"`
	Code       string `json:"code"`
	Message    string `json:"message"`
	StatusCode int    `json:"statusCode"`
	Details    any    `json:"details"`
	Timestamp  string `json:"timestamp"`
	Path       string `json:"path"`
}

// LocalizedErrorHandler is the catch-all gin middleware. It recovers panics and
// renders every error recorded with c.Error(...) as a standardized localized body.
// Register it once, globally.
func LocalizedErrorHandler(opts Options) gin.HandlerFunc {
	i18n := NewI18n(opts)
	logger := opts.Logger
	if logger == nil {
		logger = slog.Default()
	}
	return func(c *gin.Context) {
		defer func() {
			if recovered := recover(); recovered != nil {
				// Per net/http contract, ErrAbortHandler must be re-panicked so
				// the server aborts the connection silently without logging.
				if recovered == http.ErrAbortHandler {
					panic(recovered)
				}
				panicErr := fmt.Errorf("panic: %v", recovered)
				logger.ErrorContext(c.Request.Context(), "goerror: panic recovered",
					"panic", recovered,
					"path", c.Request.URL.Path,
					"stack", string(debug.Stack()),
				)
				if !c.Writer.Written() {
					writeError(c, i18n, logger, opts, New(panicErr), "")
					c.Abort()
				}
			}
		}()

		c.Next()
		if c.Writer.Written() || len(c.Errors) == 0 {
			return
		}
		writeError(c, i18n, logger, opts, c.Errors.Last().Err, "")
		c.Abort()
	}
}

func writeError(c *gin.Context, i18n *I18n, logger *slog.Logger, opts Options, err error, messageOverride string) {
	status, key, params, details := classify(err)

	if status >= http.StatusInternalServerError && logger != nil {
		logger.ErrorContext(c.Request.Context(), "goerror: server error",
			"status", status,
			"code", string(key),
			"path", c.Request.URL.Path,
			"error", err,
		)
	}
	if opts.OnError != nil {
		opts.OnError(c, status, err)
	}

	message := messageOverride
	if message == "" {
		message = i18n.Translate(key, params, i18n.ResolveLang(c))
	}

	body := ErrorBody{
		Status:     "error",
		Code:       string(key),
		Message:    message,
		StatusCode: status,
		Timestamp:  time.Now().UTC().Format(time.RFC3339Nano),
		Path:       c.Request.URL.Path,
	}
	if opts.Debug && details != nil {
		body.Details = details
	}

	c.AbortWithStatusJSON(status, body)
}

// classify maps an arbitrary error to (status, key, params, safeDetails).
// Never exposes raw err.Error() to clients; localized catalog messages are
// always rendered.
func classify(err error) (int, ErrorKey, map[string]any, any) {
	var appErr *AppError
	if errors.As(err, &appErr) && appErr != nil {
		status := appErr.StatusCode
		if status == 0 {
			status = http.StatusInternalServerError
		}
		return status, appErr.Key, appErr.Params, appErr.SafeDetails
	}

	if errors.Is(err, gorm.ErrRecordNotFound) || errors.Is(err, sql.ErrNoRows) || errors.Is(err, ErrNotFound) {
		return http.StatusNotFound, NotFound, nil, nil
	}
	if isDuplicateKey(err) {
		return http.StatusUnprocessableEntity, DBDuplicateEntry, nil, nil
	}
	if isDBError(err) {
		return http.StatusInternalServerError, DBQueryFailed, nil, nil
	}

	switch {
	case errors.Is(err, ErrValidation):
		return http.StatusBadRequest, ValidationFailed, nil, nil
	case errors.Is(err, ErrUnauthorized):
		return http.StatusUnauthorized, AuthUnauthorized, nil, nil
	case errors.Is(err, ErrPermissionDenied):
		return http.StatusForbidden, AuthPermissionDenied, nil, nil
	}
	return http.StatusInternalServerError, InternalError, nil, nil
}

// isDuplicateKey recognizes PostgreSQL 23505, MySQL 1062, and GORM's translated
// ErrDuplicatedKey, without importing any specific SQL driver.
func isDuplicateKey(err error) bool {
	if errors.Is(err, gorm.ErrDuplicatedKey) {
		return true
	}
	sqlState, mysqlNumber, _ := sqlDriverInfo(err)
	return sqlState == "23505" || mysqlNumber == 1062
}

func isDBError(err error) bool {
	if errors.Is(err, gorm.ErrForeignKeyViolated) ||
		errors.Is(err, gorm.ErrInvalidTransaction) ||
		errors.Is(err, gorm.ErrInvalidData) {
		return true
	}
	_, _, found := sqlDriverInfo(err)
	return found
}

// sqlDriverInfo walks the error tree (including Go 1.20+ multi-errors) looking
// for a SQLState() method (pgx), a Code string field (lib/pq), or a MySQL-style
// Number field, via reflection (no driver imports required).
func sqlDriverInfo(err error) (sqlState string, mysqlNumber uint16, found bool) {
	if err == nil {
		return "", 0, false
	}

	var stateProvider interface{ SQLState() string }
	if errors.As(err, &stateProvider) && stateProvider != nil {
		return stateProvider.SQLState(), 0, true
	}

	return walkSQLDriverInfo(err)
}

func walkSQLDriverInfo(err error) (string, uint16, bool) {
	if err == nil {
		return "", 0, false
	}

	value := reflect.ValueOf(err)
	for value.Kind() == reflect.Ptr {
		if value.IsNil() {
			return "", 0, false
		}
		value = value.Elem()
	}
	if value.Kind() == reflect.Struct {
		if code := value.FieldByName("Code"); code.IsValid() && code.Kind() == reflect.String && code.CanInterface() {
			if state := code.String(); isSQLState(state) {
				return state, 0, true
			}
		}
		if number := value.FieldByName("Number"); number.IsValid() {
			switch number.Kind() {
			case reflect.Uint16, reflect.Uint32, reflect.Uint64, reflect.Uint:
				n := number.Uint()
				if n >= 1000 && n <= math.MaxUint16 {
					return "", uint16(n), true
				}
			case reflect.Int, reflect.Int16, reflect.Int32, reflect.Int64:
				n := number.Int()
				if n >= 1000 && n <= math.MaxUint16 {
					return "", uint16(n), true
				}
			}
		}
	}

	if multi, ok := err.(interface{ Unwrap() []error }); ok {
		for _, child := range multi.Unwrap() {
			if st, num, ok := walkSQLDriverInfo(child); ok {
				return st, num, true
			}
		}
		return "", 0, false
	}
	return walkSQLDriverInfo(errors.Unwrap(err))
}

// isSQLState reports whether code looks like a 5-character ISO/PostgreSQL
// SQLSTATE code ([0-9A-Z]{5} containing at least one digit).
func isSQLState(code string) bool {
	if len(code) != 5 {
		return false
	}
	hasDigit := false
	for i := 0; i < len(code); i++ {
		ch := code[i]
		switch {
		case ch >= '0' && ch <= '9':
			hasDigit = true
		case ch >= 'A' && ch <= 'Z':
		default:
			return false
		}
	}
	return hasDigit
}
