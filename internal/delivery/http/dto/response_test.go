package dto

import (
	"errors"
	"fmt"
	"net/http"
	"testing"

	"github.com/hiuncy/multifinance-service/internal/domain"
)

func TestMapDomainError(t *testing.T) {
	tests := []struct {
		name       string
		err        error
		wantStatus int
		wantMsg    string
	}{
		{
			name:       "validation error preserves safe field message",
			err:        domain.NewValidationError("otr", "must be greater than 0"),
			wantStatus: http.StatusBadRequest,
			wantMsg:    "otr: must be greater than 0",
		},
		{
			name:       "wrapped invalid input",
			err:        fmt.Errorf("parse body: %w", domain.ErrInvalidInput),
			wantStatus: http.StatusBadRequest,
			wantMsg:    "invalid request payload",
		},
		{
			name:       "invalid tenor",
			err:        domain.ErrInvalidTenor,
			wantStatus: http.StatusBadRequest,
			wantMsg:    "invalid tenor: allowed values are 1, 2, 3, or 6 months",
		},
		{
			name:       "invalid credentials",
			err:        domain.ErrInvalidCredentials,
			wantStatus: http.StatusUnauthorized,
			wantMsg:    "invalid email or password",
		},
		{
			name:       "unauthorized",
			err:        domain.ErrUnauthorized,
			wantStatus: http.StatusUnauthorized,
			wantMsg:    "unauthorized",
		},
		{
			name:       "forbidden",
			err:        domain.ErrForbidden,
			wantStatus: http.StatusForbidden,
			wantMsg:    "access denied",
		},
		{
			name:       "not found",
			err:        domain.ErrNotFound,
			wantStatus: http.StatusNotFound,
			wantMsg:    "resource not found",
		},
		{
			name:       "duplicate idempotency key",
			err:        domain.ErrDuplicateIdempotencyKey,
			wantStatus: http.StatusConflict,
			wantMsg:    "duplicate idempotency key",
		},
		{
			name:       "installment already paid",
			err:        domain.ErrInstallmentAlreadyPaid,
			wantStatus: http.StatusConflict,
			wantMsg:    "installment already paid",
		},
		{
			name:       "contract already paid off",
			err:        domain.ErrContractAlreadyPaidOff,
			wantStatus: http.StatusConflict,
			wantMsg:    "contract already paid off",
		},
		{
			name:       "insufficient limit",
			err:        domain.ErrInsufficientLimit,
			wantStatus: http.StatusUnprocessableEntity,
			wantMsg:    "insufficient credit limit",
		},
		{
			name:       "unknown SQL error is sanitized to 500",
			err:        errors.New("Error 1045: Access denied for user 'root'@'localhost'"),
			wantStatus: http.StatusInternalServerError,
			wantMsg:    "internal server error",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			status, msg := MapDomainError(tc.err)
			if status != tc.wantStatus {
				t.Errorf("status = %d, want %d", status, tc.wantStatus)
			}
			if msg != tc.wantMsg {
				t.Errorf("msg = %q, want %q", msg, tc.wantMsg)
			}
		})
	}
}
