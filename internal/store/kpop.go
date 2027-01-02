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
			holding_id = excluded.holding_id,
			logo_file_id = COALESCE(excluded.logo_file_id, kpop_agencies.logo_file_id),
			aliases = excluded.aliases,
			updated_at = now()
		WHERE NOT kpop_agencies.manual_override OR excluded.manual_override
		RETURNING id`, a.Slug, a.Name, a.HoldingID, a.LogoFileID, a.Aliases, a.ManualOverride)
	if errors.Is(err, board.ErrNotFound) {
		return value[int64](ctx, s.pool, `SELECT id FROM kpop_agencies WHERE slug = $1`, a.Slug)
	}
	return id, err
}

type KpopIdol struct {
	ID             int64     `db:"id"`
	Slug           string    `db:"slug"`
	Stage          string    `db:"stage"`
	MainArtistID   *int64    `db:"main_artist_id"`
	ArtistIDs      []int64   `db:"artist_ids"`
	PhotoFileID    *int64    `db:"photo_file_id"`
	BirthYear      *int      `db:"birth_year"`
	WikidataID     string    `db:"wikidata_id"`
	Source         string    `db:"source"`
	ManualOverride bool      `db:"manual_override"`
	UpdatedAt      time.Time `db:"updated_at"`
}

func (s *Store) ListKpopIdols(ctx context.Context) ([]KpopIdol, error) {
	return list[KpopIdol](ctx, s.pool, `SELECT id, slug, stage, main_artist_id, artist_ids, photo_file_id, birth_year, wikidata_id, source, manual_override, updated_at
		FROM kpop_idols ORDER BY lower(stage), id`)
}

func (s *Store) UpsertKpopIdol(ctx context.Context, i KpopIdol) (int64, error) {
	if i.ArtistIDs == nil {
		i.ArtistIDs = []int64{}
	}
	id, err := value[int64](ctx, s.pool, `INSERT INTO kpop_idols (slug, stage, main_artist_id, artist_ids, photo_file_id, birth_year, wikidata_id, source, manual_override, updated_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, now())
		ON CONFLICT (slug) DO UPDATE SET
			stage = excluded.stage,
			main_artist_id = excluded.main_artist_id,
			artist_ids = excluded.artist_ids,
			photo_file_id = COALESCE(excluded.photo_file_id, kpop_idols.photo_file_id),
			birth_year = excluded.birth_year,
			wikidata_id = excluded.wikidata_id,
			source = excluded.source,
			updated_at = now()
		WHERE NOT kpop_idols.manual_override OR excluded.manual_override
		RETURNING id`, i.Slug, i.Stage, i.MainArtistID, i.ArtistIDs, i.PhotoFileID, i.BirthYear, i.WikidataID, i.Source, i.ManualOverride)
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
			track_id = excluded.track_id,
			artist = excluded.artist,
			name = excluded.name,
			img_file_id = COALESCE(excluded.img_file_id, kpop_tracks.img_file_id),
			artist_ids = excluded.artist_ids,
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

type KpopArtist struct {
	ID             int64      `db:"id"`
	Name           string     `db:"name"`
	Enabled        bool       `db:"enabled"`
	SourceID       *int64     `db:"source_id"`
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
	company_raw, aliases, agency_ids, photo_file_id, mbid, wikidata_id, spotify_pop, spotify_pop_at, enriched_at, source, manual_override`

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
				next, err := value[int64](ctx, tx, `SELECT COALESCE(MAX(id), 0) + 1 FROM release_artists`)
				if err != nil {
					return err
				}
				a.ID = next
			}
		}
		var err error
		id, err = value[int64](ctx, tx, `INSERT INTO release_artists (
			id, name, enabled, source_id, slug, name_ko, kind, parent_artist_id, debut_year, generation,
			company_raw, aliases, agency_ids, photo_file_id, mbid, wikidata_id, spotify_pop, spotify_pop_at, enriched_at, source, manual_override
		) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18,$19,$20,$21)
		ON CONFLICT (id) DO UPDATE SET
			name = excluded.name,
			source_id = COALESCE(excluded.source_id, release_artists.source_id),
			slug = COALESCE(excluded.slug, release_artists.slug),
			name_ko = excluded.name_ko,
			kind = excluded.kind,
			parent_artist_id = excluded.parent_artist_id,
			debut_year = excluded.debut_year,
			generation = excluded.generation,
			company_raw = excluded.company_raw,
			aliases = excluded.aliases,
			agency_ids = excluded.agency_ids,
			photo_file_id = COALESCE(excluded.photo_file_id, release_artists.photo_file_id),
			mbid = CASE WHEN excluded.mbid <> '' THEN excluded.mbid ELSE release_artists.mbid END,
			wikidata_id = CASE WHEN excluded.wikidata_id <> '' THEN excluded.wikidata_id ELSE release_artists.wikidata_id END,
			source = excluded.source
		WHERE NOT release_artists.manual_override OR excluded.manual_override
		RETURNING id`,
			a.ID, a.Name, a.Enabled, a.SourceID, a.Slug, a.NameKO, a.Kind, a.ParentArtistID, a.DebutYear, a.Generation,
			a.CompanyRaw, a.Aliases, a.AgencyIDs, a.PhotoFileID, a.MBID, a.WikidataID, a.SpotifyPop, a.SpotifyPopAt, a.EnrichedAt, a.Source, a.ManualOverride)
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
	ID             int64
	MBID           string
	WikidataID     string
	Aliases        []string
	Generation     *int
	ParentArtistID *int64
	CompanyRaw     string
	SpotifyPop     *int
	SpotifyPopAt   *time.Time
	EnrichedAt     time.Time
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
		parent_artist_id = COALESCE($6, parent_artist_id),
		company_raw = CASE WHEN $7 <> '' THEN $7 ELSE company_raw END,
		spotify_pop = COALESCE($8, spotify_pop),
		spotify_pop_at = COALESCE($9, spotify_pop_at),
		enriched_at = $10
		WHERE id = $1 AND NOT manual_override`,
		e.ID, e.MBID, e.WikidataID, aliases, e.Generation, e.ParentArtistID, e.CompanyRaw, e.SpotifyPop, e.SpotifyPopAt, e.EnrichedAt)
	return err
}

func (s *Store) ListUnenrichedArtistIDs(ctx context.Context, limit int) ([]int64, error) {
	if limit <= 0 {
		limit = 50
	}
	return column[int64](ctx, s.pool, `SELECT id FROM release_artists WHERE enriched_at IS NULL ORDER BY id LIMIT $1`, limit)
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

func (s *Store) ListKpopMVs(ctx context.Context) ([]KpopMV, error) {
	return list[KpopMV](ctx, s.pool, `SELECT id, post_id, position, day, at, artist, artist_id, kind, title, track, youtube, spotify, mv_cover_file_id, mv_aliases, in_playlist
		FROM releases WHERE youtube <> '' ORDER BY day DESC, at DESC NULLS LAST, id DESC`)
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

// FileNamesByIDs maps file IDs to their stored media filenames (sha256.ext).
func (s *Store) FileNamesByIDs(ctx context.Context, ids []int64) (map[int64]string, error) {
	out := make(map[int64]string, len(ids))
	if len(ids) == 0 {
		return out, nil
	}
	rows, err := list[struct {
		ID   int64  `db:"id"`
		Name string `db:"name"`
	}](ctx, s.pool, `SELECT id, sha256 || '.' || ext AS name FROM files WHERE id = ANY($1)`, ids)
	if err != nil {
		return nil, err
	}
	for _, r := range rows {
		out[r.ID] = r.Name
	}
	return out, nil
}
