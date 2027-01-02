package kpop

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/PuerkitoBio/goquery"
)

const (
	defaultKworbURL       = "https://kworb.net/spotify/artists.html"
	defaultStreamCloutURL = "https://streamclout.com/api/artists"
	playsTimeout          = 15 * time.Second
)

type ArtistPlay struct {
	ArtistName   string
	MonthlyPlays int64
	TotalPlays   int64
	DailyPlays   int64
	Source       string
}

// PlaysProvider fetches artist play/listener counts from an external chart source.
type PlaysProvider interface {
	Name() string
	FetchChart(ctx context.Context) ([]ArtistPlay, error)
}

type KworbProvider struct {
	URL     string
	client  *http.Client
	breaker *circuitBreaker
}

func NewKworbProvider(chartURL string, client *http.Client) *KworbProvider {
	if chartURL == "" {
		chartURL = defaultKworbURL
	}
	if client == nil {
		client = &http.Client{Timeout: playsTimeout}
	}
	return &KworbProvider{
		URL:     chartURL,
		client:  client,
		breaker: newCircuitBreaker(),
	}
}

func (k *KworbProvider) Name() string { return "kworb" }

func (k *KworbProvider) FetchChart(ctx context.Context) ([]ArtistPlay, error) {
	host := hostOf(k.URL)
	if err := k.breaker.allow(host); err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, k.URL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", defaultUserAgent)
	resp, err := k.client.Do(req)
	if err != nil {
		k.breaker.failure(host, 0)
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode == http.StatusTooManyRequests {
		ra := parseRetryAfter(resp.Header.Get("Retry-After"), time.Now())
		k.breaker.failure(host, max(ra, defaultBreakerCooldown))
		return nil, fmt.Errorf("kpop: kworb status 429")
	}
	if resp.StatusCode != http.StatusOK {
		k.breaker.failure(host, 0)
		return nil, fmt.Errorf("kpop: kworb status %d", resp.StatusCode)
	}
	data, err := readLimited(resp.Body, maxResponseBytes)
	if err != nil {
		k.breaker.failure(host, 0)
		return nil, err
	}
	k.breaker.success(host)
	return ParseKworbHTML(data)
}

// ParseKworbHTML extracts artist totals and daily streams from Kworb's artists HTML table.
func ParseKworbHTML(data []byte) ([]ArtistPlay, error) {
	doc, err := goquery.NewDocumentFromReader(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	var out []ArtistPlay
	doc.Find("table tbody tr").Each(func(_ int, tr *goquery.Selection) {
		tds := tr.Find("td")
		if tds.Length() < 2 {
			return
		}
		name := strings.TrimSpace(tds.Eq(0).Text())
		if name == "" {
			return
		}
		total := parseCommaInt(tds.Eq(1).Text())
		var daily int64
		if tds.Length() >= 3 {
			daily = parseCommaInt(tds.Eq(2).Text())
		}
		out = append(out, ArtistPlay{
			ArtistName: name,
			TotalPlays: total,
			DailyPlays: daily,
			Source:     "kworb",
		})
	})
	return out, nil
}

type StreamCloutProvider struct {
	URL     string
	client  *http.Client
	breaker *circuitBreaker
}

func NewStreamCloutProvider(apiURL string, client *http.Client) *StreamCloutProvider {
	if apiURL == "" {
		apiURL = defaultStreamCloutURL
	}
	if client == nil {
		client = &http.Client{Timeout: playsTimeout}
	}
	return &StreamCloutProvider{
		URL:     apiURL,
		client:  client,
		breaker: newCircuitBreaker(),
	}
}

func (s *StreamCloutProvider) Name() string { return "streamclout" }

func (s *StreamCloutProvider) FetchChart(ctx context.Context) ([]ArtistPlay, error) {
	host := hostOf(s.URL)
	if err := s.breaker.allow(host); err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, s.URL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", defaultUserAgent)
	req.Header.Set("Accept", "application/json")
	resp, err := s.client.Do(req)
	if err != nil {
		s.breaker.failure(host, 0)
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode == http.StatusTooManyRequests {
		ra := parseRetryAfter(resp.Header.Get("Retry-After"), time.Now())
		s.breaker.failure(host, max(ra, defaultBreakerCooldown))
		return nil, fmt.Errorf("kpop: streamclout status 429")
	}
	if resp.StatusCode != http.StatusOK {
		s.breaker.failure(host, 0)
		return nil, fmt.Errorf("kpop: streamclout status %d", resp.StatusCode)
	}
	data, err := readLimited(resp.Body, maxResponseBytes)
	if err != nil {
		s.breaker.failure(host, 0)
		return nil, err
	}
	s.breaker.success(host)
	return ParseStreamCloutJSON(data)
}

// ParseStreamCloutJSON parses StreamClout's artist list JSON.
func ParseStreamCloutJSON(data []byte) ([]ArtistPlay, error) {
	var wrapped struct {
		Artists []struct {
			Name             string `json:"name"`
			MonthlyListeners int64  `json:"monthly_listeners"`
			TotalStreams     int64  `json:"total_streams"`
			DailyStreams     int64  `json:"daily_streams"`
		} `json:"artists"`
	}
	if err := json.Unmarshal(data, &wrapped); err != nil {
		return nil, err
	}
	out := make([]ArtistPlay, 0, len(wrapped.Artists))
	for _, a := range wrapped.Artists {
		name := strings.TrimSpace(a.Name)
		if name == "" {
			continue
		}
		out = append(out, ArtistPlay{
			ArtistName:   name,
			MonthlyPlays: a.MonthlyListeners,
			TotalPlays:   a.TotalStreams,
			DailyPlays:   a.DailyStreams,
			Source:       "streamclout",
		})
	}
	return out, nil
}

func parseCommaInt(s string) int64 {
	s = strings.TrimSpace(s)
	var b strings.Builder
	for i := range len(s) {
		c := s[i]
		if c >= '0' && c <= '9' {
			b.WriteByte(c)
		} else if c == '.' {
			break
		}
	}
	if b.Len() == 0 {
		return 0
	}
	n, _ := strconv.ParseInt(b.String(), 10, 64)
	return n
}
