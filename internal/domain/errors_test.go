package domain

import (
	"errors"
	"testing"
)

func TestValidationError_UnwrapAndMessage(t *testing.T) {
	err := NewValidationError("otr", "must be greater than 0")
	if !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("expected ValidationError to match ErrInvalidInput via errors.Is")
	}
	if got, want := err.Error(), "otr: must be greater than 0"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}

	errNoField := NewValidationError("", "invalid payload")
	if got, want := errNoField.Error(), "invalid payload"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}
