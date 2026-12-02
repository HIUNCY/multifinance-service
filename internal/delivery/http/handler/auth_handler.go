package handler

import (
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/shopspring/decimal"

	"github.com/hiuncy/multifinance-service/internal/delivery/http/dto"
	"github.com/hiuncy/multifinance-service/internal/usecase"
)

// AuthHandler handles authentication HTTP endpoints (/api/v1/auth/*).
type AuthHandler struct {
	authService usecase.AuthService
}

// NewAuthHandler constructs an AuthHandler.
func NewAuthHandler(authService usecase.AuthService) *AuthHandler {
	return &AuthHandler{authService: authService}
}

// Register handles POST /api/v1/auth/register.
//
// @Summary      Registrasi akun konsumen baru
// @Description  Membuat akun `users` (role `CUSTOMER`, bcrypt cost 12) dan profil `customers` (NIK terenkripsi AES-256-GCM + HMAC blind index) secara atomik dalam satu transaksi ACID.
// @Tags         Auth
// @Accept       json
// @Produce      json
// @Param        request  body      dto.RegisterRequest          true  "Payload registrasi konsumen"
// @Success      201      {object}  dto.SwaggerRegisterEnvelope
// @Failure      400      {object}  dto.SwaggerErrorResponse
// @Failure      409      {object}  dto.SwaggerErrorResponse
// @Failure      429      {object}  dto.SwaggerErrorResponse
// @Router       /api/v1/auth/register [post]
func (h *AuthHandler) Register(c *gin.Context) {
	var req dto.RegisterRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		dto.Error(c, http.StatusBadRequest, "invalid registration request payload")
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

	out, err := h.authService.Register(c.Request.Context(), usecase.RegisterInput{
		Email:          req.Email,
		Password:       req.Password,
		NIK:            req.NIK,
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

	dto.Success(c, http.StatusCreated, "registration successful", dto.RegisterResponse{
		UserID:     out.UserID,
		CustomerID: out.CustomerID,
		Email:      out.Email,
		Role:       out.Role,
		FullName:   out.FullName,
	})
}

// Login handles POST /api/v1/auth/login.
//
// @Summary      Login & dapatkan JWT Bearer token
// @Description  Mengautentikasi akun (`CUSTOMER`, `PARTNER`, atau `ADMIN`) dan mengembalikan token JWT HS256. Gunakan token pada tombol **Authorize** dengan format `Bearer <access_token>`.
// @Tags         Auth
// @Accept       json
// @Produce      json
// @Param        request  body      dto.LoginRequest          true  "Kredensial login"
// @Success      200      {object}  dto.SwaggerLoginEnvelope
// @Failure      400      {object}  dto.SwaggerErrorResponse
// @Failure      401      {object}  dto.SwaggerErrorResponse
// @Failure      429      {object}  dto.SwaggerErrorResponse
// @Router       /api/v1/auth/login [post]
func (h *AuthHandler) Login(c *gin.Context) {
	var req dto.LoginRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		dto.Error(c, http.StatusBadRequest, "invalid login request payload")
		return
	}

	out, err := h.authService.Login(c.Request.Context(), req.Email, req.Password)
	if err != nil {
		dto.HandleDomainError(c, err)
		return
	}

	dto.Success(c, http.StatusOK, "login successful", dto.LoginResponse{
		AccessToken: out.AccessToken,
		TokenType:   out.TokenType,
		ExpiresIn:   out.ExpiresIn,
		UserID:      out.UserID,
		CustomerID:  out.CustomerID,
		Role:        out.Role,
	})
}
