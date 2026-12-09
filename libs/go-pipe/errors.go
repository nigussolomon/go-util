package gopipe

import (
	"fmt"

	goerror "github.com/nigussolomon/go-util/libs/go-error"
)

// ErrorKey mirrors go-error's ErrorKey so pipe errors share the same taxonomy.
type ErrorKey = goerror.ErrorKey

// go-pipe error keys. Every failure is raised through go-error with a stable key.
const (
	PipeConfigInvalid     ErrorKey = "PipeConfigInvalid"
	PipeNotFound          ErrorKey = "PipeNotFound"
	PipeAuthFailed        ErrorKey = "PipeAuthFailed"
	PipeSourceUnreachable ErrorKey = "PipeSourceUnreachable"
	PipeRecordRejected    ErrorKey = "PipeRecordRejected"
	PipeSinkConflict      ErrorKey = "PipeSinkConflict"
	PipeRateLimited       ErrorKey = "PipeRateLimited"
	PipeRunFailed         ErrorKey = "PipeRunFailed"
	PipeQuarantined       ErrorKey = "PipeQuarantined"
	PipeDisabled          ErrorKey = "PipeDisabled"
	PipeQueryRejected     ErrorKey = "PipeQueryRejected"
	PipeQueryFailed       ErrorKey = "PipeQueryFailed"
	PipeTruncated         ErrorKey = "PipeTruncated"
)

func keyed(status int, key ErrorKey, params map[string]any) error {
	return goerror.Keyed(status, key, params)
}

// errSecretCiphertextShort is returned when a stored secret cannot be decrypted.
var errSecretCiphertextShort = fmt.Errorf("stored secret ciphertext is too short")
