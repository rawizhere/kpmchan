package kpop

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"path"
	"regexp"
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
	ArtistID     int64
	ArtistName   string
	MonthlyPlays int64
	TotalPlays   int64
	DailyPlays   int64
	Source       string
}

type PlaysProvider interface {
	Name() string
	FetchChart(ctx context.Context) ([]ArtistPlay, error)
}

// SongPlay is the all-time play count of one song.
type SongPlay struct {
	TrackID string
	Title   string
	Plays   int64
	Source  string
	Date    string
}

type SongPlaysProvider interface {
	FetchSongs(ctx context.Context, spotifyArtistID string) ([]SongPlay, error)
}

type KworbProvider struct {
	URL    string
	remote *remote
}

func NewKworbProvider(chartURL string, client *http.Client) *KworbProvider {
	return &KworbProvider{URL: cmp.Or(chartURL, defaultKworbURL), remote: newRemote(client, playsTimeout)}
}

func (k *KworbProvider) Name() string { return "kworb" }

func (k *KworbProvider) FetchChart(ctx context.Context) ([]ArtistPlay, error) {
	data, err := k.remote.get(ctx, k.URL, "")
	if err != nil {
		return nil, err
	}
	return ParseKworbHTML(data)
}

// FetchSongs reads the page that kworb keeps for every artist next to its chart.
func (k *KworbProvider) FetchSongs(ctx context.Context, spotifyArtistID string) ([]SongPlay, error) {
	page, err := url.JoinPath(k.URL, "..", "artist", spotifyArtistID+"_songs.html")
	if err != nil {
		return nil, err
	}
	data, err := k.remote.get(ctx, page, "")
	if err != nil {
		return nil, err
	}
	return ParseKworbSongs(data)
}

var kworbUpdated = regexp.MustCompile(`Last updated:\s*(\d{4})/(\d{2})/(\d{2})`)

func ParseKworbSongs(data []byte) ([]SongPlay, error) {
	doc, err := goquery.NewDocumentFromReader(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	date := time.Now().UTC().Format(time.DateOnly)
	if m := kworbUpdated.FindSubmatch(data); m != nil {
		date = fmt.Sprintf("%s-%s-%s", m[1], m[2], m[3])
	}
	var out []SongPlay
	doc.Find("tr").Each(func(_ int, tr *goquery.Selection) {
		link := tr.Find(`a[href*="open.spotify.com/track/"]`).First()
		plays := parseCommaInt(tr.Find("td").Eq(1).Text())
		if link.Length() == 0 || plays <= 0 {
			return
		}
		out = append(out, SongPlay{TrackID: path.Base(link.AttrOr("href", "")), Title: strings.TrimSpace(link.Text()), Plays: plays, Source: "kworb.net", Date: date})
	})
	// Kworb has no empty artist pages, so this means that the layout changed.
	if len(out) == 0 {
		return nil, errors.New("kpop: kworb page has no songs")
	}
	return out, nil
}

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
	URL    string
	remote *remote
}

func NewStreamCloutProvider(apiURL string, client *http.Client) *StreamCloutProvider {
	return &StreamCloutProvider{URL: cmp.Or(apiURL, defaultStreamCloutURL), remote: newRemote(client, playsTimeout)}
}

func (s *StreamCloutProvider) Name() string { return "streamclout" }

func (s *StreamCloutProvider) FetchChart(ctx context.Context) ([]ArtistPlay, error) {
	data, err := s.remote.get(ctx, s.URL, "application/json")
	if err != nil {
		return nil, err
	}
	return ParseStreamCloutJSON(data)
}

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
