package goerror

import (
	"errors"
	"net/http"
	"testing"
)

func TestKeyedCarriesStableFields(t *testing.T) {
	params := map[string]any{"minLength": 8}
	err := Keyed(http.StatusBadRequest, AuthPasswordWeak, params, "detail")

	if err.StatusCode != http.StatusBadRequest {
		t.Fatalf("status = %d, want %d", err.StatusCode, http.StatusBadRequest)
	}
	if err.Key != AuthPasswordWeak {
		t.Fatalf("key = %q, want %q", err.Key, AuthPasswordWeak)
	}
	if err.Params["minLength"] != 8 {
		t.Fatalf("params = %#v", err.Params)
	}
	if err.SafeDetails != "detail" {
		t.Fatalf("safeDetails = %#v", err.SafeDetails)
	}
	if err.Unwrap() != nil {
		t.Fatalf("unwrap = %v, want nil", err.Unwrap())
	}
}

func TestAppErrorErrorMessageIsLocalized(t *testing.T) {
	err := Keyed(http.StatusNotFound, AuthUserNotFound, nil)

	if got, want := err.Error(), "The requested user was not found"; got != want {
		t.Fatalf("Error() = %q, want %q", got, want)
	}
}

func TestAppErrorUnwrap(t *testing.T) {
	cause := errors.New("root cause")
	err := &AppError{StatusCode: 500, Key: InternalError, Err: cause}

	if !errors.Is(err, cause) {
		t.Fatal("errors.Is(AppError, cause) = false")
	}
}

func TestNewWrapsCause(t *testing.T) {
	cause := errors.New("boom")
	err := New(cause)

	if err.StatusCode != http.StatusInternalServerError {
		t.Fatalf("status = %d", err.StatusCode)
	}
	if err.Key != InternalError {
		t.Fatalf("key = %q", err.Key)
	}
	if !errors.Is(err, cause) {
		t.Fatal("cause not preserved")
	}
}

func TestAsFindsWrappedAppError(t *testing.T) {
	keyed := Keyed(http.StatusForbidden, AuthPermissionDenied, nil)
	wrapped := errors.Join(errors.New("outer"), keyed)

	found, ok := As(wrapped)
	if !ok || found != keyed {
		t.Fatalf("As() = %v, %v", found, ok)
	}
}

func TestIdempotencyErrorKeysHaveStableMessages(t *testing.T) {
	tests := []struct {
		key     ErrorKey
		status  int
		message string
	}{
		{IdempotencyKeyRequired, http.StatusBadRequest, "An idempotency key is required"},
		{IdempotencyInvalidKey, http.StatusBadRequest, "The idempotency key is invalid"},
		{IdempotencyConflict, http.StatusConflict, "The idempotency key was already used with a different request"},
		{IdempotencyInProgress, http.StatusTooEarly, "A request with this idempotency key is already in progress"},
		{IdempotencyStoreUnavailable, http.StatusServiceUnavailable, "The idempotency service is temporarily unavailable"},
		{IdempotencyResponseTooLarge, http.StatusUnprocessableEntity, "The idempotent response is too large to store"},
	}

	for _, tt := range tests {
		t.Run(string(tt.key), func(t *testing.T) {
			err := Keyed(tt.status, tt.key, nil)
			if err.Key != tt.key || err.StatusCode != tt.status {
				t.Fatalf("error = %#v", err)
			}
			if got := err.Error(); got != tt.message {
				t.Fatalf("message = %q, want %q", got, tt.message)
			}
		})
	}
}
