package handler

import (
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"

	"github.com/hiuncy/multifinance-service/internal/delivery/http/dto"
	"github.com/hiuncy/multifinance-service/internal/delivery/http/middleware"
	"github.com/hiuncy/multifinance-service/internal/usecase"
)

// InstallmentHandler handles HTTP endpoints for sequential installment repayments.
type InstallmentHandler struct {
	installmentService usecase.InstallmentService
}

// NewInstallmentHandler constructs an InstallmentHandler.
func NewInstallmentHandler(installmentService usecase.InstallmentService) *InstallmentHandler {
	return &InstallmentHandler{installmentService: installmentService}
}

// Pay handles POST /api/v1/transactions/:contract_number/installments.
func (h *InstallmentHandler) Pay(c *gin.Context) {
	auth, ok := middleware.GetAuthContext(c)
	if !ok {
		dto.Error(c, http.StatusUnauthorized, "unauthorized")
		return
	}

	contractNumber := strings.TrimSpace(c.Param("contract_number"))
	if contractNumber == "" {
		dto.Error(c, http.StatusBadRequest, "contract_number is required")
		return
	}

	idempotencyKey := strings.TrimSpace(c.GetHeader(idempotencyKeyHeader))
	if idempotencyKey == "" || len(idempotencyKey) > 128 {
		dto.Error(c, http.StatusBadRequest, "Idempotency-Key header is required and must be at most 128 characters")
		return
	}

	var req dto.PayInstallmentRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		dto.Error(c, http.StatusBadRequest, "invalid installment payment payload")
		return
	}

	actor := usecase.ActorContext{
		UserID:     auth.UserID,
		CustomerID: auth.CustomerID,
		Role:       auth.Role,
	}

	out, err := h.installmentService.PayInstallment(c.Request.Context(), actor, usecase.PayInstallmentInput{
		ContractNumber:    contractNumber,
		IdempotencyKey:    idempotencyKey,
		InstallmentNumber: req.InstallmentNumber,
		PrincipalPaid:     *req.PrincipalPaid,
		InterestPaid:      *req.InterestPaid,
	})
	if err != nil {
		dto.HandleDomainError(c, err)
		return
	}

	resp := dto.ToPayInstallmentResponse(out)
	if out.IdempotentReplay {
		c.Header("Idempotency-Replayed", "true")
		dto.Success(c, http.StatusOK, "installment payment replayed idempotently", resp)
		return
	}

	dto.Success(c, http.StatusCreated, "installment payment recorded successfully", resp)
}

// GetSummary handles GET /api/v1/transactions/:contract_number/installments.
func (h *InstallmentHandler) GetSummary(c *gin.Context) {
	auth, ok := middleware.GetAuthContext(c)
	if !ok {
		dto.Error(c, http.StatusUnauthorized, "unauthorized")
		return
	}

	contractNumber := strings.TrimSpace(c.Param("contract_number"))
	if contractNumber == "" {
		dto.Error(c, http.StatusBadRequest, "contract_number is required")
		return
	}

	actor := usecase.ActorContext{
		UserID:     auth.UserID,
		CustomerID: auth.CustomerID,
		Role:       auth.Role,
	}

	summary, err := h.installmentService.GetSummary(c.Request.Context(), actor, contractNumber)
	if err != nil {
		dto.HandleDomainError(c, err)
		return
	}

	dto.Success(c, http.StatusOK, "installment summary retrieved", dto.ToInstallmentSummaryResponse(summary))
}
