package kpop

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"golang.org/x/time/rate"
)

const (
	defaultMusicBrainzAPI = "https://musicbrainz.org/ws/2"
	musicBrainzTimeout    = 15 * time.Second
)

type MusicBrainzArtist struct {
	MBID       string
	Name       string
	Country    string
	BeginDate  string
	EndDate    string
	WikidataID string
	SpotifyID  string
	YouTubeID  string
	Aliases    []string
}

type MusicBrainzClient struct {
	BaseURL   string
	UserAgent string
	client    *http.Client
	limiter   *rate.Limiter
	breaker   *circuitBreaker
}

func NewMusicBrainzClient(baseURL, userAgent string, client *http.Client) *MusicBrainzClient {
	if baseURL == "" {
		baseURL = defaultMusicBrainzAPI
	}
	if userAgent == "" {
		userAgent = defaultUserAgent
	}
	if client == nil {
		client = &http.Client{Timeout: musicBrainzTimeout}
	}
	return &MusicBrainzClient{
		BaseURL:   strings.TrimRight(baseURL, "/"),
		UserAgent: userAgent,
		client:    client,
		// MusicBrainz asks clients to stay at or below 1 request per second.
		limiter: rate.NewLimiter(rate.Every(1100*time.Millisecond), 1),
		breaker: newCircuitBreaker(),
	}
}

func (m *MusicBrainzClient) LookupArtist(ctx context.Context, mbid string) (MusicBrainzArtist, error) {
	data, err := m.get(ctx, "/artist/"+url.PathEscape(mbid)+"?fmt=json&inc=url-rels+aliases")
	if err != nil {
		return MusicBrainzArtist{}, err
	}
	return ParseMusicBrainzArtist(data)
}

// SearchArtistByName returns the MBID of the Korean artist with this name or alias. Many artists share a name,
// so one from another country is no match, and one without a country counts only when no Korean one is found.
func (m *MusicBrainzClient) SearchArtistByName(ctx context.Context, name string) (string, error) {
	q := url.Values{"query": {`artist:"` + strings.ReplaceAll(strings.TrimSpace(name), `"`, "") + `"`}, "fmt": {"json"}, "limit": {"25"}}
	data, err := m.get(ctx, "/artist/?"+q.Encode())
	if err != nil {
		return "", err
	}
	type named struct {
		Name string `json:"name"`
	}
	var resp struct {
		Artists []struct {
			named
			ID      string  `json:"id"`
			Country string  `json:"country"`
			Aliases []named `json:"aliases"`
		} `json:"artists"`
	}
	if err := json.Unmarshal(data, &resp); err != nil {
		return "", err
	}
	unknown := ""
	for _, a := range resp.Artists {
		same := func(n named) bool { return Normalize(n.Name) == Normalize(name) }
		switch {
		case !same(a.named) && !slices.ContainsFunc(a.Aliases, same):
		case a.Country == "KR":
			return a.ID, nil
		case a.Country == "" && unknown == "":
			unknown = a.ID
		}
	}
	return unknown, nil
}

func (m *MusicBrainzClient) get(ctx context.Context, path string) ([]byte, error) {
	host := hostOf(m.BaseURL)
	if err := m.breaker.allow(host); err != nil {
		return nil, err
	}
	if err := m.limiter.Wait(ctx); err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, m.BaseURL+path, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", m.UserAgent)
	req.Header.Set("Accept", "application/json")
	resp, err := m.client.Do(req)
	if err != nil {
		m.breaker.failure(host)
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode == http.StatusServiceUnavailable { // its rate limit answers 503
		ra := parseRetryAfter(resp.Header.Get("Retry-After"), time.Now())
		m.breaker.openFor(host, ra)
		return nil, fmt.Errorf("kpop: musicbrainz status %d", resp.StatusCode)
	}
	if resp.StatusCode != http.StatusOK {
		m.breaker.failure(host)
		return nil, fmt.Errorf("kpop: musicbrainz status %d", resp.StatusCode)
	}
	data, err := readLimited(resp.Body, maxResponseBytes)
	if err != nil {
		m.breaker.failure(host)
		return nil, err
	}
	m.breaker.success(host)
	return data, nil
}

func ParseMusicBrainzArtist(data []byte) (MusicBrainzArtist, error) {
	var raw struct {
		ID       string `json:"id"`
		Name     string `json:"name"`
		Type     string `json:"type"`
		Country  string `json:"country"`
		LifeSpan struct {
			Begin string `json:"begin"`
			End   string `json:"end"`
		} `json:"life-span"`
		Aliases []struct {
			Name string `json:"name"`
		} `json:"aliases"`
		Relations []struct {
			Type string `json:"type"`
			URL  struct {
				Resource string `json:"resource"`
			} `json:"url"`
		} `json:"relations"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return MusicBrainzArtist{}, err
	}
	out := MusicBrainzArtist{
		MBID:      raw.ID,
		Name:      strings.TrimSpace(raw.Name),
		Country:   strings.TrimSpace(raw.Country),
		BeginDate: strings.TrimSpace(raw.LifeSpan.Begin),
		EndDate:   strings.TrimSpace(raw.LifeSpan.End),
	}
	if raw.Type == "Person" { // the life of a soloist starts with the birth, not with the debut
		out.BeginDate, out.EndDate = "", ""
	}
	seen := make(map[string]struct{}, len(raw.Aliases))
	for _, a := range raw.Aliases {
		name := strings.TrimSpace(a.Name)
		if name == "" || name == out.Name {
			continue
		}
		if _, dup := seen[name]; dup {
			continue
		}
		seen[name] = struct{}{}
		out.Aliases = append(out.Aliases, name)
	}
	for _, rel := range raw.Relations {
		res := rel.URL.Resource
		switch {
		case strings.Contains(res, "wikidata.org/wiki/Q"):
			if idx := strings.LastIndexByte(res, '/'); idx >= 0 {
				out.WikidataID = res[idx+1:]
			}
		case strings.Contains(res, "open.spotify.com/artist/"):
			if idx := strings.LastIndexByte(res, '/'); idx >= 0 {
				id, _, _ := strings.Cut(res[idx+1:], "?")
				out.SpotifyID = id
			}
		case strings.Contains(res, "youtube.com/channel/"):
			if idx := strings.LastIndexByte(res, '/'); idx >= 0 {
				id, _, _ := strings.Cut(res[idx+1:], "?")
				out.YouTubeID = id
			}
		}
	}
	return out, nil
}
