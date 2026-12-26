package releases

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/rawizhere/kpmchan/internal/board"
)

const (
	sourceURL     = "https://kpopofficial.com"
	userAgent     = "kpmchan-releases/1.0"
	indexPage     = 100
	detailPage    = 20
	maxIndexPages = 200
	maxAnswer     = 32 << 20
	maxCover      = 8 << 20
	httpTimeout   = time.Minute
	wpTime        = "2006-01-02T15:04:05"
)

type source struct {
	base   string
	client *http.Client
	pause  time.Duration
}

func newSource() *source {
	return &source{base: sourceURL, pause: 2 * time.Second, client: &http.Client{
		Timeout:       httpTimeout,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}}
}

type entry struct {
	ID       int64   `json:"id"`
	Modified string  `json:"modified_gmt"`
	Groups   []int64 `json:"group"`
	Soloists []int64 `json:"artist_solo"`
	modified time.Time
}

func (e entry) artists() []int64 { return append(slices.Clone(e.Groups), e.Soloists...) }

type rendered struct {
	Rendered string `json:"rendered"`
}

type detail struct {
	ID       int64    `json:"id"`
	Link     string   `json:"link"`
	Title    rendered `json:"title"`
	Content  rendered `json:"content"`
	Excerpt  rendered `json:"excerpt"`
	Embedded struct {
		Media []struct {
			SourceURL string `json:"source_url"`
		} `json:"wp:featuredmedia"`
	} `json:"_embedded"`
}

func (d detail) cover() string {
	if len(d.Embedded.Media) == 0 {
		return ""
	}
	return d.Embedded.Media[0].SourceURL
}

func (s *source) index(ctx context.Context) ([]entry, error) {
	var out []entry
	for page := 1; page <= maxIndexPages; page++ {
		var part []entry
		header, err := s.api(ctx, "album", url.Values{
			"per_page": {strconv.Itoa(indexPage)}, "page": {strconv.Itoa(page)}, "orderby": {"id"}, "_fields": {"id,modified_gmt,group,artist_solo"},
		}, &part)
		if err != nil {
			return nil, err
		}
		for i := range part {
			if part[i].modified, err = time.Parse(wpTime, part[i].Modified); err != nil {
				return nil, fmt.Errorf("post %d: %w", part[i].ID, err)
			}
		}
		out = append(out, part...)
		pages, _ := strconv.Atoi(header.Get("X-WP-TotalPages"))
		if page < pages {
			continue
		}
		if total, err := strconv.Atoi(header.Get("X-WP-Total")); err != nil || total != len(out) || total == 0 {
			return nil, fmt.Errorf("the source lists %q posts, got %d", header.Get("X-WP-Total"), len(out))
		}
		return out, nil
	}
	return nil, fmt.Errorf("the index is longer than %d pages", maxIndexPages)
}

func (s *source) details(ctx context.Context, ids []int64) ([]detail, error) {
	var out []detail
	_, err := s.api(ctx, "album", url.Values{
		"include": {join(ids)}, "per_page": {strconv.Itoa(len(ids))}, "_embed": {"wp:featuredmedia"},
		"_fields": {"id,link,title,content,excerpt,_links.wp:featuredmedia,_embedded.wp:featuredmedia"},
	}, &out)
	return out, err
}

func (s *source) artists(ctx context.Context, list string, ids []int64) ([]board.ReleaseArtist, error) {
	var out []board.ReleaseArtist
	for part := range slices.Chunk(ids, indexPage) {
		var terms []struct {
			ID   int64  `json:"id"`
			Name string `json:"name"`
		}
		_, err := s.api(ctx, list, url.Values{"include": {join(part)}, "per_page": {strconv.Itoa(len(part))}, "_fields": {"id,name"}}, &terms)
		if err != nil {
			return nil, err
		}
		for _, t := range terms {
			out = append(out, board.ReleaseArtist{ID: t.ID, Name: cleanName(html.UnescapeString(t.Name))})
		}
	}
	return out, nil
}

func (s *source) link(address string) string {
	if !strings.HasPrefix(address, s.base+"/") {
		return s.base
	}
	return address
}

func (s *source) cover(ctx context.Context, address string) ([]byte, error) {
	if !strings.HasPrefix(address, s.base+"/") {
		return nil, fmt.Errorf("cover on another site: %q", address)
	}
	_, body, err := s.get(ctx, address, maxCover)
	return body, err
}

func (s *source) api(ctx context.Context, list string, query url.Values, out any) (http.Header, error) {
	// The edge cache of the source answers a repeated address with an old copy.
	query.Set("_", strconv.FormatInt(time.Now().UnixMilli(), 10))
	header, body, err := s.get(ctx, s.base+"/wp-json/wp/v2/"+list+"?"+query.Encode(), maxAnswer)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", list, err)
	}
	if err := json.Unmarshal(body, out); err != nil {
		return nil, fmt.Errorf("%s: %w", list, err)
	}
	return header, nil
}

func (s *source) get(ctx context.Context, address string, limit int64) (http.Header, []byte, error) {
	select {
	case <-ctx.Done():
		return nil, nil, ctx.Err()
	case <-time.After(s.pause):
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return nil, nil, err
	}
	req.Header.Set("User-Agent", userAgent)
	resp, err := s.client.Do(req)
	if err != nil {
		return nil, nil, shortError(err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return nil, nil, fmt.Errorf("status %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err == nil && int64(len(body)) > limit {
		err = fmt.Errorf("the answer is larger than %d MB", limit>>20)
	}
	return resp.Header, body, err
}

func shortError(err error) error {
	if u, ok := errors.AsType[*url.Error](err); ok {
		return u.Err
	}
	return err
}

func join(ids []int64) string {
	parts := make([]string, len(ids))
	for i, id := range ids {
		parts[i] = strconv.FormatInt(id, 10)
	}
	return strings.Join(parts, ",")
}
