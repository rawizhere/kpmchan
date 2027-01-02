package store

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/rawizhere/pabochan/internal/board"
)

type SyncRun struct {
	Job        string          `db:"job"`
	StartedAt  *time.Time      `db:"started_at"`
	FinishedAt *time.Time      `db:"finished_at"`
	Error      string          `db:"error"`
	Summary    json.RawMessage `db:"summary"`
}

func (s *Store) StartSyncRun(ctx context.Context, job string) error {
	_, err := s.pool.Exec(ctx, `INSERT INTO sync_runs (job, started_at, error) VALUES ($1, now(), 'interrupted')
		ON CONFLICT (job) DO UPDATE SET started_at = now(), error = 'interrupted'`, job)
	return err
}

func (s *Store) FinishSyncRun(ctx context.Context, job, failure string, summary json.RawMessage) error {
	if len(summary) == 0 {
		summary = json.RawMessage(`{}`)
	}
	_, err := s.pool.Exec(ctx, `INSERT INTO sync_runs (job, finished_at, error, summary)
		VALUES ($1, CASE WHEN $2 = '' THEN now() ELSE NULL END, $2, $3)
		ON CONFLICT (job) DO UPDATE SET error = $2, summary = $3,
			finished_at = CASE WHEN $2 = '' THEN now() ELSE sync_runs.finished_at END`, job, failure, summary)
	return err
}

func (s *Store) SyncRuns(ctx context.Context) ([]SyncRun, error) {
	return list[SyncRun](ctx, s.pool, `SELECT job, started_at, finished_at, error, summary FROM sync_runs ORDER BY job`)
}

type KpopAgency struct {
	ID             int64     `db:"id"`
	Slug           string    `db:"slug"`
	Name           string    `db:"name"`
	HoldingID      *int64    `db:"holding_id"`
	LogoFileID     *int64    `db:"logo_file_id"`
	Aliases        []string  `db:"aliases"`
	ManualOverride bool      `db:"manual_override"`
	UpdatedAt      time.Time `db:"updated_at"`
}

func (s *Store) ListKpopAgencies(ctx context.Context) ([]KpopAgency, error) {
	return list[KpopAgency](ctx, s.pool, `SELECT id, slug, name, holding_id, logo_file_id, aliases, manual_override, updated_at
		FROM kpop_agencies ORDER BY lower(name), id`)
}

func (s *Store) UpsertKpopAgency(ctx context.Context, a KpopAgency) (int64, error) {
	if a.Aliases == nil {
		a.Aliases = []string{}
	}
	id, err := value[int64](ctx, s.pool, `INSERT INTO kpop_agencies (slug, name, holding_id, logo_file_id, aliases, manual_override, updated_at)
		VALUES ($1, $2, $3, $4, $5, $6, now())
		ON CONFLICT (slug) DO UPDATE SET
			name = excluded.name,
			holding_id = COALESCE(excluded.holding_id, kpop_agencies.holding_id),
			logo_file_id = COALESCE(excluded.logo_file_id, kpop_agencies.logo_file_id),
			aliases = CASE WHEN cardinality(excluded.aliases) > 0 THEN excluded.aliases ELSE kpop_agencies.aliases END,
			manual_override = excluded.manual_override,
			updated_at = now()
		WHERE NOT kpop_agencies.manual_override OR excluded.manual_override
		RETURNING id`, a.Slug, a.Name, a.HoldingID, a.LogoFileID, a.Aliases, a.ManualOverride)
	if errors.Is(err, board.ErrNotFound) {
		return value[int64](ctx, s.pool, `SELECT id FROM kpop_agencies WHERE slug = $1`, a.Slug)
	}
	return id, err
}

type KpopIdol struct {
	Profile        json.RawMessage `db:"profile"`
	ID             int64           `db:"id"`
	Slug           string          `db:"slug"`
	Stage          string          `db:"stage"`
	MainArtistID   *int64          `db:"main_artist_id"`
	ArtistIDs      []int64         `db:"artist_ids"`
	PhotoFileID    *int64          `db:"photo_file_id"`
	BirthYear      *int            `db:"birth_year"`
	WikidataID     string          `db:"wikidata_id"`
	Source         string          `db:"source"`
	ManualOverride bool            `db:"manual_override"`
	UpdatedAt      time.Time       `db:"updated_at"`
}

