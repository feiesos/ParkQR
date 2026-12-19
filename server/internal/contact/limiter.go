package contact

import (
	"sync"
	"time"
)

// Limiter is a small in-memory fixed-window limiter. Restarting the process
// clears counters, which is acceptable for the single-process MVP.
type Limiter struct {
	mu      sync.Mutex
	entries map[string]*window
}

type window struct {
	count int
	reset int64
}

func NewLimiter() *Limiter {
	return &Limiter{entries: map[string]*window{}}
}

// Allow increments the key and reports whether it is still within limit.
func (l *Limiter) Allow(key string, limit int, windowSize time.Duration) bool {
	now := time.Now().Unix()
	reset := now + int64(windowSize.Seconds())

	l.mu.Lock()
	defer l.mu.Unlock()

	if len(l.entries) > 10000 {
		for k, w := range l.entries {
			if w.reset <= now {
				delete(l.entries, k)
			}
		}
	}

	w, ok := l.entries[key]
	if !ok || w.reset <= now {
		l.entries[key] = &window{count: 1, reset: reset}
		return true
	}
	w.count++
	return w.count <= limit
}
