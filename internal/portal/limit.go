package portal

import (
	"sync"
	"time"
)

// limiter counts events per key in a sliding window, in memory. It forgets a
// key once its window is empty, and holds at most maxKeys keys.
type limiter struct {
	mu   sync.Mutex
	hits map[string][]time.Time
}

const maxKeys = 20000

func newLimiter() *limiter { return &limiter{hits: map[string][]time.Time{}} }

// allow records one event for key and answers whether it is within limit per
// window.
func (l *limiter) allow(key string, limit int, window time.Duration) bool {
	l.mu.Lock()
	defer l.mu.Unlock()

	now := time.Now()
	kept := l.hits[key][:0]

	for _, at := range l.hits[key] {
		if now.Sub(at) < window {
			kept = append(kept, at)
		}
	}

	if len(kept) >= limit {
		l.hits[key] = kept

		return false
	}

	if len(l.hits) >= maxKeys {
		for k, times := range l.hits {
			if len(times) == 0 || now.Sub(times[len(times)-1]) > time.Hour {
				delete(l.hits, k)
			}
		}
	}

	l.hits[key] = append(kept, now)

	return true
}
