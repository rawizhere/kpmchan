package kpop

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	defaultBreakerThreshold = 3
	defaultBreakerCooldown  = 2 * time.Minute
	maxResponseBytes        = 8 << 20
)

// ErrCircuitOpen is returned when a remote host is temporarily paused after errors or 429s.
var ErrCircuitOpen = errors.New("kpop: circuit breaker open")

type circuitBreaker struct {
	mu        sync.Mutex
	threshold int
	cooldown  time.Duration
	now       func() time.Time
	hosts     map[string]*hostState
}

type hostState struct {
	failures  int
	openUntil time.Time
}

func newCircuitBreaker() *circuitBreaker {
	return &circuitBreaker{
		threshold: defaultBreakerThreshold,
		cooldown:  defaultBreakerCooldown,
		now:       time.Now,
		hosts:     make(map[string]*hostState),
	}
}

func (cb *circuitBreaker) allow(host string) error {
	cb.mu.Lock()
	defer cb.mu.Unlock()
	st, ok := cb.hosts[host]
	if !ok {
		return nil
	}
	now := cb.now()
	if now.Before(st.openUntil) {
		return fmt.Errorf("%w for %s until %s", ErrCircuitOpen, host, st.openUntil.Format(time.RFC3339))
	}
	return nil
}

func (cb *circuitBreaker) success(host string) {
	cb.mu.Lock()
	defer cb.mu.Unlock()
	if st, ok := cb.hosts[host]; ok {
		st.failures = 0
		st.openUntil = time.Time{}
	}
}

func (cb *circuitBreaker) openFor(host string, d time.Duration) {
	if d <= 0 {
		d = cb.cooldown
	}
	cb.mu.Lock()
	defer cb.mu.Unlock()
	st := cb.hosts[host]
	if st == nil {
		st = &hostState{}
		cb.hosts[host] = st
	}
	st.failures++
	st.openUntil = cb.now().Add(d)
}

func (cb *circuitBreaker) failure(host string) {
	cb.mu.Lock()
	defer cb.mu.Unlock()
	st := cb.hosts[host]
	if st == nil {
		st = &hostState{}
		cb.hosts[host] = st
	}
	st.failures++
	if st.failures >= cb.threshold {
		st.openUntil = cb.now().Add(cb.cooldown)
	}
}

func parseRetryAfter(val string, now time.Time) time.Duration {
	val = strings.TrimSpace(val)
	if val == "" {
		return 0
	}
	if secs, err := strconv.Atoi(val); err == nil && secs > 0 {
		return time.Duration(secs) * time.Second
	}
	if t, err := http.ParseTime(val); err == nil && t.After(now) {
		return t.Sub(now)
	}
	return 0
}

func readLimited(r io.Reader, limit int64) ([]byte, error) {
	if limit <= 0 {
		limit = maxResponseBytes
	}
	data, err := io.ReadAll(io.LimitReader(r, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > limit {
		return nil, fmt.Errorf("kpop: response exceeds %d bytes", limit)
	}
	return data, nil
}