func (s *Store) ListKpopIdols(ctx context.Context) ([]KpopIdol, error) {
	return list[KpopIdol](ctx, s.pool, `SELECT id, slug, stage, profile, main_artist_id, artist_ids, photo_file_id, birth_year, wikidata_id, source, manual_override, updated_at
		FROM kpop_idols ORDER BY lower(stage), id`)
}

func (s *Store) UpsertKpopIdol(ctx context.Context, i KpopIdol) (int64, error) {
	if i.ArtistIDs == nil {
		i.ArtistIDs = []int64{}
	}
	if len(i.Profile) == 0 {
		i.Profile = json.RawMessage(`{}`)
	}
	id, err := value[int64](ctx, s.pool, `INSERT INTO kpop_idols (slug, stage, main_artist_id, artist_ids, photo_file_id, birth_year, wikidata_id, source, manual_override, updated_at, profile)
 VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, now(), $10)
		ON CONFLICT (slug) DO UPDATE SET
			stage = excluded.stage,
 profile=kpop_idols.profile || excluded.profile,
			main_artist_id = COALESCE(excluded.main_artist_id, kpop_idols.main_artist_id),
			artist_ids = CASE WHEN cardinality(excluded.artist_ids) > 0 THEN excluded.artist_ids ELSE kpop_idols.artist_ids END,
			photo_file_id = COALESCE(excluded.photo_file_id, kpop_idols.photo_file_id),
			birth_year = COALESCE(excluded.birth_year, kpop_idols.birth_year),
			wikidata_id = COALESCE(NULLIF(excluded.wikidata_id, ''), kpop_idols.wikidata_id),
			source = COALESCE(NULLIF(excluded.source, ''), kpop_idols.source),
			manual_override = excluded.manual_override,
			updated_at = now()
		WHERE NOT kpop_idols.manual_override OR excluded.manual_override
		RETURNING id`, i.Slug, i.Stage, i.MainArtistID, i.ArtistIDs, i.PhotoFileID, i.BirthYear, i.WikidataID, i.Source, i.ManualOverride, i.Profile)
	if errors.Is(err, board.ErrNotFound) {
		return value[int64](ctx, s.pool, `SELECT id FROM kpop_idols WHERE slug = $1`, i.Slug)
	}
	return id, err
}

type KpopTrack struct {
	SongKey        string          `db:"song_key"`
	URI            *string         `db:"uri"`
	TrackID        string          `db:"track_id"`
	Artist         string          `db:"artist"`
	Name           string          `db:"name"`
	ImgFileID      *int64          `db:"img_file_id"`
	ArtistIDs      []string        `db:"artist_ids"`
	Plays          *int64          `db:"plays"`
	PlaysStatus    string          `db:"plays_status"`
	PlaysSource    string          `db:"plays_source"`
	PlaysDate      string          `db:"plays_date"`
	PlaysCheckedAt *time.Time      `db:"plays_checked_at"`
	PlaysError     string          `db:"plays_error"`
	PlaysMeta      json.RawMessage `db:"plays_meta"`
	ManualOverride bool            `db:"manual_override"`
	UpdatedAt      time.Time       `db:"updated_at"`
}

// sameTrack is false when a song gets another recording, whose plays are not known yet.
const sameTrack = `(excluded.track_id = '' OR kpop_tracks.track_id IN ('', excluded.track_id))`

func (s *Store) UpsertKpopTrack(ctx context.Context, t KpopTrack) error {
	if t.ArtistIDs == nil {
		t.ArtistIDs = []string{}
	}
	if len(t.PlaysMeta) == 0 {
		t.PlaysMeta = json.RawMessage(`{}`)
	}
	_, err := s.pool.Exec(ctx, `INSERT INTO kpop_tracks (song_key, uri, track_id, artist, name, img_file_id, artist_ids, plays, plays_status, plays_source, plays_date, plays_checked_at, plays_error, plays_meta, manual_override, updated_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, now())
		ON CONFLICT (song_key) DO UPDATE SET
			uri = COALESCE(excluded.uri, kpop_tracks.uri),
			track_id = COALESCE(NULLIF(excluded.track_id, ''), kpop_tracks.track_id),
			artist = excluded.artist,
			name = excluded.name,
			img_file_id = COALESCE(excluded.img_file_id, kpop_tracks.img_file_id),
			artist_ids = CASE WHEN cardinality(excluded.artist_ids) > 0 THEN excluded.artist_ids ELSE kpop_tracks.artist_ids END,
			plays = CASE WHEN `+sameTrack+` THEN kpop_tracks.plays END,
			plays_source = CASE WHEN `+sameTrack+` THEN kpop_tracks.plays_source ELSE '' END,
			plays_date = CASE WHEN `+sameTrack+` THEN kpop_tracks.plays_date ELSE '' END,
			plays_status = CASE WHEN `+sameTrack+` THEN kpop_tracks.plays_status ELSE '' END,
			updated_at = now()
		WHERE NOT kpop_tracks.manual_override OR excluded.manual_override`,
		t.SongKey, t.URI, t.TrackID, t.Artist, t.Name, t.ImgFileID, t.ArtistIDs, t.Plays, t.PlaysStatus, t.PlaysSource, t.PlaysDate, t.PlaysCheckedAt, t.PlaysError, t.PlaysMeta, t.ManualOverride)
	return err
}

