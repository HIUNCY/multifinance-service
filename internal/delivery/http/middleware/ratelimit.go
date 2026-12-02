package middleware

import (
	"net/http"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
	"golang.org/x/time/rate"

	"github.com/hiuncy/multifinance-service/internal/delivery/http/dto"
)

type visitorEntry struct {
	limiter  *rate.Limiter
	lastSeen time.Time
}

// IPRateLimiter enforces a per-IP token bucket rate limit with periodic stale-entry eviction (OWASP A05).
type IPRateLimiter struct {
	mu          sync.Mutex
	visitors    map[string]*visitorEntry
	rps         rate.Limit
	burst       int
	ttl         time.Duration
	lastCleanup time.Time
}

// NewIPRateLimiter constructs an IPRateLimiter with the given requests-per-second, burst, and eviction TTL.
func NewIPRateLimiter(rps float64, burst int, ttl time.Duration) *IPRateLimiter {
	if rps <= 0 {
		rps = 20
	}
	if burst <= 0 {
		burst = 40
	}
	if ttl <= 0 {
		ttl = 5 * time.Minute
	}
	return &IPRateLimiter{
		visitors:    make(map[string]*visitorEntry),
		rps:         rate.Limit(rps),
		burst:       burst,
		ttl:         ttl,
		lastCleanup: time.Now(),
	}
}

// Allow reports whether a request from ip is permitted under the token bucket budget.
func (rl *IPRateLimiter) Allow(ip string) bool {
	now := time.Now()

	rl.mu.Lock()
	defer rl.mu.Unlock()

	if now.Sub(rl.lastCleanup) >= rl.ttl {
		for k, v := range rl.visitors {
			if now.Sub(v.lastSeen) > rl.ttl {
				delete(rl.visitors, k)
			}
		}
		rl.lastCleanup = now
	}

	entry, exists := rl.visitors[ip]
	if !exists {
		entry = &visitorEntry{
			limiter:  rate.NewLimiter(rl.rps, rl.burst),
			lastSeen: now,
		}
		rl.visitors[ip] = entry
	} else {
		entry.lastSeen = now
	}

	return entry.limiter.Allow()
}

// Middleware returns a Gin middleware enforcing per-IP rate limiting with HTTP 429 and Retry-After.
func (rl *IPRateLimiter) Middleware() gin.HandlerFunc {
	return func(c *gin.Context) {
		if !rl.Allow(c.ClientIP()) {
			c.Header("Retry-After", "1")
			dto.Error(c, http.StatusTooManyRequests, "too many requests")
			c.Abort()
			return
		}
		c.Next()
	}
}
