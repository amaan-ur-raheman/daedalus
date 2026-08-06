package server

import (
	"context"
	"net/http"
	"sync"
	"time"
)

// AuthMiddleware checks for a valid API key.
func AuthMiddleware(validKey string) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			// Skip auth for health check
			if r.URL.Path == "/health" {
				next.ServeHTTP(w, r)
				return
			}

			if validKey == "" {
				// No key configured — allow all (dev mode)
				next.ServeHTTP(w, r)
				return
			}

			key := r.Header.Get("X-API-Key")
			if key != validKey {
				writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "invalid or missing API key"})
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

// RateLimiter limits concurrent requests per key.
type RateLimiter struct {
	mu       sync.Mutex
	limits   map[string]int
	maxConc  int
}

// NewRateLimiter creates a RateLimiter with max concurrent requests per key.
func NewRateLimiter(maxConcurrent int) *RateLimiter {
	return &RateLimiter{
		limits:  make(map[string]int),
		maxConc: maxConcurrent,
	}
}

// Middleware returns a chi middleware that rate limits by API key.
func (rl *RateLimiter) Middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Skip rate limiting for health check
		if r.URL.Path == "/health" {
			next.ServeHTTP(w, r)
			return
		}

		key := r.Header.Get("X-API-Key")
		if key == "" {
			key = "anonymous"
		}

		rl.mu.Lock()
		if rl.limits[key] >= rl.maxConc {
			rl.mu.Unlock()
			writeJSON(w, http.StatusTooManyRequests, map[string]string{
				"error": "too many concurrent requests",
				"limit": "try again later",
			})
			return
		}
		rl.limits[key]++
		rl.mu.Unlock()

		defer func() {
			rl.mu.Lock()
			rl.limits[key]--
			rl.mu.Unlock()
		}()

		next.ServeHTTP(w, r)
	})
}

// Cleanup runs periodically to reset stale counters.
func (rl *RateLimiter) Cleanup(ctx context.Context) {
	ticker := time.NewTicker(5 * time.Minute)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			rl.mu.Lock()
			rl.limits = make(map[string]int)
			rl.mu.Unlock()
		}
	}
}