func (s *Store) ListKpopTracks(ctx context.Context) ([]KpopTrack, error) {
	return list[KpopTrack](ctx, s.pool, `SELECT song_key, uri, track_id, artist, name, img_file_id, artist_ids, plays, plays_status, plays_source, plays_date, plays_checked_at, plays_error, plays_meta, manual_override, updated_at
		FROM kpop_tracks ORDER BY artist, name, song_key`)
}

type TrackPlaysUpdate struct {
	SongKey        string
	Plays          *int64
	Status         string
	Source         string
	Date           string
	Failure        string
	Meta           json.RawMessage
	ManualOverride bool
}

func (s *Store) UpdateTrackPlays(ctx context.Context, u TrackPlaysUpdate) error {
	meta := u.Meta
	if len(meta) == 0 {
		meta = json.RawMessage(`{}`)
	}
	if u.ManualOverride {
		return mustAffect(s.pool.Exec(ctx, `UPDATE kpop_tracks SET
			plays = $2, plays_status = $3, plays_source = $4, plays_date = $5,
			plays_checked_at = now(), plays_error = $6, plays_meta = $7,
			manual_override = true, updated_at = now()
			WHERE song_key = $1`, u.SongKey, u.Plays, u.Status, u.Source, u.Date, u.Failure, meta))
	}
	_, err := s.pool.Exec(ctx, `UPDATE kpop_tracks SET
		plays = $2, plays_status = $3, plays_source = $4, plays_date = $5,
		plays_checked_at = now(), plays_error = $6, plays_meta = $7, updated_at = now()
		WHERE song_key = $1 AND NOT manual_override`, u.SongKey, u.Plays, u.Status, u.Source, u.Date, u.Failure, meta)
	return err
}

// KpopArtistKinds are the values of release_artists.kind.
var KpopArtistKinds = []string{"group", "subunit", "solo"}

type KpopArtist struct {
	ID             int64      `db:"id"`
	Name           string     `db:"name"`
	Enabled        bool       `db:"enabled"`
	SourceID       *int64     `db:"source_id"`
	DebutDate      string     `db:"debut_date"`
	DisbandedDate  string     `db:"disbanded_date"`
	Fandom         string     `db:"fandom"`
	SpotifyID      string     `db:"spotify_id"`
	YouTubeID      string     `db:"youtube_channel_id"`
	Slug           *string    `db:"slug"`
	NameKO         string     `db:"name_ko"`
	Kind           string     `db:"kind"`
	ParentArtistID *int64     `db:"parent_artist_id"`
	DebutYear      *int       `db:"debut_year"`
	Generation     *int       `db:"generation"`
	CompanyRaw     string     `db:"company_raw"`
	Aliases        []string   `db:"aliases"`
	AgencyIDs      []int64    `db:"agency_ids"`
	PhotoFileID    *int64     `db:"photo_file_id"`
	MBID           string     `db:"mbid"`
	WikidataID     string     `db:"wikidata_id"`
	SpotifyPop     *int       `db:"spotify_pop"`
	SpotifyPopAt   *time.Time `db:"spotify_pop_at"`
	EnrichedAt     *time.Time `db:"enriched_at"`
	Source         string     `db:"source"`
	ManualOverride bool       `db:"manual_override"`
}

const kpopArtistColumns = `id, name, enabled, source_id, slug, name_ko, kind, parent_artist_id, debut_year, generation,
	company_raw, aliases, agency_ids, photo_file_id, mbid, wikidata_id, spotify_pop, spotify_pop_at, enriched_at, source, manual_override,
	debut_date, disbanded_date, fandom, spotify_id, youtube_channel_id`

