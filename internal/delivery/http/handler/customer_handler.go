package handler

import (
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/shopspring/decimal"

	"github.com/hiuncy/multifinance-service/internal/delivery/http/dto"
	"github.com/hiuncy/multifinance-service/internal/delivery/http/middleware"
	"github.com/hiuncy/multifinance-service/internal/domain"
	"github.com/hiuncy/multifinance-service/internal/usecase"
)

// CustomerHandler handles HTTP endpoints for customer profiles, document uploads, and credit limits.
type CustomerHandler struct {
	customerService usecase.CustomerService
}

// NewCustomerHandler constructs a CustomerHandler.
func NewCustomerHandler(customerService usecase.CustomerService) *CustomerHandler {
	return &CustomerHandler{customerService: customerService}
}

// GetProfile handles GET /api/v1/customers/:id.
func (h *CustomerHandler) GetProfile(c *gin.Context) {
	customerID, ok := parseCustomerIDParam(c)
	if !ok {
		return
	}

	auth, ok := middleware.GetAuthContext(c)
	if !ok {
		dto.Error(c, http.StatusUnauthorized, "unauthorized")
		return
	}

	customer, err := h.customerService.GetProfile(c.Request.Context(), customerID, auth.Role)
	if err != nil {
		dto.HandleDomainError(c, err)
		return
	}

	dto.Success(c, http.StatusOK, "customer profile retrieved", dto.ToCustomerProfileResponse(customer))
}

// UpdateProfile handles PUT /api/v1/customers/:id.
func (h *CustomerHandler) UpdateProfile(c *gin.Context) {
	customerID, ok := parseCustomerIDParam(c)
	if !ok {
		return
	}

	var req dto.UpdateCustomerRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		dto.Error(c, http.StatusBadRequest, "invalid customer profile payload")
		return
	}

	birthDate, err := time.Parse("2006-01-02", req.BirthDate)
	if err != nil {
		dto.Error(c, http.StatusBadRequest, "birth_date: must use YYYY-MM-DD format")
		return
	}

	salary, err := decimal.NewFromString(req.Salary)
	if err != nil {
		dto.Error(c, http.StatusBadRequest, "salary: must be a valid decimal number")
		return
	}

	updated, err := h.customerService.UpdateProfile(c.Request.Context(), customerID, usecase.UpdateCustomerProfileInput{
		FullName:       req.FullName,
		LegalName:      req.LegalName,
		BirthPlace:     req.BirthPlace,
		BirthDate:      birthDate,
		Salary:         salary,
		KTPPhotoURL:    req.KTPPhotoURL,
		SelfiePhotoURL: req.SelfiePhotoURL,
	})
	if err != nil {
		dto.HandleDomainError(c, err)
		return
	}

	dto.Success(c, http.StatusOK, "customer profile updated", dto.ToCustomerProfileResponse(updated))
}

// UploadDocument handles POST /api/v1/customers/:id/documents (multipart/form-data: type=ktp|selfie, file=<binary>).
func (h *CustomerHandler) UploadDocument(c *gin.Context) {
	customerID, ok := parseCustomerIDParam(c)
	if !ok {
		return
	}

	fileHeader, err := c.FormFile("file")
	if err != nil {
		var maxBytesErr *http.MaxBytesError
		if errors.As(err, &maxBytesErr) {
			dto.Error(c, http.StatusRequestEntityTooLarge, "request body too large")
			return
		}
		dto.Error(c, http.StatusBadRequest, "file: multipart file field is required")
		return
	}

	docType := domain.DocumentType(strings.ToLower(strings.TrimSpace(c.PostForm("type"))))
	if !docType.IsValid() {
		dto.Error(c, http.StatusBadRequest, "type: must be ktp or selfie")
		return
	}

	file, err := fileHeader.Open()
	if err != nil {
		dto.Error(c, http.StatusBadRequest, "unable to read uploaded file")
		return
	}
	defer func() { _ = file.Close() }()

	savedURL, err := h.customerService.UploadDocument(c.Request.Context(), customerID, docType, file)
	if err != nil {
		dto.HandleDomainError(c, err)
		return
	}

	dto.Success(c, http.StatusOK, "document uploaded successfully", dto.UploadDocumentResponse{
		CustomerID: customerID,
		Type:       docType,
		URL:        savedURL,
	})
}

// GetLimits handles GET /api/v1/customers/:id/limits.
func (h *CustomerHandler) GetLimits(c *gin.Context) {
	customerID, ok := parseCustomerIDParam(c)
	if !ok {
		return
	}

	summary, err := h.customerService.GetLimits(c.Request.Context(), customerID)
	if err != nil {
		dto.HandleDomainError(c, err)
		return
	}

	dto.Success(c, http.StatusOK, "customer limits retrieved", dto.ToCustomerLimitsResponse(summary))
}

// SetLimits handles PUT /api/v1/customers/:id/limits (ADMIN only).
func (h *CustomerHandler) SetLimits(c *gin.Context) {
	customerID, ok := parseCustomerIDParam(c)
	if !ok {
		return
	}

	var req dto.SetCustomerLimitsRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		dto.Error(c, http.StatusBadRequest, "invalid limits payload")
		return
	}

	items := make([]usecase.SetTenorLimitInput, 0, len(req.Limits))
	for _, lim := range req.Limits {
		amount, err := decimal.NewFromString(lim.LimitAmount)
		if err != nil {
			dto.Error(c, http.StatusBadRequest, "limit_amount: must be a valid decimal number")
			return
		}
		items = append(items, usecase.SetTenorLimitInput{
			TenorMonths: lim.TenorMonths,
			LimitAmount: amount,
		})
	}

	summary, err := h.customerService.SetLimits(c.Request.Context(), customerID, items)
	if err != nil {
		dto.HandleDomainError(c, err)
		return
	}

	dto.Success(c, http.StatusOK, "customer limits updated", dto.ToCustomerLimitsResponse(summary))
}

func parseCustomerIDParam(c *gin.Context) (uint64, bool) {
	id, err := strconv.ParseUint(c.Param("id"), 10, 64)
	if err != nil || id == 0 {
		dto.Error(c, http.StatusBadRequest, "invalid customer id")
		return 0, false
	}
	return id, true
}
