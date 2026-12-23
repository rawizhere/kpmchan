package web

import (
	"sync"
	"time"

	"golang.org/x/time/rate"
)

const limiterSweep = 10 * time.Minute

// shortcut: global mutex with 10-min sweep on request path; shard if contention appears.
type limiter struct {
	every   time.Duration
	burst   int
	mu      sync.Mutex
	buckets map[string]*rate.Limiter
	swept   time.Time
}

func newLimiter(every time.Duration, burst int) *limiter {
	return &limiter{every: every, burst: burst, buckets: map[string]*rate.Limiter{}, swept: time.Now()}
}

func (l *limiter) allow(actor []byte) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	if time.Since(l.swept) > limiterSweep {
		l.swept = time.Now()
		for key, b := range l.buckets {
			if b.Tokens() >= float64(l.burst) {
				delete(l.buckets, key)
			}
		}
	}
	b := l.buckets[string(actor)]
	if b == nil {
		b = rate.NewLimiter(rate.Every(l.every), l.burst)
		l.buckets[string(actor)] = b
	}
	return b.Allow()
}
