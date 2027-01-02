package kpop

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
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

type SpotifyConfig struct {
	ClientID     string
	ClientSecret string
	RefreshToken string
	APIBase      string
	TokenURL     string
	HTTPClient   *http.Client
}

type SpotifyClient struct {
	cfg    SpotifyConfig
	remote *remote

	mu          sync.Mutex
	accessToken string
	expiresAt   time.Time
}

func NewSpotifyClient(cfg SpotifyConfig) *SpotifyClient {
	cfg.APIBase = strings.TrimRight(cmp.Or(cfg.APIBase, defaultSpotifyAPI), "/")
	cfg.TokenURL = cmp.Or(cfg.TokenURL, defaultSpotifyToken)
	return &SpotifyClient{cfg: cfg, remote: newRemote(cfg.HTTPClient, spotifyTimeout)}
}

func (s *SpotifyClient) token(ctx context.Context) (string, error) {
	s.mu.Lock() // a second caller waits for the token that the first one asks for
	defer s.mu.Unlock()
	if time.Now().Before(s.expiresAt) {
		return s.accessToken, nil
	}
	form := url.Values{"grant_type": {"client_credentials"}}
	if s.cfg.RefreshToken != "" {
		form = url.Values{"grant_type": {"refresh_token"}, "refresh_token": {s.cfg.RefreshToken}}
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, s.cfg.TokenURL, strings.NewReader(form.Encode()))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.SetBasicAuth(s.cfg.ClientID, s.cfg.ClientSecret)
	body, err := s.remote.do(req)
	if err != nil {
		return "", err
	}
	var out struct {
		AccessToken string `json:"access_token"`
		ExpiresIn   int    `json:"expires_in"`
	}
	if err := json.Unmarshal(body, &out); err != nil || out.AccessToken == "" {
		return "", errors.New("kpop: invalid spotify token response")
	}
	s.accessToken, s.expiresAt = out.AccessToken, time.Now().Add(max(time.Duration(out.ExpiresIn)*time.Second-30*time.Second, time.Minute))
	return s.accessToken, nil
}

func (s *SpotifyClient) doJSON(ctx context.Context, method, path string, payload any) ([]byte, error) {
	tok, err := s.token(ctx)
	if err != nil {
		return nil, err
	}
	var body bytes.Buffer
	if payload != nil {
		if err := json.NewEncoder(&body).Encode(payload); err != nil {
			return nil, err
		}
	}
	req, err := http.NewRequestWithContext(ctx, method, s.cfg.APIBase+path, &body)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+tok)
	if payload != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	return s.remote.do(req)
}

type spotifyItem struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Artists []struct {
		ID   string `json:"id"`
		Name string `json:"name"`
	} `json:"artists"`
}

func (it spotifyItem) track() Track {
	t := Track{SpotifyID: it.ID, Title: it.Name}
	names := make([]string, len(it.Artists))
	for i, a := range it.Artists {
		names[i] = a.Name
		if a.ID != "" {
			t.ArtistIDs = append(t.ArtistIDs, a.ID)
		}
	}
	t.Artist = strings.Join(names, ", ")
	return t
}

func (s *SpotifyClient) search(ctx context.Context, kind, query string) ([]Track, error) {
	params := url.Values{"q": {query}, "type": {kind}, "limit": {strconv.Itoa(spotifySearchMax)}}
	data, err := s.doJSON(ctx, http.MethodGet, "/v1/search?"+params.Encode(), nil)
	if err != nil {
		return nil, err
	}
	var resp map[string]struct {
		Items []spotifyItem `json:"items"`
	}
	if err := json.Unmarshal(data, &resp); err != nil {
		return nil, err
	}
	return toTracks(resp[kind+"s"].Items), nil
}

func toTracks(items []spotifyItem) []Track {
	out := make([]Track, len(items))
	for i, it := range items {
		out[i] = it.track()
	}
	return out
}

func (s *SpotifyClient) SearchTracks(ctx context.Context, query string) ([]Track, error) {
	return s.search(ctx, "track", query)
}

// SearchAlbums returns albums in the same shape as tracks. Their SpotifyID is an album ID.
func (s *SpotifyClient) SearchAlbums(ctx context.Context, query string) ([]Track, error) {
	return s.search(ctx, "album", query)
}

func (s *SpotifyClient) FetchAlbumTracks(ctx context.Context, albumID string) ([]Track, error) {
	data, err := s.doJSON(ctx, http.MethodGet, "/v1/albums/"+url.PathEscape(albumID)+"/tracks?limit=50", nil)
	if err != nil {
		return nil, err
	}
	var resp struct {
		Items []spotifyItem `json:"items"`
	}
	if err := json.Unmarshal(data, &resp); err != nil {
		return nil, err
	}
	return toTracks(resp.Items), nil
}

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

func hostOf(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return raw
	}
	return u.Host
}
