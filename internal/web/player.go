package web

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"time"

	"golang.org/x/sync/singleflight"

	"github.com/rawizhere/kpmchan/internal/board"
)

var (
	coverURL   = regexp.MustCompile(`^https://(i\.ytimg\.com/vi/[a-zA-Z0-9_-]{11}/[a-zA-Z0-9_-]+\.jpg|(i\.scdn\.co|image-cdn-[a-z]+\.spotifycdn\.com)/image/[a-zA-Z0-9]+)$`)
	tweetImage = regexp.MustCompile(`^https://pbs\.twimg\.com/(media|amplify_video_thumb|ext_tw_video_thumb|tweet_video_thumb)/[a-zA-Z0-9_/-]+\.jpg(\?name=[a-zA-Z0-9_]+)?$`)
	tweetVideo = regexp.MustCompile(`^https://video\.twimg\.com/(amplify_video|ext_tw_video|tweet_video)/[a-zA-Z0-9_/-]+\.mp4(\?tag=[0-9]+)?$`)
)

type playerInfo struct {
	Title     string `json:"title"`
	Thumbnail string `json:"thumbnail_url,omitempty"`
	Author    string `json:"author,omitempty"`
	Video     string `json:"video,omitempty"`
	Duration  int    `json:"duration,omitempty"`
	Cover     []byte `json:"cover,omitempty"`
}

type previewFetcher struct {
	client    *http.Client
	userAgent string
}

func defaultPreviewFetcher(userAgent string) previewFetcher {
	return previewFetcher{
		client:    &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }},
		userAgent: userAgent,
	}
}

func metadataURL(kind, id string) string {
	if !board.ValidPlayerID(kind, id) {
		return ""
	}
	switch kind {
	case "x":
		return "https://api.fxtwitter.com/status/" + id
	case "imgur":
		return "https://i.imgur.com/" + id + ".jpg"
	case "youtube":
		return "https://www.youtube.com/oembed?format=json&url=" + url.QueryEscape("https://www.youtube.com/watch?v="+id)
	case "track", "album", "playlist":
		return "https://open.spotify.com/oembed?url=" + url.QueryEscape("https://open.spotify.com/"+kind+"/"+id)
	}
	return ""
}

func (f previewFetcher) read(ctx context.Context, address string, limit int64) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return nil, err
	}
	if f.userAgent != "" {
		req.Header.Set("User-Agent", f.userAgent)
	}
	resp, err := f.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return nil, errors.New("preview unavailable")
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if int64(len(data)) > limit {
		return nil, errors.New("preview too large")
	}
	return data, err
}

// fetch retrieves metadata and a sanitized JPEG cover for one public media ID.
func (f previewFetcher) fetch(ctx context.Context, kind, id string) (playerInfo, bool) {
	address := metadataURL(kind, id)
	if address == "" {
		return playerInfo{}, false
	}
	if kind == "imgur" {
		return f.fetchImgur(ctx, id, address)
	}
	data, err := f.read(ctx, address, 128<<10)
	if err != nil {
		return playerInfo{}, false
	}
	var meta playerInfo
	if kind == "x" {
		var ok bool
		meta, ok = tweetInfo(data, id)
		if !ok {
			return playerInfo{}, false
		}
	} else {
		var item struct {
			Title     string `json:"title"`
			Thumbnail string `json:"thumbnail_url"`
		}
		if json.Unmarshal(data, &item) != nil {
			return playerInfo{}, false
		}
		meta.Title = item.Title
		if coverURL.MatchString(item.Thumbnail) {
			meta.Thumbnail = item.Thumbnail
		}
	}
	if meta.Thumbnail != "" {
		img, err := f.read(ctx, meta.Thumbnail, 512<<10)
		if err == nil && http.DetectContentType(img) == "image/jpeg" {
			meta.Cover = img
		}
		meta.Thumbnail = ""
	}
	return meta, true
}

func (f previewFetcher) fetchImgur(ctx context.Context, id, thumbURL string) (playerInfo, bool) {
	info := playerInfo{Author: "Imgur"}
	if img, err := f.read(ctx, thumbURL, 512<<10); err == nil && http.DetectContentType(img) == "image/jpeg" {
		info.Cover = img
	}
	mp4URL := "https://i.imgur.com/" + id + ".mp4"
	if req, err := http.NewRequestWithContext(ctx, http.MethodHead, mp4URL, nil); err == nil {
		if f.userAgent != "" {
			req.Header.Set("User-Agent", f.userAgent)
		}
		if resp, err := f.client.Do(req); err == nil {
			_ = resp.Body.Close()
			if resp.StatusCode == http.StatusOK && strings.HasPrefix(resp.Header.Get("Content-Type"), "video/mp4") {
				info.Video = mp4URL
			}
		}
	}
	if info.Video == "" && len(info.Cover) == 0 {
		return playerInfo{}, false
	}
	return info, true
}

