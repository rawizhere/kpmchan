package kpop

import (
	"bytes"
	"context"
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
	maxFailures      = 3
	pauseAfterErrors = 2 * time.Minute
	maxResponseBytes = 8 << 20
)

var (
	// ErrCircuitOpen means that a host is not asked now, because it limited us or failed several times in a row.
	ErrCircuitOpen = errors.New("kpop: the host is paused")
	ErrRateLimit   = errors.New("kpop: rate limited")
	errNoPage      = errors.New("kpop: no such page")
)

// remote asks other sites. It pauses a host that limits the rate or keeps failing.
type remote struct {
	client *http.Client
	mu     sync.Mutex
	hosts  map[string]hostState
}

type hostState struct {
	failures int
	paused   time.Time // until then
}

func newRemote(client *http.Client, timeout time.Duration) *remote {
	if client == nil {
		client = &http.Client{Timeout: timeout}
	}
	return &remote{client: client, hosts: make(map[string]hostState)}
}

func (r *remote) get(ctx context.Context, url, accept string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	if accept != "" {
		req.Header.Set("Accept", accept)
	}
	return r.do(req)
}

// do returns the body of a good answer.
func (r *remote) do(req *http.Request) ([]byte, error) {
	host := req.URL.Host
	if err := r.ready(host); err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", defaultUserAgent)
	resp, err := r.client.Do(req)
	if err != nil {
		r.failed(host)
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes+1))
	if err == nil && len(data) > maxResponseBytes {
		err = fmt.Errorf("kpop: an answer of %s exceeds %d bytes", host, maxResponseBytes)
	}
	status := resp.StatusCode
	switch {
	case err != nil:
		r.failed(host)
		return nil, err
	case status >= 200 && status < 300:
		r.set(host, hostState{})
		return data, nil
	case status == http.StatusNotFound:
		r.set(host, hostState{})
		return nil, fmt.Errorf("%w: %s", errNoPage, req.URL.Path)
	// MusicBrainz limits with a 503, and Spotify can send its quota error with another status.
	case status == http.StatusTooManyRequests, status == http.StatusServiceUnavailable, bytes.Contains(data, []byte("QUOTA_EXCEEDED")):
		r.set(host, hostState{paused: time.Now().Add(retryAfterHeader(resp.Header.Get("Retry-After")))})
		return nil, fmt.Errorf("%w by %s", ErrRateLimit, host)
	}
	r.failed(host)
	return nil, fmt.Errorf("kpop: %s %s%s: status %d", req.Method, host, req.URL.Path, status)
}

func (r *remote) ready(host string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if until := r.hosts[host].paused; time.Now().Before(until) {
		return fmt.Errorf("%w: %s until %s", ErrCircuitOpen, host, until.Format(time.RFC3339))
	}
	return nil
}

func (r *remote) set(host string, st hostState) {
	r.mu.Lock()
	r.hosts[host] = st
	r.mu.Unlock()
}

func (r *remote) failed(host string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	st := r.hosts[host]
	st.failures++
	if st.failures >= maxFailures {
		st.paused = time.Now().Add(pauseAfterErrors)
	}
	r.hosts[host] = st
}

func retryAfterHeader(val string) time.Duration {
	val = strings.TrimSpace(val)
	if secs, err := strconv.Atoi(val); err == nil && secs > 0 {
		return time.Duration(secs) * time.Second
	}
	if t, err := http.ParseTime(val); err == nil && time.Until(t) > 0 {
		return time.Until(t)
	}
	return pauseAfterErrors
}
