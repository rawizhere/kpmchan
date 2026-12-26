package rooms

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"time"

	"github.com/rawizhere/kpmchan/internal/board"
)

const (
	videosAPI        = "https://www.googleapis.com/youtube/v3/videos"
	searchAPI        = "https://www.googleapis.com/youtube/v3/search"
	maxSearchResults = 6
	lookupTimeout    = 6 * time.Second
	maxAnswer        = 256 << 10

	videoMissing    = board.Invalid("Видео не найдено или закрыто автором.")
	videoNoEmbed    = board.Invalid("Автор запретил показ этого видео на других сайтах.")
	videoAgeLimited = board.Invalid("Видео с ограничением по возрасту не открывается в плеере.")
	videoLive       = board.Invalid("Прямые эфиры и премьеры пока не поддерживаются.")
	searchTooShort  = board.Invalid("Введите хотя бы 2 символа для поиска.")
	ErrYouTubeDown  = board.Invalid("YouTube сейчас не отвечает. Попробуйте позже.")
)

type Lookup interface {
	Video(ctx context.Context, id string) (board.Video, error)
	Search(ctx context.Context, query string) ([]board.Video, error)
}

type YouTube struct {
	key    string
	client *http.Client
}

func NewYouTube(key string) *YouTube {
	return &YouTube{key: key, client: &http.Client{Timeout: lookupTimeout}}
}

func (y *YouTube) Video(ctx context.Context, id string) (board.Video, error) {
	data, err := y.get(ctx, videosAPI, url.Values{"part": {"snippet,contentDetails,status"}, "id": {id}})
	if err != nil {
		if ctx.Err() != nil {
			return board.Video{}, err
		}
		slog.ErrorContext(ctx, "youtube lookup", "video", id, "err", err)
		return board.Video{}, ErrYouTubeDown
	}
	return parseVideo(data, id)
}

func (y *YouTube) Search(ctx context.Context, query string) ([]board.Video, error) {
	params := url.Values{
		"part":            {"snippet"},
		"type":            {"video"},
		"videoEmbeddable": {"true"},
		"maxResults":      {strconv.Itoa(maxSearchResults)},
		"q":               {query},
	}
	data, err := y.get(ctx, searchAPI, params)
	if err != nil {
		if ctx.Err() != nil {
			return nil, err
		}
		slog.ErrorContext(ctx, "youtube search", "err", err)
		return nil, ErrYouTubeDown
	}
	return parseSearch(data)
}

func (y *YouTube) get(ctx context.Context, endpoint string, query url.Values) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint+"?"+query.Encode(), nil)
	if err != nil {
		return nil, err
	}
	// The key stays out of the address, because errors and logs repeat addresses.
	req.Header.Set("X-Goog-Api-Key", y.key)
	resp, err := y.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("status %d", resp.StatusCode)
	}
	return io.ReadAll(io.LimitReader(resp.Body, maxAnswer))
}

func parseSearch(data []byte) ([]board.Video, error) {
	var answer struct {
		Items []struct {
			ID struct {
				VideoID string `json:"videoId"`
			} `json:"id"`
			Snippet struct {
				Title string `json:"title"`
			} `json:"snippet"`
		} `json:"items"`
	}
	if err := json.Unmarshal(data, &answer); err != nil {
		return nil, ErrYouTubeDown
	}
	out := make([]board.Video, 0, len(answer.Items))
	for _, item := range answer.Items {
		if !board.ValidPlayerID("youtube", item.ID.VideoID) {
			continue
		}
		out = append(out, board.Video{
			Video: item.ID.VideoID,
			Title: board.NormalizeLine(html.UnescapeString(item.Snippet.Title)),
		})
	}
	return out, nil
}

func parseVideo(data []byte, id string) (board.Video, error) {
	var answer struct {
		Items []struct {
			ID      string `json:"id"`
			Snippet struct {
				Title string `json:"title"`
				Live  string `json:"liveBroadcastContent"`
			} `json:"snippet"`
			ContentDetails struct {
				Duration string `json:"duration"`
				Rating   struct {
					YouTube string `json:"ytRating"`
				} `json:"contentRating"`
			} `json:"contentDetails"`
			Status struct {
				Embeddable bool   `json:"embeddable"`
				Privacy    string `json:"privacyStatus"`
			} `json:"status"`
		} `json:"items"`
	}
	if err := json.Unmarshal(data, &answer); err != nil {
		return board.Video{}, ErrYouTubeDown
	}
	if len(answer.Items) == 0 || answer.Items[0].ID != id || answer.Items[0].Status.Privacy == "private" {
		return board.Video{}, videoMissing
	}
	v := answer.Items[0]
	seconds, err := parseDuration(v.ContentDetails.Duration)
	switch {
	case !v.Status.Embeddable:
		return board.Video{}, videoNoEmbed
	case v.ContentDetails.Rating.YouTube == "ytAgeRestricted":
		return board.Video{}, videoAgeLimited
	case v.Snippet.Live != "none" || err != nil || seconds == 0:
		return board.Video{}, videoLive
	}
	return board.Video{Video: id, Title: board.NormalizeLine(v.Snippet.Title), Seconds: seconds}, nil
}

var isoDuration = regexp.MustCompile(`^P(?:(\d{1,3})D)?(?:T(?:(\d{1,4})H)?(?:(\d{1,4})M)?(?:(\d{1,4})S)?)?$`)

func parseDuration(text string) (int, error) {
	m := isoDuration.FindStringSubmatch(text)
	if m == nil {
		return 0, errors.New("unknown duration")
	}
	total := 0
	for i, unit := range []int{24 * 60 * 60, 60 * 60, 60, 1} {
		n, _ := strconv.Atoi(m[i+1])
		total += n * unit
	}
	return total, nil
}
