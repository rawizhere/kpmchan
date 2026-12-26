package board

import "time"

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
	From     time.Time
	Newest   bool
	Limit    int
}

type ReleaseStatus struct {
	StartedAt  *time.Time
	FinishedAt *time.Time
	Error      string
	Posts      int
	Covers     int
}
