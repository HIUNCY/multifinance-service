package dto

import (
	"time"

	"github.com/hiuncy/multifinance-service/internal/domain"
)

// CustomerProfileResponse represents the serialized customer profile returned by HTTP endpoints.
type CustomerProfileResponse struct {
	ID             uint64    `json:"id"`
	UserID         uint64    `json:"user_id"`
	NIK            string    `json:"nik"`
	FullName       string    `json:"full_name"`
	LegalName      string    `json:"legal_name"`
	BirthPlace     string    `json:"birth_place"`
	BirthDate      string    `json:"birth_date"`
	Salary         string    `json:"salary"`
	KTPPhotoURL    *string   `json:"ktp_photo_url,omitempty"`
	SelfiePhotoURL *string   `json:"selfie_photo_url,omitempty"`
	TotalUsedLimit string    `json:"total_used_limit"`
	CreatedAt      time.Time `json:"created_at"`
	UpdatedAt      time.Time `json:"updated_at"`
}

// ToCustomerProfileResponse maps a domain.Customer entity to its HTTP DTO representation.
func ToCustomerProfileResponse(c *domain.Customer) CustomerProfileResponse {
	return CustomerProfileResponse{
		ID:             c.ID,
		UserID:         c.UserID,
		NIK:            c.NIK,
		FullName:       c.FullName,
		LegalName:      c.LegalName,
		BirthPlace:     c.BirthPlace,
		BirthDate:      c.BirthDate.Format("2006-01-02"),
		Salary:         c.Salary.StringFixed(2),
		KTPPhotoURL:    c.KTPPhotoURL,
		SelfiePhotoURL: c.SelfiePhotoURL,
		TotalUsedLimit: c.TotalUsedLimit.StringFixed(2),
		CreatedAt:      c.CreatedAt,
		UpdatedAt:      c.UpdatedAt,
	}
}

// UpdateCustomerRequest defines the JSON payload for PUT /api/v1/customers/:id.
type UpdateCustomerRequest struct {
	FullName       string  `json:"full_name" binding:"required,max=255" example:"Budi Santoso"`
	LegalName      string  `json:"legal_name" binding:"required,max=255" example:"BUDI SANTOSO"`
	BirthPlace     string  `json:"birth_place" binding:"required,max=150" example:"Jakarta"`
	BirthDate      string  `json:"birth_date" binding:"required" example:"1992-05-14"`
	Salary         string  `json:"salary" binding:"required" example:"8500000.00"`
	KTPPhotoURL    *string `json:"ktp_photo_url,omitempty" binding:"omitempty,max=512"`
	SelfiePhotoURL *string `json:"selfie_photo_url,omitempty" binding:"omitempty,max=512"`
}

// UploadDocumentResponse defines the JSON payload returned by POST /api/v1/customers/:id/documents.
type UploadDocumentResponse struct {
	CustomerID uint64              `json:"customer_id"`
	Type       domain.DocumentType `json:"type"`
	URL        string              `json:"url"`
}

// TenorLimitItemRequest defines one tenor ceiling item in PUT /api/v1/customers/:id/limits.
type TenorLimitItemRequest struct {
	TenorMonths uint8  `json:"tenor_months" binding:"required,oneof=1 2 3 6" example:"2"`
	LimitAmount string `json:"limit_amount" binding:"required" example:"250000.00"`
}

// SetCustomerLimitsRequest defines the JSON payload for PUT /api/v1/customers/:id/limits.
type SetCustomerLimitsRequest struct {
	Limits []TenorLimitItemRequest `json:"limits" binding:"required,min=1,max=4,dive"`
}

// TenorLimitResponse represents one tenor's base ceiling and computed available limit.
type TenorLimitResponse struct {
	TenorMonths    uint8  `json:"tenor_months"`
	LimitAmount    string `json:"limit_amount"`
	AvailableLimit string `json:"available_limit"`
}

// CustomerLimitsResponse defines the JSON payload for GET/PUT /api/v1/customers/:id/limits.
type CustomerLimitsResponse struct {
	CustomerID     uint64               `json:"customer_id"`
	TotalUsedLimit string               `json:"total_used_limit"`
	Tenors         []TenorLimitResponse `json:"tenors"`
}

// ToCustomerLimitsResponse maps domain.CustomerLimitSummary to its HTTP DTO representation.
func ToCustomerLimitsResponse(s *domain.CustomerLimitSummary) CustomerLimitsResponse {
	tenors := make([]TenorLimitResponse, 0, len(s.Tenors))
	for _, t := range s.Tenors {
		tenors = append(tenors, TenorLimitResponse{
			TenorMonths:    t.TenorMonths,
			LimitAmount:    t.LimitAmount.StringFixed(2),
			AvailableLimit: t.AvailableLimit.StringFixed(2),
		})
	}
	return CustomerLimitsResponse{
		CustomerID:     s.CustomerID,
		TotalUsedLimit: s.TotalUsedLimit.StringFixed(2),
		Tenors:         tenors,
	}
}
