package board

import (
	"errors"
	"net/url"
	"strconv"
	"time"
)

const ReleaseLimit = 500

var Korea = time.FixedZone("KST", 9*3600)

// KoreanToday is midnight UTC of the current Korean date, the form in which release days are stored.
func KoreanToday() time.Time {
	y, m, d := time.Now().In(Korea).Date()
	return time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
}

type Release struct {
	PostID    int64
	Day       time.Time
	At        *time.Time
	Artist    string
	Kind      string
	Title     string
	Track     string
	YouTube   string `db:"youtube"`
	Spotify   string
	SourceURL string
	Cover     string
	ArtistIDs []int64
}

type ReleasePost struct {
	ID        int64
	Modified  time.Time
	SourceURL string
	CoverURL  string
	ArtistIDs []int64
	Releases  []Release
}

type ReleaseArtist struct {
	ID      int64
	Name    string
	Enabled bool
	Posts   int
}

type ReleaseFilter struct {
	Year     int
	Month    time.Month
	ArtistID int64
	Query    string
}

// ParseReleaseFilter reads what Path writes. An address without a filter means the current month.
func ParseReleaseFilter(q url.Values, today time.Time) (ReleaseFilter, error) {
	query := CutQuery(q.Get("q"))
	if !q.Has("year") && !q.Has("month") && !q.Has("artist") && query == "" {
		return ReleaseFilter{Year: today.Year(), Month: today.Month()}, nil
	}
	read := func(name string, low, high int64) (int64, error) {
		if q.Get(name) == "" {
			return 0, nil
		}
		n, err := strconv.ParseInt(q.Get(name), 10, 64)
		if err != nil || n < low || n > high {
			return 0, ErrNotFound
		}
		return n, nil
	}
	year, yearErr := read("year", 1990, 2100)
	month, monthErr := read("month", 1, 12)
	artist, artistErr := read("artist", 1, 1<<53)
	return ReleaseFilter{Year: int(year), Month: time.Month(month), ArtistID: artist, Query: query}, errors.Join(yearErr, monthErr, artistErr)
}

func (f ReleaseFilter) OneMonth() bool { return f.Year != 0 && f.Month != 0 }

func (f ReleaseFilter) Path() string {
	q := url.Values{}
	for name, n := range map[string]int64{"year": int64(f.Year), "month": int64(f.Month), "artist": f.ArtistID} {
		if n != 0 {
			q.Set(name, strconv.FormatInt(n, 10))
		}
	}
	if f.Query != "" {
		q.Set("q", f.Query)
	}
	return "/releases/?" + q.Encode()
}

func (f ReleaseFilter) ShiftMonth(by int) ReleaseFilter {
	at := time.Date(f.Year, f.Month+time.Month(by), 1, 0, 0, 0, 0, time.UTC)
	f.Year, f.Month = at.Year(), at.Month()
	return f
}

type ReleaseStatus struct {
	StartedAt  *time.Time
	FinishedAt *time.Time
	Error      string
	Posts      int
	Covers     int
}
