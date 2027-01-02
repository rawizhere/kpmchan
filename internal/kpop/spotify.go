package kpop

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	defaultSpotifyAPI   = "https://api.spotify.com"
	defaultSpotifyToken = "https://accounts.spotify.com/api/token"
	spotifySearchMax    = 10
	spotifyBatchMax     = 100
	spotifyTimeout      = 10 * time.Second
)

// ErrSpotifyQuota indicates Spotify returned 429 or QUOTA_EXCEEDED.
var ErrSpotifyQuota = errors.New("kpop: spotify quota exceeded")

type SpotifyConfig struct {
	ClientID     string
	ClientSecret string
	RefreshToken string
	APIBase      string
	TokenURL     string
	HTTPClient   *http.Client
}

// SpotifyClient handles Client Credentials / Refresh Token OAuth, local-first search, and playlist writes.
type SpotifyClient struct {
	cfg     SpotifyConfig
	client  *http.Client
	breaker *circuitBreaker

	mu          sync.Mutex
	accessToken string
	expiresAt   time.Time
}

func NewSpotifyClient(cfg SpotifyConfig) *SpotifyClient {
	if cfg.APIBase == "" {
		cfg.APIBase = defaultSpotifyAPI
	}
	if cfg.TokenURL == "" {
		cfg.TokenURL = defaultSpotifyToken
	}
	client := cfg.HTTPClient
	if client == nil {
		client = &http.Client{Timeout: spotifyTimeout}
	}
	return &SpotifyClient{
		cfg:     cfg,
		client:  client,
		breaker: newCircuitBreaker(),
	}
}

func (s *SpotifyClient) token(ctx context.Context) (string, error) {
	s.mu.Lock()
	if s.accessToken != "" && time.Now().Before(s.expiresAt) {
		tok := s.accessToken
		s.mu.Unlock()
		return tok, nil
	}
	s.mu.Unlock()

	if err := s.breaker.allow(hostOf(s.cfg.TokenURL)); err != nil {
		return "", err
	}
	form := url.Values{}
	if s.cfg.RefreshToken != "" {
		form.Set("grant_type", "refresh_token")
		form.Set("refresh_token", s.cfg.RefreshToken)
	} else {
		form.Set("grant_type", "client_credentials")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, s.cfg.TokenURL, strings.NewReader(form.Encode()))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.SetBasicAuth(s.cfg.ClientID, s.cfg.ClientSecret)
	resp, err := s.client.Do(req)
	if err != nil {
		s.breaker.failure(hostOf(s.cfg.TokenURL), 0)
		return "", err
	}
	defer func() { _ = resp.Body.Close() }()
	body, err := readLimited(resp.Body, 1<<20)
	if err != nil {
		return "", err
	}
	if resp.StatusCode == http.StatusTooManyRequests {
		ra := parseRetryAfter(resp.Header.Get("Retry-After"), time.Now())
		if ra == 0 {
			ra = defaultBreakerCooldown
		}
		s.breaker.failure(hostOf(s.cfg.TokenURL), ra)
		return "", ErrSpotifyQuota
	}
	if resp.StatusCode != http.StatusOK {
		s.breaker.failure(hostOf(s.cfg.TokenURL), 0)
		return "", fmt.Errorf("kpop: spotify token status %d", resp.StatusCode)
	}
	var out struct {
		AccessToken string `json:"access_token"`
		ExpiresIn   int    `json:"expires_in"`
	}
	if err := json.Unmarshal(body, &out); err != nil || out.AccessToken == "" {
		return "", errors.New("kpop: invalid spotify token response")
	}
	s.breaker.success(hostOf(s.cfg.TokenURL))
	ttl := time.Duration(out.ExpiresIn)*time.Second - 30*time.Second
	if ttl < time.Minute {
		ttl = time.Minute
	}
	s.mu.Lock()
	s.accessToken = out.AccessToken
	s.expiresAt = time.Now().Add(ttl)
	s.mu.Unlock()
	return out.AccessToken, nil
}

func (s *SpotifyClient) doJSON(ctx context.Context, method, path string, payload any) ([]byte, error) {
	fullURL := strings.TrimRight(s.cfg.APIBase, "/") + path
	host := hostOf(fullURL)
	if err := s.breaker.allow(host); err != nil {
		return nil, err
	}
	tok, err := s.token(ctx)
	if err != nil {
		return nil, err
	}
	var bodyReader *bytes.Reader
	if payload != nil {
		raw, err := json.Marshal(payload)
		if err != nil {
			return nil, err
		}
		bodyReader = bytes.NewReader(raw)
	} else {
		bodyReader = bytes.NewReader(nil)
	}
	req, err := http.NewRequestWithContext(ctx, method, fullURL, bodyReader)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+tok)
	if payload != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := s.client.Do(req)
	if err != nil {
		s.breaker.failure(host, 0)
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	data, err := readLimited(resp.Body, maxResponseBytes)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode == http.StatusTooManyRequests || bytes.Contains(data, []byte("QUOTA_EXCEEDED")) {
		ra := parseRetryAfter(resp.Header.Get("Retry-After"), time.Now())
		if ra == 0 {
			ra = defaultBreakerCooldown
		}
		s.breaker.failure(host, ra)
		return nil, ErrSpotifyQuota
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		s.breaker.failure(host, 0)
		return nil, fmt.Errorf("kpop: spotify %s %s status %d", method, path, resp.StatusCode)
	}
	s.breaker.success(host)
	return data, nil
}

