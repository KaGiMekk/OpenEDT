package httpapi

import (
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
)

type rateLimitWindow struct {
	startedAt time.Time
	count     int
}

type fixedWindowRateLimiter struct {
	mu      sync.Mutex
	limit   int
	window  time.Duration
	clients map[string]rateLimitWindow
	now     func() time.Time
}

func newFixedWindowRateLimiter(limit int, window time.Duration) *fixedWindowRateLimiter {
	if limit <= 0 {
		limit = 600
	}
	if window <= 0 {
		window = time.Minute
	}
	return &fixedWindowRateLimiter{
		limit:   limit,
		window:  window,
		clients: map[string]rateLimitWindow{},
		now:     time.Now,
	}
}

func (l *fixedWindowRateLimiter) allow(client string) (bool, int, time.Time) {
	now := l.now().UTC()
	if client == "" {
		client = "unknown"
	}

	l.mu.Lock()
	defer l.mu.Unlock()

	entry := l.clients[client]
	if entry.startedAt.IsZero() || now.Sub(entry.startedAt) >= l.window {
		entry = rateLimitWindow{startedAt: now}
	}
	entry.count++
	l.clients[client] = entry

	if len(l.clients) > 10000 {
		cutoff := now.Add(-2 * l.window)
		for key, candidate := range l.clients {
			if candidate.startedAt.Before(cutoff) {
				delete(l.clients, key)
			}
		}
	}

	remaining := l.limit - entry.count
	if remaining < 0 {
		remaining = 0
	}
	return entry.count <= l.limit, remaining, entry.startedAt.Add(l.window)
}

func (s *Server) rateLimitRequests(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodOptions || !strings.HasPrefix(r.URL.Path, "/api/") {
			next.ServeHTTP(w, r)
			return
		}

		allowed, remaining, resetAt := s.rateLimit.allow(clientIPHash(r, s.cfg.TrustProxyHeaders))
		w.Header().Set("X-RateLimit-Limit", strconv.Itoa(s.rateLimit.limit))
		w.Header().Set("X-RateLimit-Remaining", strconv.Itoa(remaining))
		w.Header().Set("X-RateLimit-Reset", strconv.FormatInt(resetAt.Unix(), 10))
		if !allowed {
			retryAfter := time.Until(resetAt)
			if retryAfter < time.Second {
				retryAfter = time.Second
			}
			w.Header().Set("Retry-After", strconv.FormatInt(int64((retryAfter+time.Second-1)/time.Second), 10))
			s.writeJSON(w, http.StatusTooManyRequests, map[string]any{
				"error":   "rate_limit_exceeded",
				"message": "API request rate limit exceeded",
			})
			return
		}
		next.ServeHTTP(w, r)
	})
}
