package jwt

import (
	"errors"
	"testing"
	"time"

	gojwt "github.com/golang-jwt/jwt/v5"

	"github.com/hiuncy/multifinance-service/internal/domain"
)

const (
	testSecret = "test-jwt-secret-key-minimum-32-characters-long"
	testIssuer = "xyz-multifinance-service"
)

func TestManager_GenerateAndVerify(t *testing.T) {
	mgr, err := NewManager(testSecret, testIssuer, time.Hour)
	if err != nil {
		t.Fatalf("NewManager: %v", err)
	}

	token, expiresIn, err := mgr.GenerateToken(3, 1, domain.RoleCustomer)
	if err != nil {
		t.Fatalf("GenerateToken: %v", err)
	}
	if expiresIn != 3600 {
		t.Errorf("expiresIn = %d, want 3600", expiresIn)
	}

	claims, err := mgr.VerifyToken(token)
	if err != nil {
		t.Fatalf("VerifyToken: %v", err)
	}
	if claims.UserID != 3 || claims.CustomerID != 1 || claims.Role != domain.RoleCustomer {
		t.Errorf("unexpected claims: %+v", claims)
	}
}

func TestManager_VerifyRejectsInvalidTokens(t *testing.T) {
	mgr, err := NewManager(testSecret, testIssuer, time.Hour)
	if err != nil {
		t.Fatalf("NewManager: %v", err)
	}

	// Expired token
	expiredClaims := Claims{
		UserID: 1,
		Role:   domain.RoleAdmin,
		RegisteredClaims: gojwt.RegisteredClaims{
			Issuer:    testIssuer,
			ExpiresAt: gojwt.NewNumericDate(time.Now().Add(-10 * time.Minute)),
		},
	}
	expiredToken, _ := gojwt.NewWithClaims(gojwt.SigningMethodHS256, expiredClaims).SignedString([]byte(testSecret))

	// Wrong signing algorithm (HS384 instead of HS256 — algorithm confusion guard)
	hs384Claims := Claims{
		UserID: 1,
		Role:   domain.RoleAdmin,
		RegisteredClaims: gojwt.RegisteredClaims{
			Issuer:    testIssuer,
			ExpiresAt: gojwt.NewNumericDate(time.Now().Add(time.Hour)),
		},
	}
	hs384Token, _ := gojwt.NewWithClaims(gojwt.SigningMethodHS384, hs384Claims).SignedString([]byte(testSecret))

	// Wrong secret
	otherMgr, _ := NewManager("another-secret-key-minimum-32-characters-long", testIssuer, time.Hour)
	wrongSigToken, _, _ := otherMgr.GenerateToken(1, 0, domain.RoleAdmin)

	// Wrong issuer
	wrongIssMgr, _ := NewManager(testSecret, "other-issuer", time.Hour)
	wrongIssToken, _, _ := wrongIssMgr.GenerateToken(1, 0, domain.RoleAdmin)

	// Unsigned / alg:none token
	noneToken, _ := gojwt.NewWithClaims(gojwt.SigningMethodNone, hs384Claims).SignedString(gojwt.UnsafeAllowNoneSignatureType)

	cases := []struct {
		name  string
		token string
	}{
		{name: "empty token", token: ""},
		{name: "malformed token", token: "not.a.jwt"},
		{name: "expired token", token: expiredToken},
		{name: "wrong algorithm HS384", token: hs384Token},
		{name: "alg none attack", token: noneToken},
		{name: "wrong signature", token: wrongSigToken},
		{name: "wrong issuer", token: wrongIssToken},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := mgr.VerifyToken(tc.token); !errors.Is(err, domain.ErrUnauthorized) {
				t.Errorf("expected ErrUnauthorized, got %v", err)
			}
		})
	}
}

func TestNewManager_Validation(t *testing.T) {
	if _, err := NewManager("short", testIssuer, time.Hour); err == nil {
		t.Error("expected error for short secret")
	}
	if _, err := NewManager(testSecret, "", time.Hour); err == nil {
		t.Error("expected error for empty issuer")
	}
	if _, err := NewManager(testSecret, testIssuer, 0); err == nil {
		t.Error("expected error for non-positive ttl")
	}
}