// SearchTracks checks the local Catalog first and only calls Spotify if fewer than limit hits match.
func (s *SpotifyClient) SearchTracks(ctx context.Context, cat *Catalog, query string, limit int) ([]Track, error) {
	if limit <= 0 || limit > spotifySearchMax {
		limit = spotifySearchMax
	}
	out := make([]Track, 0, limit)
	nq := Normalize(query)
	if cat != nil && nq != "" {
		for _, tr := range cat.Tracks() {
			if len(out) >= limit {
				break
			}
			if strings.Contains(Normalize(tr.Title), nq) || strings.Contains(Normalize(tr.Artist), nq) {
				out = append(out, tr)
			}
		}
		if len(out) >= limit {
			return out, nil
		}
	}
	params := url.Values{
		"q":     {query},
		"type":  {"track"},
		"limit": {strconv.Itoa(limit)},
	}
	data, err := s.doJSON(ctx, http.MethodGet, "/v1/search?"+params.Encode(), nil)
	if err != nil {
		if len(out) > 0 {
			return out, nil
		}
		return nil, err
	}
	remote, err := parseSpotifySearch(data)
	if err != nil {
		return nil, err
	}
	seen := make(map[string]struct{}, len(out))
	for _, t := range out {
		if t.SpotifyID != "" {
			seen[t.SpotifyID] = struct{}{}
		}
	}
	for _, t := range remote {
		if len(out) >= limit {
			break
		}
		if _, dup := seen[t.SpotifyID]; dup {
			continue
		}
		seen[t.SpotifyID] = struct{}{}
		out = append(out, t)
	}
	return out, nil
}

func parseSpotifySearch(data []byte) ([]Track, error) {
	var resp struct {
		Tracks struct {
			Items []struct {
				ID      string `json:"id"`
				Name    string `json:"name"`
				Artists []struct {
					Name string `json:"name"`
				} `json:"artists"`
				Album struct {
					Name   string `json:"name"`
					Images []struct {
						URL string `json:"url"`
					} `json:"images"`
				} `json:"album"`
			} `json:"items"`
		} `json:"tracks"`
	}
	if err := json.Unmarshal(data, &resp); err != nil {
		return nil, err
	}
	out := make([]Track, 0, len(resp.Tracks.Items))
	for _, it := range resp.Tracks.Items {
		artists := make([]string, len(it.Artists))
		for i, a := range it.Artists {
			artists[i] = a.Name
		}
		cover := ""
		if len(it.Album.Images) > 0 {
			cover = it.Album.Images[0].URL
		}
		out = append(out, Track{
			SpotifyID: it.ID,
			Artist:    strings.Join(artists, ", "),
			Title:     it.Name,
			Album:     it.Album.Name,
			CoverURL:  cover,
		})
	}
	return out, nil
}

// FetchAlbumTracks fetches the tracklist for a Spotify album ID.
func (s *SpotifyClient) FetchAlbumTracks(ctx context.Context, albumID string) ([]Track, error) {
	data, err := s.doJSON(ctx, http.MethodGet, "/v1/albums/"+url.PathEscape(albumID)+"/tracks?limit=50", nil)
	if err != nil {
		return nil, err
	}
	var resp struct {
		Items []struct {
			ID      string `json:"id"`
			Name    string `json:"name"`
			Artists []struct {
				Name string `json:"name"`
			} `json:"artists"`
		} `json:"items"`
	}
	if err := json.Unmarshal(data, &resp); err != nil {
		return nil, err
	}
	out := make([]Track, 0, len(resp.Items))
	for _, it := range resp.Items {
		artists := make([]string, len(it.Artists))
		for i, a := range it.Artists {
			artists[i] = a.Name
		}
		out = append(out, Track{
			SpotifyID: it.ID,
			Artist:    strings.Join(artists, ", "),
			Title:     it.Name,
		})
	}
	return out, nil
}

// ReplacePlaylistItems replaces a playlist's items via PUT/POST /v1/playlists/{id}/items in batches of 100.
func (s *SpotifyClient) ReplacePlaylistItems(ctx context.Context, playlistID string, uris []string) error {
	path := "/v1/playlists/" + url.PathEscape(playlistID) + "/items"
	if len(uris) == 0 {
		_, err := s.doJSON(ctx, http.MethodPut, path, map[string]any{"uris": []string{}})
		return err
	}
	first := true
	for chunk := range slices.Chunk(uris, spotifyBatchMax) {
		method := http.MethodPost
		if first {
			method = http.MethodPut
			first = false
		}
		if _, err := s.doJSON(ctx, method, path, map[string]any{"uris": chunk}); err != nil {
			return err
		}
	}
	return nil
}

// AppendPlaylistItems appends URIs to a playlist in batches of 100.
func (s *SpotifyClient) AppendPlaylistItems(ctx context.Context, playlistID string, uris []string) error {
	if len(uris) == 0 {
		return nil
	}
	path := "/v1/playlists/" + url.PathEscape(playlistID) + "/items"
	for chunk := range slices.Chunk(uris, spotifyBatchMax) {
		if _, err := s.doJSON(ctx, http.MethodPost, path, map[string]any{"uris": chunk}); err != nil {
			return err
		}
	}
	return nil
}

func hostOf(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return raw
	}
	return strings.ToLower(u.Hostname())
}
