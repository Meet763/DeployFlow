package httpapi

import (
	"net"
	"net/http"
	"strconv"
	"sync"
	"time"
)

type window struct {
	count   int
	expires time.Time
}

// LimitRequests uses the direct peer address. Proxy headers are deliberately ignored.
// This limiter is process-local and intended for a single API instance.
func LimitRequests(next http.Handler, limit int, duration time.Duration) http.Handler {
	var mu sync.Mutex
	windows := make(map[string]window)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		address, _, err := net.SplitHostPort(r.RemoteAddr)
		if err != nil {
			Fail(w, http.StatusBadRequest, Failure{Code: "invalid_peer", Message: "Invalid request connection."})
			return
		}
		now := time.Now()
		mu.Lock()
		for key, entry := range windows {
			if !now.Before(entry.expires) {
				delete(windows, key)
			}
		}
		entry, exists := windows[address]
		if !exists && len(windows) >= 10000 {
			mu.Unlock()
			w.Header().Set("Retry-After", "60")
			Fail(w, http.StatusServiceUnavailable, Failure{Code: "busy", Message: "Please try again later."})
			return
		}
		if !exists {
			entry.expires = now.Add(duration)
		}
		if entry.count >= limit {
			mu.Unlock()
			seconds := int(time.Until(entry.expires).Seconds()) + 1
			w.Header().Set("Retry-After", strconv.Itoa(seconds))
			Fail(w, http.StatusTooManyRequests, Failure{Code: "rate_limited", Message: "Too many requests. Please try again later."})
			return
		}
		entry.count++
		windows[address] = entry
		mu.Unlock()
		next.ServeHTTP(w, r)
	})
}
