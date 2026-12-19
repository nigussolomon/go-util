package goerror

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

func perform(t *testing.T, opts Options, headers map[string]string, handler gin.HandlerFunc) *httptest.ResponseRecorder {
	t.Helper()
	gin.SetMode(gin.TestMode)

	router := gin.New()
	router.Use(LocalizedErrorHandler(opts))
	router.GET("/users/42", handler)

	req := httptest.NewRequest(http.MethodGet, "/users/42", nil)
	for key, value := range headers {
		req.Header.Set(key, value)
	}
	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, req)
	return recorder
}

func decodeBody(t *testing.T, recorder *httptest.ResponseRecorder) ErrorBody {
	t.Helper()
	var body ErrorBody
	if err := json.Unmarshal(recorder.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode body %q: %v", recorder.Body.String(), err)
	}
	return body
}

func TestHandlerRendersKeyedError(t *testing.T) {
	recorder := perform(t, Options{}, nil, func(c *gin.Context) {
		c.Error(Keyed(http.StatusNotFound, AuthUserNotFound, nil))
	})
	body := decodeBody(t, recorder)

	if recorder.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want 404", recorder.Code)
	}
	if body.Status != "error" || body.Code != string(AuthUserNotFound) {
		t.Fatalf("body = %#v", body)
	}
	if body.Message != "The requested user was not found" {
		t.Fatalf("message = %q", body.Message)
	}
	if body.StatusCode != http.StatusNotFound {
		t.Fatalf("statusCode = %d", body.StatusCode)
	}
	if body.Details != nil {
		t.Fatalf("details = %#v, want nil", body.Details)
	}
	if body.Path != "/users/42" {
		t.Fatalf("path = %q", body.Path)
	}
	if _, err := time.Parse(time.RFC3339Nano, body.Timestamp); err != nil {
		t.Fatalf("timestamp %q: %v", body.Timestamp, err)
	}
}

func TestHandlerIncludesDetailsOnlyInDebug(t *testing.T) {
	handler := func(c *gin.Context) {
		c.Error(Keyed(http.StatusBadRequest, AuthPasswordWeak,
			map[string]any{"minLength": 8},
			map[string]any{"attemptId": "abc"}))
	}

	plain := decodeBody(t, perform(t, Options{}, nil, handler))
	if plain.Details != nil {
		t.Fatalf("details leaked without debug: %#v", plain.Details)
	}
	if plain.Message != "Your password must be at least 8 characters" {
		t.Fatalf("message = %q", plain.Message)
	}

	debug := decodeBody(t, perform(t, Options{Debug: true}, nil, handler))
	details, ok := debug.Details.(map[string]any)
	if !ok || details["attemptId"] != "abc" {
		t.Fatalf("details = %#v", debug.Details)
	}
}

func TestHandlerUsesRequestedLanguage(t *testing.T) {
	opts := Options{
		SupportedLangs: []string{"en", "am"},
		Messages: map[string]map[string]string{
			"am": {string(AuthUserNotFound): "መጠቀሚያው አልተገኘም"},
		},
	}
	recorder := perform(t, opts,
		map[string]string{"Accept-Language": "am-ET,am;q=0.9,en;q=0.8"},
		func(c *gin.Context) { c.Error(Keyed(http.StatusNotFound, AuthUserNotFound, nil)) })

	if got := decodeBody(t, recorder).Message; got != "መጠቀሚያው አልተገኘም" {
		t.Fatalf("message = %q", got)
	}
}

func TestHandlerMapsNonKeyedErrorToInternal(t *testing.T) {
	recorder := perform(t, Options{}, nil, func(c *gin.Context) {
		c.Error(errors.New("sensitive sql: SELECT * FROM users"))
	})
	body := decodeBody(t, recorder)

	if recorder.Code != http.StatusInternalServerError || body.Code != string(InternalError) {
		t.Fatalf("status=%d body=%#v", recorder.Code, body)
	}
	if body.Message != "An internal error occurred" {
		t.Fatalf("message leaked: %q", body.Message)
	}
}

func TestHandlerRendersLocalizedSentinelWithoutLeakingRawError(t *testing.T) {
	recorder := perform(t, Options{}, nil, func(c *gin.Context) {
		c.Error(fmt.Errorf("secret input 123: %w", ErrValidation))
	})
	body := decodeBody(t, recorder)

	if recorder.Code != http.StatusBadRequest || body.Code != string(ValidationFailed) {
		t.Fatalf("status=%d body=%#v", recorder.Code, body)
	}
	if body.Message != "The request was invalid" {
		t.Fatalf("raw sentinel message leaked: %q", body.Message)
	}
}

func TestHandlerMapsRecordNotFound(t *testing.T) {
	recorder := perform(t, Options{}, nil, func(c *gin.Context) {
		c.Error(gorm.ErrRecordNotFound)
	})
	body := decodeBody(t, recorder)

	if recorder.Code != http.StatusNotFound || body.Code != string(NotFound) {
		t.Fatalf("status=%d body=%#v", recorder.Code, body)
	}
}

type pgDuplicate struct{}

func (pgDuplicate) Error() string {
	return `duplicate key value violates unique constraint "users_email_key"`
}
func (pgDuplicate) SQLState() string { return "23505" }

type mysqlDuplicate struct{ Number uint16 }

func (*mysqlDuplicate) Error() string { return "Error 1062: Duplicate entry" }

