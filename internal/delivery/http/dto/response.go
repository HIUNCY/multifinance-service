package dto

import (
	"errors"
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/hiuncy/multifinance-service/internal/domain"
)

// APIResponse is the standard JSON envelope returned by all HTTP endpoints.
type APIResponse struct {
	Success bool   `json:"success"`
	Message string `json:"message,omitempty"`
	Data    any    `json:"data,omitempty"`
	Meta    any    `json:"meta,omitempty"`
}

// PaginationMeta provides standard pagination metadata for list endpoints.
type PaginationMeta struct {
	Page       int   `json:"page"`
	PageSize   int   `json:"page_size"`
	TotalItems int64 `json:"total_items"`
	TotalPages int64 `json:"total_pages"`
}

// Success writes a standardized successful JSON response.
func Success(c *gin.Context, statusCode int, message string, data any) {
	c.JSON(statusCode, APIResponse{
		Success: true,
		Message: message,
		Data:    data,
	})
}

// SuccessWithMeta writes a standardized successful JSON response with pagination or extra metadata.
func SuccessWithMeta(c *gin.Context, statusCode int, message string, data any, meta any) {
	c.JSON(statusCode, APIResponse{
		Success: true,
		Message: message,
		Data:    data,
		Meta:    meta,
	})
}

// Error writes a sanitized error JSON response.
func Error(c *gin.Context, statusCode int, message string) {
	c.JSON(statusCode, APIResponse{
		Success: false,
		Message: message,
	})
}

// HandleDomainError maps a domain error into a sanitized HTTP status code and response body.
func HandleDomainError(c *gin.Context, err error) {
	status, msg := MapDomainError(err)
	Error(c, status, msg)
}

// MapDomainError translates sentinel domain errors into safe HTTP status codes and client messages.
// Unknown internal errors always map to a generic 500 message (OWASP A05).
func MapDomainError(err error) (int, string) {
	if err == nil {
		return http.StatusOK, ""
	}

	var validationErr *domain.ValidationError
	if errors.As(err, &validationErr) {
		return http.StatusBadRequest, validationErr.Error()
	}

	switch {
	case errors.Is(err, domain.ErrInvalidInput):
		return http.StatusBadRequest, "invalid request payload"
	case errors.Is(err, domain.ErrInvalidTenor):
		return http.StatusBadRequest, "invalid tenor: allowed values are 1, 2, 3, or 6 months"
	case errors.Is(err, domain.ErrInvalidCredentials):
		return http.StatusUnauthorized, "invalid email or password"
	case errors.Is(err, domain.ErrUnauthorized):
		return http.StatusUnauthorized, "unauthorized"
	case errors.Is(err, domain.ErrForbidden):
		return http.StatusForbidden, "access denied"
	case errors.Is(err, domain.ErrNotFound):
		return http.StatusNotFound, "resource not found"
	case errors.Is(err, domain.ErrDuplicateIdempotencyKey):
		return http.StatusConflict, "duplicate idempotency key"
	case errors.Is(err, domain.ErrInstallmentAlreadyPaid):
		return http.StatusConflict, "installment already paid"
	case errors.Is(err, domain.ErrContractAlreadyPaidOff):
		return http.StatusConflict, "contract already paid off"
	case errors.Is(err, domain.ErrConflict):
		return http.StatusConflict, "resource conflict"
	case errors.Is(err, domain.ErrInsufficientLimit):
		return http.StatusUnprocessableEntity, "insufficient credit limit"
	default:
		return http.StatusInternalServerError, "internal server error"
	}
}
