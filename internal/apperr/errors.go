package apperr

import (
	"errors"
	"fmt"
)

const (
	ValidationFailed        = "VALIDATION_FAILED"
	CountConservationFailed = "COUNT_CONSERVATION_FAILED"
	InvalidObservationDay   = "INVALID_OBSERVATION_DAY"
	IdempotencyKeyReused    = "IDEMPOTENCY_KEY_REUSED"
	VersionConflict         = "VERSION_CONFLICT"
	InvalidStateTransition  = "INVALID_STATE_TRANSITION"
	Forbidden               = "FORBIDDEN"
	NotFound                = "NOT_FOUND"
	LateRevision            = "LATE_REVISION"
	ProtocolUnavailable     = "PROTOCOL_UNAVAILABLE"
	GradingUndefined        = "GRADING_UNDEFINED"
	PersistenceBusy         = "PERSISTENCE_BUSY"
)

// Error is the stable failure representation shared by domain and HTTP layers.
type Error struct {
	Code    string         `json:"code"`
	Message string         `json:"message"`
	Details map[string]any `json:"details,omitempty"`
	cause   error
}

func (e *Error) Error() string { return e.Code + ": " + e.Message }
func (e *Error) Unwrap() error { return e.cause }

func New(code, message string) *Error { return &Error{Code: code, Message: message} }

func WithDetails(code, message string, details map[string]any) *Error {
	return &Error{Code: code, Message: message, Details: details}
}

func Wrap(code, message string, cause error) *Error {
	return &Error{Code: code, Message: message, cause: cause}
}

func IsCode(err error, code string) bool {
	var target *Error
	return errors.As(err, &target) && target.Code == code
}

func As(err error) *Error {
	var target *Error
	if errors.As(err, &target) {
		return target
	}
	return Wrap(PersistenceBusy, "persistence operation failed", err)
}

func Require(value, field string) error {
	if value == "" {
		return WithDetails(ValidationFailed, "required field is missing", map[string]any{"field": field})
	}
	return nil
}

func Conflict(expected, actual int64) *Error {
	return WithDetails(VersionConflict, "optimistic version does not match", map[string]any{
		"expected": expected, "actual": actual,
	})
}

func Field(field, message string) *Error {
	return WithDetails(ValidationFailed, message, map[string]any{"field": field})
}

func Unexpected(format string, args ...any) error {
	return fmt.Errorf(format, args...)
}