func tweetInfo(data []byte, id string) (playerInfo, bool) {
	var result struct {
		Tweet struct {
			ID        string `json:"id"`
			Text      string `json:"text"`
			Sensitive bool   `json:"possibly_sensitive"`
			Author    struct {
				Handle string `json:"screen_name"`
			} `json:"author"`
			Media struct {
				All []struct {
					Type      string  `json:"type"`
					URL       string  `json:"url"`
					Thumbnail string  `json:"thumbnail_url"`
					Duration  float64 `json:"duration"`
				} `json:"all"`
			} `json:"media"`
		} `json:"tweet"`
	}
	if json.Unmarshal(data, &result) != nil {
		return playerInfo{}, false
	}
	t := result.Tweet
	if t.ID != id || t.Sensitive || t.Author.Handle == "" {
		return playerInfo{}, false
	}
	info := playerInfo{Title: strings.TrimSpace(t.Text), Author: "@" + t.Author.Handle}
	if len(t.Media.All) > 0 {
		m := t.Media.All[0]
		if m.Type == "photo" && tweetImage.MatchString(m.URL) {
			info.Thumbnail = strings.Replace(m.URL, "?name=orig", "?name=small", 1)
		}
		if (m.Type == "video" || m.Type == "gif") && tweetVideo.MatchString(m.URL) {
			info.Video = m.URL
			info.Duration = int(m.Duration + 0.5)
			if tweetImage.MatchString(m.Thumbnail) {
				info.Thumbnail = m.Thumbnail
			}
		}
	}
	return info, true
}

// Providers only receive the public media ID. Ignore their HTML and never follow redirects.
func (s *Server) playerPreview(w http.ResponseWriter, r *http.Request, v *visitor) error {
	kind, id := r.PathValue("kind"), r.PathValue("mediaID")
	if !s.Store.Settings().Players || !board.ValidPlayerID(kind, id) {
		return board.ErrNotFound
	}
	info, cached := s.players.find(kind, id)
	if !cached {
		if !s.previews.allow(v.actor) {
			return tooManyRequests
		}
		info = s.players.load(r.Context(), kind, id)
	}
	if info == nil {
		return board.ErrNotFound
	}
	w.Header().Set("Cache-Control", "private, max-age=3600")
	writeJSON(w, r, http.StatusOK, info)
	return nil
}

const (
	previewTimeout  = 4 * time.Second
	previewLifetime = time.Hour
	previewRetry    = 5 * time.Minute
	maxPreviewBytes = 32 << 20
	previewOverhead = 1 << 10
)

// previewCache asks a provider once for all readers. It remembers failures too, as a nil info.
type previewCache struct {
	fetcher previewFetcher
	loading singleflight.Group
	mu      sync.Mutex
	size    int
	byKey   map[string]cachedPreview
}

type cachedPreview struct {
	info    *playerInfo
	expires time.Time
}

func (c *previewCache) find(kind, id string) (info *playerInfo, ok bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	p, ok := c.byKey[kind+"/"+id]
	return p.info, ok && time.Now().Before(p.expires)
}

func (c *previewCache) load(ctx context.Context, kind, id string) *playerInfo {
	key := kind + "/" + id
	v, _, _ := c.loading.Do(key, func() (any, error) {
		if info, ok := c.find(kind, id); ok {
			return info, nil
		}
		// Other readers wait for this result too, so it must survive the first one leaving.
		ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), previewTimeout)
		defer cancel()
		found, ok := c.fetcher.fetch(ctx, kind, id)
		if !ok {
			c.put(key, nil, previewRetry)
			return (*playerInfo)(nil), nil
		}
		c.put(key, &found, previewLifetime)
		return &found, nil
	})
	info, _ := v.(*playerInfo)
	return info
}

func (c *previewCache) put(key string, info *playerInfo, lifetime time.Duration) {
	size := previewOverhead
	if info != nil {
		size += len(info.Cover) + len(info.Title)
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	// shortcut: a full cache is emptied, and expired entries stay until then
	if c.byKey == nil || c.size+size > maxPreviewBytes {
		c.byKey, c.size = map[string]cachedPreview{}, 0
	}
	c.byKey[key] = cachedPreview{info, time.Now().Add(lifetime)}
	c.size += size
}
