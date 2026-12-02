package middleware

import (
	"net/http"
	"slices"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"

	"github.com/hiuncy/multifinance-service/internal/delivery/http/dto"
	"github.com/hiuncy/multifinance-service/internal/domain"
	"github.com/hiuncy/multifinance-service/internal/pkg/jwt"
)

const authContextKey = "auth_context"

// TokenVerifier validates a bearer JWT and returns its parsed claims.
type TokenVerifier interface {
	VerifyToken(tokenString string) (*jwt.Claims, error)
}

// AuthContext holds the authenticated actor identity injected into Gin context.
type AuthContext struct {
	UserID     uint64
	CustomerID uint64
	Role       domain.Role
}

// SetAuthContext stores AuthContext in Gin context.
func SetAuthContext(c *gin.Context, auth AuthContext) {
	c.Set(authContextKey, auth)
}

// GetAuthContext retrieves the authenticated actor identity from Gin context.
func GetAuthContext(c *gin.Context) (AuthContext, bool) {
	raw, exists := c.Get(authContextKey)
	if !exists {
		return AuthContext{}, false
	}
	auth, ok := raw.(AuthContext)
	return auth, ok
}

// AuthRequired enforces JWT Bearer authentication (OWASP A01).
func AuthRequired(verifier TokenVerifier) gin.HandlerFunc {
	return func(c *gin.Context) {
		token, ok := extractBearerToken(c.GetHeader("Authorization"))
		if !ok {
			dto.Error(c, http.StatusUnauthorized, "unauthorized")
			c.Abort()
			return
		}

		claims, err := verifier.VerifyToken(token)
		if err != nil {
			dto.Error(c, http.StatusUnauthorized, "unauthorized")
			c.Abort()
			return
		}

		SetAuthContext(c, AuthContext{
			UserID:     claims.UserID,
			CustomerID: claims.CustomerID,
			Role:       claims.Role,
		})
		c.Next()
	}
}

// RequireRoles restricts route access strictly to actors whose role matches allowedRoles (RBAC).
func RequireRoles(allowedRoles ...domain.Role) gin.HandlerFunc {
	return func(c *gin.Context) {
		auth, ok := GetAuthContext(c)
		if !ok {
			dto.Error(c, http.StatusUnauthorized, "unauthorized")
			c.Abort()
			return
		}
		if !slices.Contains(allowedRoles, auth.Role) {
			dto.Error(c, http.StatusForbidden, "access denied")
			c.Abort()
			return
		}
		c.Next()
	}
}

// RequireCustomerAccess enforces ownership checks against the URL path parameter paramName
// to prevent IDOR (OWASP A01):
//   - Actors whose role is in privilegedRoles are permitted for any valid customer ID.
//   - CUSTOMER actors are permitted ONLY when auth.CustomerID matches the target customer ID.
func RequireCustomerAccess(paramName string, privilegedRoles ...domain.Role) gin.HandlerFunc {
	return func(c *gin.Context) {
		auth, ok := GetAuthContext(c)
		if !ok {
			dto.Error(c, http.StatusUnauthorized, "unauthorized")
			c.Abort()
			return
		}

		targetCustomerID, err := strconv.ParseUint(c.Param(paramName), 10, 64)
		if err != nil || targetCustomerID == 0 {
			dto.Error(c, http.StatusBadRequest, "invalid customer id")
			c.Abort()
			return
		}

		if slices.Contains(privilegedRoles, auth.Role) {
			c.Next()
			return
		}

		if auth.Role == domain.RoleCustomer && auth.CustomerID > 0 && auth.CustomerID == targetCustomerID {
			c.Next()
			return
		}

		dto.Error(c, http.StatusForbidden, "access denied")
		c.Abort()
	}
}

func extractBearerToken(header string) (string, bool) {
	parts := strings.Fields(header)
	if len(parts) != 2 || !strings.EqualFold(parts[0], "Bearer") || parts[1] == "" {
		return "", false
	}
	return parts[1], true
}
