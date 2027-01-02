package kpop

import (
	"context"
	"time"
)

const (
	SourceManual      = "manual"
	SourceWikidata    = "wikidata"
	SourceMusicBrainz = "musicbrainz"
	SourceKastden     = "kastden"
	SourceKprofiles   = "kprofiles"

	defaultUserAgent = "pabochan/1.0 (+https://github.com/rawizhere/pabochan)"
)

type Artist struct {
	ID             int64
	Slug           string
	Name           string
	NameKO         string
	Aliases        []string
	ParentArtistID int64
	AgencyName     string
	DebutDate      string
	DisbandedDate  string
	Generation     int
	Fandom         string
	WikidataID     string
	MusicBrainzID  string
	SpotifyID      string
	YouTubeID      string
	Photo          string
	Popularity     int // 1-100 rank on the stored charts
	Source         string
	ManualOverride bool
	UpdatedAt      time.Time
}

type IdolProfile struct {
	RealName   string   `json:"real,omitempty"`
	RealNameKO string   `json:"real_ko,omitempty"`
	Aliases    []string `json:"aliases,omitempty"`
	HeightCM   float64  `json:"height_cm,omitempty"`
	MBTI       string   `json:"mbti,omitempty"`
	Country    string   `json:"country,omitempty"`
	City       string   `json:"city,omitempty"`
	DebutDate  string   `json:"debut,omitempty"`
	BirthDate  string   `json:"birth,omitempty"`
}

type Idol struct {
	IdolProfile
	ID             int64
	Slug           string
	StageName      string
	ArtistID       int64
	ArtistName     string
	WikidataID     string
	Photo          string
	Source         string
	ManualOverride bool
	UpdatedAt      time.Time
}

type Agency struct {
	ID             int64
	Slug           string
	Name           string
	Aliases        []string
	Holding        string
	Logo           string
	ManualOverride bool
	UpdatedAt      time.Time
}

type MV struct {
	ID        int64
	YouTubeID string
	ArtistID  int64
	Artist    string
	Title     string
	Aliases   []string
	Thumb     string
	Released  string
}

type Track struct {
	SpotifyID string
	Artist    string
	Title     string
	Album     string
	CoverURL  string
	Plays     int64
	// where and when Plays was read
	PlaysSource string
	PlaysDate   string
}

type SyncRun struct {
	Source     string
	StartedAt  time.Time
	FinishedAt *time.Time
	Status     string
	Items      int
	Error      string
}

type EnrichResult struct {
	ArtistID       int64
	NameKO         string
	Aliases        []string
	Generation     int
	ParentArtistID int64
	CompanyRaw     string
	DebutDate      string
	DisbandedDate  string
	Fandom         string
	WikidataID     string
	MusicBrainzID  string
	SpotifyID      string
	YouTubeID      string
	Source         string
	ManualOverride bool
	Err            error
}

type SearchHit struct {
	Kind      string `json:"kind"`
	ID        int64  `json:"id"`
	Slug      string `json:"slug,omitempty"`
	Name      string `json:"name"`
	Subtitle  string `json:"sub,omitempty"`
	Secondary string `json:"artist,omitempty"`
	Photo     string `json:"photo,omitempty"`
	External  string `json:"external,omitempty"`
}

type Snapshot struct {
	Artists  []Artist
	Idols    []Idol
	Agencies []Agency
	MVs      []MV
	Tracks   []Track
}

type Store interface {
	LoadCatalog(ctx context.Context) (Snapshot, error)
	GetArtistsByIDs(ctx context.Context, ids []int64) ([]Artist, error)
	SaveEnrichResults(ctx context.Context, results []EnrichResult) error
	SaveIdols(ctx context.Context, idols []Idol) error
	SaveArtistPlays(ctx context.Context, plays []ArtistPlay) error
	RecordSyncRun(ctx context.Context, run SyncRun) error
}

// CoverStore saves fetched remote images; *media.Library satisfies it.
type CoverStore interface {
	SaveCover(ctx context.Context, src []byte) (string, error)
}

type YouTubeLookup interface {
	Search(ctx context.Context, query string) ([]string, error)
}
