package goerror

import (
	"errors"
	"fmt"
	"log"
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
	return func(c *gin.Context) {
		defer func() {
			if recovered := recover(); recovered != nil {
				log.Printf("goerror: panic recovered: %v\n%s", recovered, debug.Stack())
				if !c.Writer.Written() {
					writeError(c, i18n, New(fmt.Errorf("panic: %v", recovered)), opts.Debug, "")
					c.Abort()
				}
			}
		}()

		c.Next()
		if c.Writer.Written() || len(c.Errors) == 0 {
			return
		}
		writeError(c, i18n, c.Errors.Last().Err, opts.Debug, "")
		c.Abort()
	}
}

func writeError(c *gin.Context, i18n *I18n, err error, debugMode bool, messageOverride string) {
	status, key, params, details, override := classify(err)
	if messageOverride != "" {
		override = messageOverride
	}

	message := override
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
	if debugMode && details != nil {
		body.Details = details
	}

	c.AbortWithStatusJSON(status, body)
}

// classify maps an arbitrary error to (status, key, params, safeDetails,
// messageOverride). messageOverride is non-empty only for non-keyed sentinel
// errors, whose original message is preserved.
func classify(err error) (int, ErrorKey, map[string]any, any, string) {
	var appErr *AppError
	if errors.As(err, &appErr) {
		status := appErr.StatusCode
		if status == 0 {
			status = http.StatusInternalServerError
		}
		return status, appErr.Key, appErr.Params, appErr.SafeDetails, ""
	}

	if errors.Is(err, gorm.ErrRecordNotFound) || errors.Is(err, ErrNotFound) {
		return http.StatusNotFound, NotFound, nil, nil, originalMessage(err, errors.Is(err, ErrNotFound))
	}
	if isDuplicateKey(err) {
		return http.StatusUnprocessableEntity, DBDuplicateEntry, nil, nil, ""
	}
	if isDBError(err) {
		return http.StatusInternalServerError, DBQueryFailed, nil, nil, ""
	}

	switch {
	case errors.Is(err, ErrValidation):
		return http.StatusBadRequest, ValidationFailed, nil, nil, originalMessage(err, true)
	case errors.Is(err, ErrUnauthorized):
		return http.StatusUnauthorized, AuthUnauthorized, nil, nil, originalMessage(err, true)
	case errors.Is(err, ErrPermissionDenied):
		return http.StatusForbidden, AuthPermissionDenied, nil, nil, originalMessage(err, true)
	}
	return http.StatusInternalServerError, InternalError, nil, nil, ""
}

func originalMessage(err error, preserve bool) string {
	if !preserve {
		return ""
	}
	return err.Error()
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
	_, _, found := sqlDriverInfo(err)
	return found
}

// sqlDriverInfo walks the error chain looking for a SQLState() method (pgx)
// or a MySQL-style Number field, via reflection (no driver imports required).
func sqlDriverInfo(err error) (sqlState string, mysqlNumber uint16, found bool) {
	for err != nil {
		var stateProvider interface{ SQLState() string }
		if errors.As(err, &stateProvider) {
			return stateProvider.SQLState(), 0, true
		}

		value := reflect.ValueOf(err)
		for value.Kind() == reflect.Ptr {
			if value.IsNil() {
				break
			}
			value = value.Elem()
		}
		if value.Kind() == reflect.Struct {
			number := value.FieldByName("Number")
			if number.IsValid() {
				switch number.Kind() {
				case reflect.Uint16, reflect.Uint32, reflect.Uint64, reflect.Uint:
					return "", uint16(number.Uint()), true
				case reflect.Int, reflect.Int16, reflect.Int32, reflect.Int64:
					return "", uint16(number.Int()), true
				}
			}
		}
		err = errors.Unwrap(err)
	}
	return "", 0, false
}
