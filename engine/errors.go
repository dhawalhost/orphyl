package engine

import (
	"errors"
	"fmt"
)

// Stable error codes for the Definition Graph Engine.
const (
	CodeKindInvalid              = "KIND_INVALID"
	CodeKindAlreadyExists        = "KIND_ALREADY_EXISTS"
	CodeKindNotFound             = "KIND_NOT_FOUND"
	CodeSchemaInvalid            = "SCHEMA_INVALID"
	CodeSchemaValidationFailed   = "SCHEMA_VALIDATION_FAILED"
	CodeSchemaExternalRefBlocked = "SCHEMA_EXTERNAL_REF_BLOCKED"

	CodeDefInvalid            = "DEF_INVALID"
	CodeDefAlreadyExists      = "DEF_ALREADY_EXISTS"
	CodeDefNotFound           = "DEF_NOT_FOUND"
	CodeDefMissingKindVersion = "DEF_MISSING_KIND_VERSION"

	CodeRefMalformed      = "REF_MALFORMED"
	CodeRefInvalidVersion = "REF_INVALID_VERSION"
	CodeRefNotFound       = "REF_NOT_FOUND"
	CodeRefWrongKind      = "REF_WRONG_KIND"
	CodeRefWrongVersion   = "REF_WRONG_VERSION"
	CodeGraphCycle        = "GRAPH_CYCLE_DETECTED"
	CodeConstraintViolation = "CONSTRAINT_VIOLATION"

	CodeOverlayInvalid              = "OVERLAY_INVALID"
	// CodeOverlayStackingNotSupported is retained for backward compatibility; v1 allows ordered per-target stacking.
	CodeOverlayStackingNotSupported = "OVERLAY_STACKING_NOT_SUPPORTED"
	CodeOverlayDuplicate            = "OVERLAY_DUPLICATE"
	CodeOverlayTargetMismatch       = "OVERLAY_TARGET_MISMATCH"
	CodeOverlayScopeMismatch        = "OVERLAY_SCOPE_MISMATCH"
	CodeOverlayPathNotAllowed       = "OVERLAY_PATH_NOT_ALLOWED"
	CodeOverlayUnsupportedOp        = "OVERLAY_UNSUPPORTED_OP"
	CodeOverlayAddNotAllowed        = "OVERLAY_ADD_NOT_ALLOWED"
	CodeOverlayArrayNotAllowed      = "OVERLAY_ARRAY_NOT_ALLOWED"
	CodeOverlayDeletionNotAllowed   = "OVERLAY_DELETION_NOT_ALLOWED"
	CodeOverlayEmptyChanges         = "OVERLAY_EMPTY_CHANGES"
	CodeOverlayConstraintViolation  = "OVERLAY_CONSTRAINT_VIOLATION"
	CodeOverlayTypeMismatch         = "OVERLAY_TYPE_MISMATCH"
)

// Error is a structured engine error carrying a stable code, artifact, and path.
type Error struct {
	Code     string `json:"code"`
	Artifact string `json:"artifact,omitempty"`
	Path     string `json:"path,omitempty"`
	Message  string `json:"message"`
	Cause    error  `json:"-"`
}

func (e *Error) Error() string {
	switch {
	case e.Artifact != "" && e.Path != "":
		return fmt.Sprintf("[%s] %s (%s): %s", e.Code, e.Artifact, e.Path, e.Message)
	case e.Artifact != "":
		return fmt.Sprintf("[%s] %s: %s", e.Code, e.Artifact, e.Message)
	case e.Path != "":
		return fmt.Sprintf("[%s] (%s): %s", e.Code, e.Path, e.Message)
	default:
		return fmt.Sprintf("[%s] %s", e.Code, e.Message)
	}
}

func (e *Error) Unwrap() error {
	return e.Cause
}

func newError(code, artifact, path, msg string) *Error {
	return &Error{
		Code:     code,
		Artifact: artifact,
		Path:     path,
		Message:  msg,
	}
}

func wrapError(code, artifact, path, msg string, cause error) *Error {
	return &Error{
		Code:     code,
		Artifact: artifact,
		Path:     path,
		Message:  msg,
		Cause:    cause,
	}
}

// HasCode reports whether err or any wrapped error is an *Error with the given code.
func HasCode(err error, code string) bool {
	var e *Error
	if errors.As(err, &e) {
		return e.Code == code
	}
	return false
}
