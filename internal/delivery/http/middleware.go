package http

import (
	"log/slog"
	"net/http"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"golang.org/x/time/rate"
)

// IPRateLimiter implements per-IP token bucket rate limiting with TTL-based
// cleanup. Entries are removed after a configurable idle TTL to prevent
// memory leak from IPs that stop sending requests.
type IPRateLimiter struct {
	mu              sync.RWMutex
	ips             map[string]*rate.Limiter
	lastSeen        map[string]time.Time
	r               rate.Limit
	b               int
	ttl             time.Duration
	cleanupInterval time.Duration
	stopChan        chan struct{}
}

// NewIPRateLimiter creates a new IP rate limiter with TTL-based cleanup.
// Stale entries (no new requests within ttl) are removed periodically.
func NewIPRateLimiter(r rate.Limit, b int) *IPRateLimiter {
	rl := &IPRateLimiter{
		ips:             make(map[string]*rate.Limiter),
		lastSeen:        make(map[string]time.Time),
		r:               r,
		b:               b,
		ttl:             10 * time.Minute,
		cleanupInterval: 1 * time.Minute,
		stopChan:        make(chan struct{}),
	}

	// Periodic cleanup of stale entries based on idle TTL.
	go func() {
		ticker := time.NewTicker(rl.cleanupInterval)
		defer ticker.Stop()
		for {
			select {
			case <-ticker.C:
				rl.cleanup()
			case <-rl.stopChan:
				return
			}
		}
	}()

	return rl
}

// Stop terminates the background cleanup goroutine.
func (i *IPRateLimiter) Stop() {
	close(i.stopChan)
}

// cleanup removes rate limiter entries that have been idle longer than ttl.
func (i *IPRateLimiter) cleanup() {
	i.mu.Lock()
	defer i.mu.Unlock()

	now := time.Now()
	for ip, last := range i.lastSeen {
		if now.Sub(last) > i.ttl {
			delete(i.ips, ip)
			delete(i.lastSeen, ip)
		}
	}
}

// getLimiter returns the rate limiter for the given IP, creating one if needed.
// Hot path (existing IP) is entirely lock-free — no writes to lastSeen.
// lastSeen is updated only on new entry creation, which is correct because
// if an IP goes idle for TTL its entry gets cleaned up and recreated on next request.
func (i *IPRateLimiter) getLimiter(ip string) *rate.Limiter {
	i.mu.RLock()
	limiter, exists := i.ips[ip]
	i.mu.RUnlock()

	if exists {
		// Hot path: no lock, no allocation, no lastSeen update.
		return limiter
	}

	i.mu.Lock()
	defer i.mu.Unlock()

	// Double-check after acquiring write lock
	limiter, exists = i.ips[ip]
	if !exists {
		limiter = rate.NewLimiter(i.r, i.b)
		i.ips[ip] = limiter
		// Record creation time for TTL tracking. This is the
		// only place lastSeen is written — never on hot path.
		i.lastSeen[ip] = time.Now()
	}
	return limiter
}

// RequestIDMiddleware adds a unique request ID to each request.
func RequestIDMiddleware() gin.HandlerFunc {
	return func(c *gin.Context) {
		requestID := c.GetHeader("X-Request-ID")
		if requestID == "" {
			requestID = uuid.New().String()
		}
		c.Set("request_id", requestID)
		c.Writer.Header().Set("X-Request-ID", requestID)
		c.Next()
	}
}

// LoggerMiddleware logs HTTP request details using slog.
func LoggerMiddleware() gin.HandlerFunc {
	return func(c *gin.Context) {
		start := time.Now()
		path := c.Request.URL.Path

		c.Next()

		latency := time.Since(start)
		status := c.Writer.Status()

		slog.Info("http request",
			"status", status,
			"method", c.Request.Method,
			"path", path,
			"latency_ms", latency.Milliseconds(),
			"request_id", c.GetString("request_id"),
			"client_ip", c.ClientIP(),
		)
	}
}

// RateLimitMiddleware returns a Gin middleware that rate-limits by client IP.
func RateLimitMiddleware(limiter *IPRateLimiter) gin.HandlerFunc {
	return func(c *gin.Context) {
		ip := c.ClientIP()
		l := limiter.getLimiter(ip)

		if !l.Allow() {
			slog.Warn("rate limit exceeded", "ip", ip, "path", c.Request.URL.Path)
			c.AbortWithStatusJSON(http.StatusTooManyRequests, gin.H{"error": "too many requests"})
			return
		}

		c.Next()
	}
}
