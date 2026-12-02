package handler

import (
	"net/http"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"

	"github.com/hiuncy/multifinance-service/internal/delivery/http/dto"
	"github.com/hiuncy/multifinance-service/internal/delivery/http/middleware"
	"github.com/hiuncy/multifinance-service/internal/usecase"
)

const idempotencyKeyHeader = "Idempotency-Key"

// TransactionHandler handles HTTP endpoints for financing transactions (/api/v1/transactions).
type TransactionHandler struct {
	txService usecase.TransactionService
}

// NewTransactionHandler constructs a TransactionHandler.
func NewTransactionHandler(txService usecase.TransactionService) *TransactionHandler {
	return &TransactionHandler{txService: txService}
}

// Create handles POST /api/v1/transactions.
func (h *TransactionHandler) Create(c *gin.Context) {
	auth, ok := middleware.GetAuthContext(c)
	if !ok {
		dto.Error(c, http.StatusUnauthorized, "unauthorized")
		return
	}

	idempotencyKey := strings.TrimSpace(c.GetHeader(idempotencyKeyHeader))
	if idempotencyKey == "" || len(idempotencyKey) > 128 {
		dto.Error(c, http.StatusBadRequest, "Idempotency-Key header is required and must be at most 128 characters")
		return
	}

	var req dto.CreateTransactionRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		dto.Error(c, http.StatusBadRequest, "invalid transaction request payload")
		return
	}

	actor := usecase.ActorContext{
		UserID:     auth.UserID,
		CustomerID: auth.CustomerID,
		Role:       auth.Role,
	}

	out, err := h.txService.CreateTransaction(c.Request.Context(), actor, usecase.CreateTransactionInput{
		IdempotencyKey:    idempotencyKey,
		CustomerID:        req.CustomerID,
		TenorMonths:       req.TenorMonths,
		Channel:           req.Channel,
		OTR:               *req.OTR,
		AdminFee:          *req.AdminFee,
		InstallmentAmount: *req.InstallmentAmount,
		InterestAmount:    *req.InterestAmount,
		AssetName:         req.AssetName,
	})
	if err != nil {
		dto.HandleDomainError(c, err)
		return
	}

	resp := dto.ToTransactionResponse(out.Transaction)
	if out.IdempotentReplay {
		c.Header("Idempotency-Replayed", "true")
		dto.Success(c, http.StatusOK, "transaction replayed idempotently", resp)
		return
	}

	dto.Success(c, http.StatusCreated, "transaction created successfully", resp)
}

// List handles GET /api/v1/transactions?customer_id=&page=&page_size=.
func (h *TransactionHandler) List(c *gin.Context) {
	auth, ok := middleware.GetAuthContext(c)
	if !ok {
		dto.Error(c, http.StatusUnauthorized, "unauthorized")
		return
	}

	var customerID uint64
	if rawCID := strings.TrimSpace(c.Query("customer_id")); rawCID != "" {
		parsed, err := strconv.ParseUint(rawCID, 10, 64)
		if err != nil || parsed == 0 {
			dto.Error(c, http.StatusBadRequest, "customer_id: must be a positive integer")
			return
		}
		customerID = parsed
	}

	page, ok := parseOptionalPositiveInt(c, "page", 1)
	if !ok {
		return
	}
	pageSize, ok := parseOptionalPositiveInt(c, "page_size", 20)
	if !ok {
		return
	}

	actor := usecase.ActorContext{
		UserID:     auth.UserID,
		CustomerID: auth.CustomerID,
		Role:       auth.Role,
	}

	out, err := h.txService.ListByCustomer(c.Request.Context(), actor, customerID, page, pageSize)
	if err != nil {
		dto.HandleDomainError(c, err)
		return
	}

	items := make([]dto.TransactionResponse, 0, len(out.Items))
	for i := range out.Items {
		items = append(items, dto.ToTransactionResponse(&out.Items[i]))
	}

	dto.SuccessWithMeta(c, http.StatusOK, "transactions retrieved", items, dto.PaginationMeta{
		Page:       out.Page,
		PageSize:   out.PageSize,
		TotalItems: out.TotalItems,
		TotalPages: out.TotalPages,
	})
}

// GetByContractNumber handles GET /api/v1/transactions/:contract_number.
func (h *TransactionHandler) GetByContractNumber(c *gin.Context) {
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

	tx, err := h.txService.GetByContractNumber(c.Request.Context(), actor, contractNumber)
	if err != nil {
		dto.HandleDomainError(c, err)
		return
	}

	dto.Success(c, http.StatusOK, "transaction retrieved", dto.ToTransactionResponse(tx))
}

func parseOptionalPositiveInt(c *gin.Context, key string, fallback int) (int, bool) {
	raw := strings.TrimSpace(c.Query(key))
	if raw == "" {
		return fallback, true
	}
	val, err := strconv.Atoi(raw)
	if err != nil || val <= 0 {
		dto.Error(c, http.StatusBadRequest, key+": must be a positive integer")
		return 0, false
	}
	return val, true
}
