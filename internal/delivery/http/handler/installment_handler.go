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
//
// @Summary      Catat pembayaran cicilan & pulihkan limit pro-rata
// @Description  Mencatat pembayaran cicilan berurutan (`1 -> 2 -> ... -> tenor_months`) dan secara atomik mengurangi `customers.total_used_limit` sebesar `principal_paid` (`interest_paid` tidak memulihkan limit). Cicilan terakhir wajib melunasi tepat sisa pokok (`remaining_principal`) sehingga kontrak menjadi `PAID_OFF`. Wajib menyertakan header `Idempotency-Key`.
// @Tags         Installments
// @Accept       json
// @Produce      json
// @Security     BearerAuth
// @Param        contract_number  path      string                     true  "Nomor kontrak pembiayaan"
// @Param        Idempotency-Key  header    string                     true  "Kunci idempoten unik (maks 128 karakter)"  example(pay-budi-20261202-inst-1)
// @Param        request          body      dto.PayInstallmentRequest  true  "Payload pembayaran cicilan"
// @Success      201              {object}  dto.SwaggerPayInstallmentEnvelope
// @Success      200              {object}  dto.SwaggerPayInstallmentEnvelope  "Idempotent replay (disertai header Idempotency-Replayed: true)"
// @Failure      400              {object}  dto.SwaggerErrorResponse           "Urutan cicilan salah, overpayment, atau cicilan akhir tidak tepat melunasi sisa pokok"
// @Failure      401              {object}  dto.SwaggerErrorResponse
// @Failure      403              {object}  dto.SwaggerErrorResponse
// @Failure      404              {object}  dto.SwaggerErrorResponse
// @Failure      409              {object}  dto.SwaggerErrorResponse           "Cicilan sudah dibayar, kontrak sudah PAID_OFF, atau konflik Idempotency-Key"
// @Router       /api/v1/transactions/{contract_number}/installments [post]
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
//
// @Summary      Ringkasan pelunasan & riwayat pembayaran cicilan
// @Description  Menampilkan status kontrak (`ACTIVE`/`PAID_OFF`), jumlah cicilan terbayar/tersisa, sisa pokok (`remaining_principal`), dan daftar riwayat pembayaran cicilan. Role `CUSTOMER` hanya dapat mengakses kontrak sendiri (anti-IDOR).
// @Tags         Installments
// @Produce      json
// @Security     BearerAuth
// @Param        contract_number  path      string  true  "Nomor kontrak pembiayaan"
// @Success      200              {object}  dto.SwaggerInstallmentSummaryEnvelope
// @Failure      400              {object}  dto.SwaggerErrorResponse
// @Failure      401              {object}  dto.SwaggerErrorResponse
// @Failure      403              {object}  dto.SwaggerErrorResponse
// @Failure      404              {object}  dto.SwaggerErrorResponse
// @Router       /api/v1/transactions/{contract_number}/installments [get]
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
