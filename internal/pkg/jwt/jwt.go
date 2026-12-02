package jwt

import (
	"errors"
	"fmt"
	"time"

	gojwt "github.com/golang-jwt/jwt/v5"

	"github.com/hiuncy/multifinance-service/internal/domain"
)

// Claims represents the signed JWT payload used for authentication and RBAC/IDOR checks.
type Claims struct {
	UserID     uint64      `json:"uid"`
	CustomerID uint64      `json:"cid,omitempty"`
	Role       domain.Role `json:"role"`
	gojwt.RegisteredClaims
}

// Manager issues and verifies HS256 JWT access tokens.
type Manager struct {
	secret []byte
	issuer string
	ttl    time.Duration
}

// NewManager creates a JWT Manager enforcing a minimum 32-byte signing secret.
func NewManager(secret, issuer string, ttl time.Duration) (*Manager, error) {
	if len(secret) < 32 {
		return nil, errors.New("jwt secret must be at least 32 bytes")
	}
	if issuer == "" {
		return nil, errors.New("jwt issuer must not be empty")
	}
	if ttl <= 0 {
		return nil, errors.New("jwt ttl must be > 0")
	}
	return &Manager{
		secret: []byte(secret),
		issuer: issuer,
		ttl:    ttl,
	}, nil
}

// GenerateToken creates a signed HS256 JWT access token and returns the token string and TTL in seconds.
func (m *Manager) GenerateToken(userID, customerID uint64, role domain.Role) (string, int64, error) {
	if userID == 0 {
		return "", 0, errors.New("user id must be > 0")
	}
	if !role.IsValid() {
		return "", 0, fmt.Errorf("invalid role %q", role)
	}

	now := time.Now().UTC()
	claims := Claims{
		UserID:     userID,
		CustomerID: customerID,
		Role:       role,
		RegisteredClaims: gojwt.RegisteredClaims{
			Issuer:    m.issuer,
			Subject:   fmt.Sprintf("%d", userID),
			IssuedAt:  gojwt.NewNumericDate(now),
			NotBefore: gojwt.NewNumericDate(now),
			ExpiresAt: gojwt.NewNumericDate(now.Add(m.ttl)),
		},
	}

	token := gojwt.NewWithClaims(gojwt.SigningMethodHS256, claims)
	signed, err := token.SignedString(m.secret)
	if err != nil {
		return "", 0, fmt.Errorf("sign jwt: %w", err)
	}
	return signed, int64(m.ttl.Seconds()), nil
}

// VerifyToken validates signature, HS256 algorithm (anti algorithm-confusion), issuer, and expiration.
func (m *Manager) VerifyToken(tokenString string) (*Claims, error) {
	if tokenString == "" {
		return nil, domain.ErrUnauthorized
	}

	claims := &Claims{}
	parsed, err := gojwt.ParseWithClaims(
		tokenString,
		claims,
		func(token *gojwt.Token) (any, error) {
			if token.Method != gojwt.SigningMethodHS256 {
				return nil, fmt.Errorf("unexpected signing method: %v", token.Header["alg"])
			}
			return m.secret, nil
		},
		gojwt.WithValidMethods([]string{gojwt.SigningMethodHS256.Alg()}),
		gojwt.WithIssuer(m.issuer),
		gojwt.WithExpirationRequired(),
	)
	if err != nil || !parsed.Valid {
		return nil, domain.ErrUnauthorized
	}
	if claims.UserID == 0 || !claims.Role.IsValid() {
		return nil, domain.ErrUnauthorized
	}
	return claims, nil
}
