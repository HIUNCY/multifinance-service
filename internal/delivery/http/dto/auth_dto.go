package dto

import "github.com/hiuncy/multifinance-service/internal/domain"

// RegisterRequest defines the JSON payload for POST /api/v1/auth/register.
type RegisterRequest struct {
	Email          string  `json:"email" binding:"required,email,max=255"`
	Password       string  `json:"password" binding:"required,min=8,max=72"`
	NIK            string  `json:"nik" binding:"required,len=16,numeric"`
	FullName       string  `json:"full_name" binding:"required,max=255"`
	LegalName      string  `json:"legal_name" binding:"required,max=255"`
	BirthPlace     string  `json:"birth_place" binding:"required,max=150"`
	BirthDate      string  `json:"birth_date" binding:"required"`
	Salary         string  `json:"salary" binding:"required"`
	KTPPhotoURL    *string `json:"ktp_photo_url,omitempty" binding:"omitempty,max=512"`
	SelfiePhotoURL *string `json:"selfie_photo_url,omitempty" binding:"omitempty,max=512"`
}

// RegisterResponse defines the JSON payload returned after successful registration.
type RegisterResponse struct {
	UserID     uint64      `json:"user_id"`
	CustomerID uint64      `json:"customer_id"`
	Email      string      `json:"email"`
	Role       domain.Role `json:"role"`
	FullName   string      `json:"full_name"`
}

// LoginRequest defines the JSON payload for POST /api/v1/auth/login.
type LoginRequest struct {
	Email    string `json:"email" binding:"required,email"`
	Password string `json:"password" binding:"required"`
}

// LoginResponse defines the JSON payload returned after successful authentication.
type LoginResponse struct {
	AccessToken string      `json:"access_token"`
	TokenType   string      `json:"token_type"`
	ExpiresIn   int64       `json:"expires_in"`
	UserID      uint64      `json:"user_id"`
	CustomerID  uint64      `json:"customer_id,omitempty"`
	Role        domain.Role `json:"role"`
}