func (s *Store) ListKpopArtists(ctx context.Context) ([]KpopArtist, error) {
	return list[KpopArtist](ctx, s.pool, `SELECT `+kpopArtistColumns+` FROM release_artists ORDER BY lower(name), id`)
}

func (s *Store) UpsertKpopArtist(ctx context.Context, a KpopArtist) (int64, error) {
	if a.Aliases == nil {
		a.Aliases = []string{}
	}
	if a.AgencyIDs == nil {
		a.AgencyIDs = []int64{}
	}
	kind, source := a.Kind, a.Source
	if a.Kind == "" {
		a.Kind = "group"
	}
	if a.Source == "" {
		a.Source = "releases"
	}
	var id int64
	err := s.pagesTx(ctx, func(tx *pageTx) error {
		if a.ID == 0 {
			if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('kpop_artist_id'))`); err != nil {
				return err
			}
			var existing int64
			var err error
			if a.SourceID != nil {
				existing, err = value[int64](ctx, tx, `SELECT id FROM release_artists WHERE source_id = $1`, *a.SourceID)
				if err != nil && !errors.Is(err, board.ErrNotFound) {
					return err
				}
			}
			if existing == 0 && a.Slug != nil {
				existing, err = value[int64](ctx, tx, `SELECT id FROM release_artists WHERE slug = $1`, *a.Slug)
				if err != nil && !errors.Is(err, board.ErrNotFound) {
					return err
				}
			}
			if existing != 0 {
				a.ID = existing
			} else {
				// Lower ids belong to the release calendar's source.
				next, err := value[int64](ctx, tx, `SELECT GREATEST(MAX(id), 1000000000) + 1 FROM release_artists`)
				if err != nil {
					return err
				}
				a.ID = next
			}
		}
		var err error
		id, err = value[int64](ctx, tx, `INSERT INTO release_artists (
			id, name, enabled, source_id, slug, name_ko, kind, parent_artist_id, debut_year, generation,
			company_raw, aliases, agency_ids, photo_file_id, mbid, wikidata_id, spotify_pop, spotify_pop_at, enriched_at, source, manual_override,
			debut_date, disbanded_date, fandom, spotify_id, youtube_channel_id
		) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18,$19,$20,$21,$22,$23,$24,$25,$26)
		ON CONFLICT (id) DO UPDATE SET
			name = excluded.name,
			source_id = COALESCE(excluded.source_id, release_artists.source_id),
			slug = COALESCE(excluded.slug, release_artists.slug),
			name_ko = COALESCE(NULLIF(excluded.name_ko, ''), release_artists.name_ko),
			kind = COALESCE(NULLIF($27, ''), release_artists.kind),
			parent_artist_id = COALESCE(excluded.parent_artist_id, release_artists.parent_artist_id),
			debut_year = COALESCE(excluded.debut_year, release_artists.debut_year),
			generation = COALESCE(excluded.generation, release_artists.generation),
			company_raw = COALESCE(NULLIF(excluded.company_raw, ''), release_artists.company_raw),
			aliases = CASE WHEN cardinality(excluded.aliases) > 0 THEN excluded.aliases ELSE release_artists.aliases END,
			agency_ids = CASE WHEN cardinality(excluded.agency_ids) > 0 THEN excluded.agency_ids ELSE release_artists.agency_ids END,
			debut_date = COALESCE(NULLIF(excluded.debut_date, ''), release_artists.debut_date),
			disbanded_date = COALESCE(NULLIF(excluded.disbanded_date, ''), release_artists.disbanded_date),
			fandom = COALESCE(NULLIF(excluded.fandom, ''), release_artists.fandom),
			spotify_id = COALESCE(NULLIF(excluded.spotify_id, ''), release_artists.spotify_id),
			youtube_channel_id = COALESCE(NULLIF(excluded.youtube_channel_id, ''), release_artists.youtube_channel_id),
			photo_file_id = COALESCE(excluded.photo_file_id, release_artists.photo_file_id),
			mbid = CASE WHEN excluded.mbid <> '' THEN excluded.mbid ELSE release_artists.mbid END,
			wikidata_id = CASE WHEN excluded.wikidata_id <> '' THEN excluded.wikidata_id ELSE release_artists.wikidata_id END,
			spotify_pop = COALESCE(excluded.spotify_pop, release_artists.spotify_pop),
			spotify_pop_at = COALESCE(excluded.spotify_pop_at, release_artists.spotify_pop_at),
			manual_override = excluded.manual_override,
			source = COALESCE(NULLIF($28, ''), release_artists.source)
		WHERE NOT release_artists.manual_override OR excluded.manual_override
		RETURNING id`,
			a.ID, a.Name, a.Enabled, a.SourceID, a.Slug, a.NameKO, a.Kind, a.ParentArtistID, a.DebutYear, a.Generation,
			a.CompanyRaw, a.Aliases, a.AgencyIDs, a.PhotoFileID, a.MBID, a.WikidataID, a.SpotifyPop, a.SpotifyPopAt, a.EnrichedAt, a.Source, a.ManualOverride,
			a.DebutDate, a.DisbandedDate, a.Fandom, a.SpotifyID, a.YouTubeID, kind, source)
		if errors.Is(err, board.ErrNotFound) {
			tx.threads()
			id = a.ID
			return nil
		}
		if err != nil {
			return err
		}
		tx.lists()
		return nil
	})
	return id, err
}

type KpopArtistEnrichment struct {
	ID            int64
	MBID          string
	WikidataID    string
	Aliases       []string
	Generation    *int
	CompanyRaw    string
	EnrichedAt    time.Time
	NameKO        string
	DebutDate     string
	DisbandedDate string
	Fandom        string
	SpotifyID     string
	YouTubeID     string
}

func (s *Store) UpdateKpopArtistEnrichment(ctx context.Context, e KpopArtistEnrichment) error {
	var aliases []string
	if len(e.Aliases) > 0 {
		aliases = e.Aliases
	}
	_, err := s.pool.Exec(ctx, `UPDATE release_artists SET
		mbid = CASE WHEN $2 <> '' THEN $2 ELSE mbid END,
		wikidata_id = CASE WHEN $3 <> '' THEN $3 ELSE wikidata_id END,
		aliases = CASE WHEN $4::text[] IS NOT NULL AND array_length($4::text[], 1) > 0 THEN $4::text[] ELSE aliases END,
		generation = COALESCE($5, generation),
		company_raw = CASE WHEN $6 <> '' THEN $6 ELSE company_raw END,
		enriched_at = $7,
		name_ko = CASE WHEN name_ko = '' THEN $8 ELSE name_ko END,
		debut_date = COALESCE(NULLIF($9, ''), debut_date),
		debut_year = COALESCE(debut_year, substring($9 from '^[0-9]{4}')::int),
		disbanded_date = COALESCE(NULLIF($10, ''), disbanded_date),
		fandom = COALESCE(NULLIF($11, ''), fandom),
		spotify_id = COALESCE(NULLIF($12, ''), spotify_id),
		youtube_channel_id = COALESCE(NULLIF($13, ''), youtube_channel_id)
		WHERE id = $1 AND NOT manual_override`,
		e.ID, e.MBID, e.WikidataID, aliases, e.Generation, e.CompanyRaw, e.EnrichedAt,
		e.NameKO, e.DebutDate, e.DisbandedDate, e.Fandom, e.SpotifyID, e.YouTubeID)
	return err
}

func (s *Store) UnenrichedArtistIDs(ctx context.Context) ([]int64, error) {
	return column[int64](ctx, s.pool, `SELECT id FROM release_artists WHERE enriched_at IS NULL AND NOT manual_override ORDER BY id`)
}

// SetMissingIdolPhoto never replaces a photo.
func (s *Store) SetMissingIdolPhoto(ctx context.Context, idolID, fileID int64) error {
	_, err := s.pool.Exec(ctx, `UPDATE kpop_idols SET photo_file_id = $2, updated_at = now() WHERE id = $1 AND photo_file_id IS NULL AND NOT manual_override`, idolID, fileID)
	return err
}

type KpopMV struct {
	ID            int64      `db:"id"`
	PostID        *int64     `db:"post_id"`
	Position      int        `db:"position"`
	Day           time.Time  `db:"day"`
	At            *time.Time `db:"at"`
	Artist        string     `db:"artist"`
	ArtistID      *int64     `db:"artist_id"`
	Kind          string     `db:"kind"`
	Title         string     `db:"title"`
	Track         string     `db:"track"`
	YouTube       string     `db:"youtube"`
	Spotify       string     `db:"spotify"`
	MVCoverFileID *int64     `db:"mv_cover_file_id"`
	MVAliases     []string   `db:"mv_aliases"`
	InPlaylist    bool       `db:"in_playlist"`
}

// ListKpopMVs prefers a catalog row to the calendar rows of the same video, which a calendar check rewrites.
// The calendar stores links and the catalog ids. Both end with the 11 characters of the id.
func (s *Store) ListKpopMVs(ctx context.Context) ([]KpopMV, error) {
	return list[KpopMV](ctx, s.pool, `SELECT id, post_id, position, day, at, artist, artist_id, kind, title, track, youtube, spotify, mv_cover_file_id, mv_aliases, in_playlist
		FROM releases r WHERE youtube <> '' AND (post_id IS NULL OR NOT EXISTS (
			SELECT FROM releases mv WHERE right(mv.youtube, 11) = right(r.youtube, 11) AND mv.post_id IS NULL))
		ORDER BY day DESC, at DESC NULLS LAST, id DESC`)
}

func (s *Store) UpsertKpopMV(ctx context.Context, mv KpopMV) (int64, error) {
	if mv.MVAliases == nil {
		mv.MVAliases = []string{}
	}
	var id int64
	err := s.pagesTx(ctx, func(tx *pageTx) error {
		var err error
		if mv.ID > 0 {
			id, err = value[int64](ctx, tx, `UPDATE releases SET
				day = $2, at = $3, artist = $4, artist_id = $5, kind = $6, title = $7, track = $8,
				youtube = $9, spotify = $10, mv_cover_file_id = $11, mv_aliases = $12, in_playlist = $13
				WHERE id = $1 RETURNING id`,
				mv.ID, mv.Day, mv.At, mv.Artist, mv.ArtistID, mv.Kind, mv.Title, mv.Track, mv.YouTube, mv.Spotify, mv.MVCoverFileID, mv.MVAliases, mv.InPlaylist)
		} else {
			id, err = value[int64](ctx, tx, `INSERT INTO releases (post_id, position, day, at, artist, artist_id, kind, title, track, youtube, spotify, mv_cover_file_id, mv_aliases, in_playlist)
				VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14) RETURNING id`,
				mv.PostID, mv.Position, mv.Day, mv.At, mv.Artist, mv.ArtistID, mv.Kind, mv.Title, mv.Track, mv.YouTube, mv.Spotify, mv.MVCoverFileID, mv.MVAliases, mv.InPlaylist)
		}
		if err != nil {
			return err
		}
		tx.lists()
		return nil
	})
	return id, err
}

// FilesByIDs returns files with only the fields that make up their names.
func (s *Store) FilesByIDs(ctx context.Context, ids []int64) (map[int64]board.File, error) {
	out := make(map[int64]board.File, len(ids))
	if len(ids) == 0 {
		return out, nil
	}
	rows, err := list[struct {
		ID       int64  `db:"id"`
		SHA256   string `db:"sha256"`
		Ext      string `db:"ext"`
		ThumbExt string `db:"thumb_ext"`
	}](ctx, s.pool, `SELECT id, sha256, ext, thumb_ext FROM files WHERE id = ANY($1)`, ids)
	if err != nil {
		return nil, err
	}
	for _, r := range rows {
		out[r.ID] = board.File{SHA256: r.SHA256, Ext: r.Ext, ThumbExt: r.ThumbExt}
	}
	return out, nil
}

type KpopArtistPlay struct {
	ArtistID              int64
	Source                string
	Monthly, Total, Daily int64
}

// SaveKpopArtistPlays keeps the latest chart row per artist and source, all or none.
func (s *Store) SaveKpopArtistPlays(ctx context.Context, plays []KpopArtistPlay) error {
	return s.pagesTx(ctx, func(tx *pageTx) error {
		tx.threads()
		if len(plays) == 0 {
			return nil
		}
		if _, err := tx.Exec(ctx, `DELETE FROM kpop_artist_plays WHERE source=$1`, plays[0].Source); err != nil {
			return err
		}
		for _, p := range plays {
			if p.Source != plays[0].Source {
				return errors.New("mixed chart sources")
			}
			if _, err := tx.Exec(ctx, `INSERT INTO kpop_artist_plays (artist_id, source, monthly_plays, total_plays, daily_plays)
				VALUES ($1, $2, $3, $4, $5)
				ON CONFLICT (artist_id, source) DO UPDATE SET monthly_plays = excluded.monthly_plays,
					total_plays = excluded.total_plays, daily_plays = excluded.daily_plays, checked_at = now()`,
				p.ArtistID, p.Source, p.Monthly, p.Total, p.Daily); err != nil {
				return err
			}
		}
		return nil
	})
}

// KpopArtistPopularity ranks artists 1-100 within each chart, preferring charts of monthly listeners.
func (s *Store) KpopArtistPopularity(ctx context.Context) (map[int64]int, error) {
	rows, err := list[struct {
		ID    int64 `db:"artist_id"`
		Score int   `db:"score"`
	}](ctx, s.pool, `SELECT DISTINCT ON (artist_id) artist_id, score FROM (
			SELECT artist_id, source, monthly_plays > 0 AS monthly,
				GREATEST(1, round(100 * cume_dist() OVER (PARTITION BY source ORDER BY
					COALESCE(NULLIF(monthly_plays, 0), NULLIF(daily_plays, 0), total_plays))))::int AS score
			FROM kpop_artist_plays) ranked
		ORDER BY artist_id, monthly DESC, source`)
	if err != nil {
		return nil, err
	}
	out := make(map[int64]int, len(rows))
	for _, r := range rows {
		out[r.ID] = r.Score
	}
	return out, nil
}

// The Edit functions save every field that staff see, so unlike the upserts they can also clear one.

func (s *Store) EditKpopArtist(ctx context.Context, a KpopArtist) error {
	return s.editCatalog(ctx, `UPDATE release_artists SET name = $2, slug = $3, name_ko = $4, kind = $5, parent_artist_id = $6,
		debut_date = $7, debut_year = substring($7 from '^[0-9]{4}')::int, disbanded_date = $8, generation = $9, company_raw = $10, agency_ids = $11, aliases = $12,
		fandom = $13, spotify_id = $14, youtube_channel_id = $15, wikidata_id = $16, photo_file_id = $17, manual_override = $18 WHERE id = $1`,
		a.ID, a.Name, a.Slug, a.NameKO, a.Kind, a.ParentArtistID, a.DebutDate, a.DisbandedDate, a.Generation, a.CompanyRaw, a.AgencyIDs, a.Aliases,
		a.Fandom, a.SpotifyID, a.YouTubeID, a.WikidataID, a.PhotoFileID, a.ManualOverride)
}

func (s *Store) EditKpopAgency(ctx context.Context, a KpopAgency) error {
	return s.editCatalog(ctx, `UPDATE kpop_agencies SET slug = $2, name = $3, holding_id = $4, logo_file_id = $5, aliases = $6, manual_override = $7, updated_at = now() WHERE id = $1`,
		a.ID, a.Slug, a.Name, a.HoldingID, a.LogoFileID, a.Aliases, a.ManualOverride)
}

func (s *Store) EditKpopIdol(ctx context.Context, i KpopIdol) error {
	return s.editCatalog(ctx, `UPDATE kpop_idols SET slug = $2, stage = $3, profile = $4, main_artist_id = $5, artist_ids = $6, photo_file_id = $7,
		birth_year = $8, wikidata_id = $9, manual_override = $10, updated_at = now() WHERE id = $1`,
		i.ID, i.Slug, i.Stage, i.Profile, i.MainArtistID, i.ArtistIDs, i.PhotoFileID, i.BirthYear, i.WikidataID, i.ManualOverride)
}

func (s *Store) EditKpopTrack(ctx context.Context, t KpopTrack) error {
	return s.editCatalog(ctx, `UPDATE kpop_tracks SET artist = $2, name = $3, uri = $4, track_id = $5, plays = $6, plays_source = $7, plays_date = $8,
		plays_status = CASE WHEN $6::bigint IS NULL THEN '' ELSE 'ok' END, plays_error = '', manual_override = $9, updated_at = now() WHERE song_key = $1`,
		t.SongKey, t.Artist, t.Name, t.URI, t.TrackID, t.Plays, t.PlaysSource, t.PlaysDate, t.ManualOverride)
}

func (s *Store) editCatalog(ctx context.Context, query string, args ...any) error {
	err := s.pagesTx(ctx, func(tx *pageTx) error {
		tx.lists()
		return mustAffect(tx.Exec(ctx, query, args...))
	})
	if isUnique(err) {
		return board.Invalid("This slug is taken.")
	}
	return err
}
