package apperrors

import (
	"errors"
	"fmt"
)

type Error struct {
	Status  int
	Code    string
	Message string
	Details any
}

func (e *Error) Error() string {
	return fmt.Sprintf("%s: %s", e.Code, e.Message)
}

func New(status int, code, message string) *Error {
	return &Error{Status: status, Code: code, Message: message}
}

func WithDetails(err *Error, details any) *Error {
	copy := *err
	copy.Details = details
	return &copy
}

func As(err error) (*Error, bool) {
	var target *Error
	ok := errors.As(err, &target)
	return target, ok
}

var (
	ErrNotFound       = New(404, "NOT_FOUND", "The requested item does not exist.")
	ErrForbidden      = New(403, "FORBIDDEN", "This credential cannot perform that action.")
	ErrInvalid        = New(422, "VALIDATION_ERROR", "The request contains invalid data.")
	ErrConflict       = New(409, "CONFLICT", "The item changed since it was read.")
	ErrUnauthorized   = New(401, "UNAUTHORIZED", "A valid local credential is required.")
	ErrLocked         = New(423, "PROFILE_LOCKED", "Unlock the local profile before using the service.")
	ErrBackupRequired = New(409, "BACKUP_CHOICE_REQUIRED", "Choose whether to create a backup before enabling complete access.")
)
