package domain

import (
	"errors"
	"fmt"
)

// Sentinel domain errors shared across usecase, repository, and delivery layers.
var (
	ErrNotFound                = errors.New("resource not found")
	ErrConflict                = errors.New("resource conflict")
	ErrUnauthorized            = errors.New("unauthorized")
	ErrForbidden               = errors.New("forbidden")
	ErrInvalidInput            = errors.New("invalid input")
	ErrInsufficientLimit       = errors.New("insufficient credit limit")
	ErrInvalidTenor            = errors.New("invalid tenor")
	ErrDuplicateIdempotencyKey = errors.New("duplicate idempotency key")
	ErrInvalidCredentials      = errors.New("invalid credentials")
	ErrInstallmentAlreadyPaid  = errors.New("installment already paid")
	ErrContractAlreadyPaidOff  = errors.New("contract already paid off")
)

// ValidationError wraps ErrInvalidInput with field-level context for clean API responses.
type ValidationError struct {
	Field   string
	Message string
}

func (e *ValidationError) Error() string {
	if e.Field == "" {
		return e.Message
	}
	return fmt.Sprintf("%s: %s", e.Field, e.Message)
}

func (e *ValidationError) Unwrap() error {
	return ErrInvalidInput
}

// NewValidationError builds a field-specific validation error matching ErrInvalidInput.
func NewValidationError(field, message string) error {
	return &ValidationError{
		Field:   field,
		Message: message,
	}
}
