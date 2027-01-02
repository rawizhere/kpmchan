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
	AgencyID       int64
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
	MonthlyPlays   int64
	Source         string
	ManualOverride bool
	UpdatedAt      time.Time
}

type Idol struct {
	ID             int64
	Slug           string
	StageName      string
	RealName       string
	RealNameKO     string
	Aliases        []string
	ArtistID       int64
	ArtistName     string
	BirthDate      string
	HeightCM       float64
	MBTI           string
	Country        string
	City           string
	DebutDate      string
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
	WikidataID     string
	Logo           string
	Source         string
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
	Views     int64
	Released  string
}

type Track struct {
	ID        int64
	SpotifyID string
	ArtistID  int64
	Artist    string
	Title     string
	Album     string
	Aliases   []string
	CoverURL  string
	Plays     int64
}

type SyncRun struct {
	ID         int64
	Source     string
	StartedAt  time.Time
	FinishedAt *time.Time
	Status     string
	Items      int
	Error      string
}

type EnrichResult struct {
	ArtistID       int64
	Name           string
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
	Photo          string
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
	SaveArtists(ctx context.Context, artists []Artist) error
	SaveIdols(ctx context.Context, idols []Idol) error
	SaveAgencies(ctx context.Context, agencies []Agency) error
	RecordSyncRun(ctx context.Context, run SyncRun) error
}

// CoverStore saves fetched remote images; *media.Library satisfies it.
type CoverStore interface {
	SaveCover(ctx context.Context, src []byte) (string, error)
}

type YouTubeLookup interface {
	Search(ctx context.Context, query string) ([]string, error)
}
