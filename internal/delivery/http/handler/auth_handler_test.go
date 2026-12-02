package handler

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"

	"github.com/hiuncy/multifinance-service/internal/delivery/http/dto"
	"github.com/hiuncy/multifinance-service/internal/domain"
	"github.com/hiuncy/multifinance-service/internal/usecase"
)

type stubAuthService struct {
	registerFn func(ctx context.Context, input usecase.RegisterInput) (*usecase.RegisterOutput, error)
	loginFn    func(ctx context.Context, email, password string) (*usecase.LoginOutput, error)
}

func (s *stubAuthService) Register(ctx context.Context, input usecase.RegisterInput) (*usecase.RegisterOutput, error) {
	return s.registerFn(ctx, input)
}

func (s *stubAuthService) Login(ctx context.Context, email, password string) (*usecase.LoginOutput, error) {
	return s.loginFn(ctx, email, password)
}

func setupAuthTestRouter(svc usecase.AuthService) *gin.Engine {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	h := NewAuthHandler(svc)
	r.POST("/api/v1/auth/register", h.Register)
	r.POST("/api/v1/auth/login", h.Login)
	return r
}

func TestAuthHandler_Register(t *testing.T) {
	r := setupAuthTestRouter(&stubAuthService{
		registerFn: func(_ context.Context, input usecase.RegisterInput) (*usecase.RegisterOutput, error) {
			return &usecase.RegisterOutput{
				UserID:     10,
				CustomerID: 5,
				Email:      input.Email,
				Role:       domain.RoleCustomer,
				FullName:   input.FullName,
			}, nil
		},
	})

	payload := `{
		"email": "new@example.com",
		"password": "Password123!",
		"nik": "3171011405920099",
		"full_name": "Siti",
		"legal_name": "SITI AMINAH",
		"birth_place": "Surabaya",
		"birth_date": "1995-08-17",
		"salary": "9500000.00"
	}`

	req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/register", bytes.NewBufferString(payload))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)

	if rec.Code != http.StatusCreated {
		t.Fatalf("status = %d, want %d; body=%s", rec.Code, http.StatusCreated, rec.Body.String())
	}

	var resp dto.APIResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("unmarshal response: %v", err)
	}
	if !resp.Success {
		t.Errorf("expected success=true")
	}

	// Bad birth_date format -> 400
	badDate := `{
		"email": "new@example.com",
		"password": "Password123!",
		"nik": "3171011405920099",
		"full_name": "Siti",
		"legal_name": "SITI AMINAH",
		"birth_place": "Surabaya",
		"birth_date": "17-08-1995",
		"salary": "9500000.00"
	}`
	req2 := httptest.NewRequest(http.MethodPost, "/api/v1/auth/register", bytes.NewBufferString(badDate))
	req2.Header.Set("Content-Type", "application/json")
	rec2 := httptest.NewRecorder()
	r.ServeHTTP(rec2, req2)
	if rec2.Code != http.StatusBadRequest {
		t.Errorf("expected 400 for invalid birth_date, got %d", rec2.Code)
	}
}

func TestAuthHandler_Login(t *testing.T) {
	r := setupAuthTestRouter(&stubAuthService{
		loginFn: func(_ context.Context, email, password string) (*usecase.LoginOutput, error) {
			if email == "budi@example.com" && password == "Budi@123456" {
				return &usecase.LoginOutput{
					AccessToken: "signed.jwt.token",
					TokenType:   "Bearer",
					ExpiresIn:   86400,
					UserID:      3,
					CustomerID:  1,
					Role:        domain.RoleCustomer,
				}, nil
			}
			return nil, domain.ErrInvalidCredentials
		},
	})

	// Success -> 200
	req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/login", bytes.NewBufferString(`{"email":"budi@example.com","password":"Budi@123456"}`))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200; body=%s", rec.Code, rec.Body.String())
	}

	// Invalid credentials -> 401
	req2 := httptest.NewRequest(http.MethodPost, "/api/v1/auth/login", bytes.NewBufferString(`{"email":"budi@example.com","password":"wrong"}`))
	req2.Header.Set("Content-Type", "application/json")
	rec2 := httptest.NewRecorder()
	r.ServeHTTP(rec2, req2)
	if rec2.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d, want 401; body=%s", rec2.Code, rec2.Body.String())
	}
}