func TestHandlerMapsDuplicateKeys(t *testing.T) {
	tests := []struct {
		name string
		err  error
	}{
		{"postgres", pgDuplicate{}},
		{"mysql", &mysqlDuplicate{Number: 1062}},
		{"gorm translated", gorm.ErrDuplicatedKey},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			recorder := perform(t, Options{}, nil, func(c *gin.Context) { c.Error(tt.err) })
			body := decodeBody(t, recorder)

			if recorder.Code != http.StatusUnprocessableEntity {
				t.Fatalf("status = %d, want 422", recorder.Code)
			}
			if body.Code != string(DBDuplicateEntry) {
				t.Fatalf("code = %q", body.Code)
			}
			if body.Message != "A record with these values already exists" {
				t.Fatalf("sql leaked in message: %q", body.Message)
			}
		})
	}
}

func TestHandlerRecoversPanic(t *testing.T) {
	recorder := perform(t, Options{}, nil, func(c *gin.Context) {
		panic("kaboom")
	})
	body := decodeBody(t, recorder)

	if recorder.Code != http.StatusInternalServerError || body.Code != string(InternalError) {
		t.Fatalf("status=%d body=%#v", recorder.Code, body)
	}
	if body.Message != "An internal error occurred" {
		t.Fatalf("panic detail leaked: %q", body.Message)
	}
}

func TestHandlerLeavesSuccessfulResponsesUntouched(t *testing.T) {
	recorder := perform(t, Options{}, nil, func(c *gin.Context) {
		c.JSON(http.StatusOK, gin.H{"ok": true})
	})

	if recorder.Code != http.StatusOK || recorder.Body.String() != `{"ok":true}` {
		t.Fatalf("status=%d body=%q", recorder.Code, recorder.Body.String())
	}
}

func TestHandlerHandlesTypedNilAppError(t *testing.T) {
	var nilErr *AppError
	recorder := perform(t, Options{}, nil, func(c *gin.Context) {
		c.Error(nilErr)
	})
	body := decodeBody(t, recorder)
	if recorder.Code != http.StatusInternalServerError || body.Code != string(InternalError) {
		t.Fatalf("status=%d body=%#v", recorder.Code, body)
	}
}

func TestHandlerRepanicsErrAbortHandler(t *testing.T) {
	defer func() {
		r := recover()
		if r != http.ErrAbortHandler {
			t.Fatalf("expected http.ErrAbortHandler re-panic, got %v", r)
		}
	}()
	perform(t, Options{}, nil, func(c *gin.Context) {
		panic(http.ErrAbortHandler)
	})
}

func TestHandlerInvokesOnErrorAndHandlesJoinedDBError(t *testing.T) {
	var seenStatus int
	var seenErr error
	opts := Options{
		OnError: func(_ *gin.Context, status int, err error) {
			seenStatus = status
			seenErr = err
		},
	}
	joined := errors.Join(errors.New("outer"), &mysqlDuplicate{Number: 1062})
	recorder := perform(t, opts, nil, func(c *gin.Context) {
		c.Error(joined)
	})
	body := decodeBody(t, recorder)
	if recorder.Code != http.StatusUnprocessableEntity || body.Code != string(DBDuplicateEntry) {
		t.Fatalf("status=%d body=%#v", recorder.Code, body)
	}
	if seenStatus != http.StatusUnprocessableEntity || seenErr == nil {
		t.Fatalf("OnError not invoked properly: status=%d err=%v", seenStatus, seenErr)
	}
}

type nonDBNumberError struct{ Number int }

func (nonDBNumberError) Error() string { return "line 42" }

func TestHandlerDoesNotMisclassifySmallNumberStructAsDBError(t *testing.T) {
	recorder := perform(t, Options{}, nil, func(c *gin.Context) {
		c.Error(nonDBNumberError{Number: 42})
	})
	body := decodeBody(t, recorder)
	if body.Code != string(InternalError) {
		t.Fatalf("expected INTERNAL_ERROR, got %q", body.Code)
	}
}

type pqErrorCode string

type pqLikeError struct{ Code pqErrorCode }

func (*pqLikeError) Error() string { return "pq: constraint violation" }

type nonDBCodeError struct{ Code string }

func (nonDBCodeError) Error() string { return "application error" }

func TestHandlerClassifiesStringCodeSQLState(t *testing.T) {
	tests := []struct {
		name       string
		err        error
		wantStatus int
		wantCode   ErrorKey
	}{
		{
			name:       "lib/pq duplicate key",
			err:        &pqLikeError{Code: "23505"},
			wantStatus: http.StatusUnprocessableEntity,
			wantCode:   DBDuplicateEntry,
		},
		{
			name:       "lib/pq foreign key violation",
			err:        &pqLikeError{Code: "23503"},
			wantStatus: http.StatusInternalServerError,
			wantCode:   DBQueryFailed,
		},
		{
			name:       "lib/pq undefined table",
			err:        fmt.Errorf("wrapped: %w", &pqLikeError{Code: "42P01"}),
			wantStatus: http.StatusInternalServerError,
			wantCode:   DBQueryFailed,
		},
		{
			name:       "non-SQLSTATE 5-letter word stays internal",
			err:        nonDBCodeError{Code: "ERROR"},
			wantStatus: http.StatusInternalServerError,
			wantCode:   InternalError,
		},
		{
			name:       "non-SQLSTATE arbitrary code stays internal",
			err:        nonDBCodeError{Code: "NOT_FOUND"},
			wantStatus: http.StatusInternalServerError,
			wantCode:   InternalError,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			recorder := perform(t, Options{}, nil, func(c *gin.Context) { c.Error(tt.err) })
			body := decodeBody(t, recorder)
			if recorder.Code != tt.wantStatus || body.Code != string(tt.wantCode) {
				t.Fatalf("status=%d code=%q, want status=%d code=%q", recorder.Code, body.Code, tt.wantStatus, tt.wantCode)
			}
		})
	}
}
