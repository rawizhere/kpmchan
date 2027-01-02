package store

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/rawizhere/pabochan/internal/board"
)

// ErrBallotConflict is returned when a ballot save uses a stale version number.
var ErrBallotConflict = errors.New("ballot version conflict")

type KpopSeason struct {
	ID                 int64           `db:"id"`
	Slug               string          `db:"slug"`
	Title              json.RawMessage `db:"title"`
	Status             string          `db:"status"`
	OpensAt            *time.Time      `db:"opens_at"`
	DeadlineAt         *time.Time      `db:"deadline_at"`
	Timezone           string          `db:"timezone"`
	MinFill            int             `db:"min_fill"`
	AvatarOpenUntilPub bool            `db:"avatar_open_until_publish"`
	Schema             json.RawMessage `db:"schema"`
	LayoutConfig       json.RawMessage `db:"layout_config"`
	SlidesConfig       json.RawMessage `db:"slides_config"`
	MusicConfig        json.RawMessage `db:"music_config"`
	Curations          json.RawMessage `db:"curations"`
	PlaylistID         string          `db:"playlist_id"`
	PlaylistURL        string          `db:"playlist_url"`
	SchemaRev          int             `db:"schema_rev"`
	PublishedAt        *time.Time      `db:"published_at"`
	CreatedAt          time.Time       `db:"created_at"`
	UpdatedAt          time.Time       `db:"updated_at"`
}

const kpopSeasonColumns = `id, slug, title, status, opens_at, deadline_at, timezone, min_fill, avatar_open_until_publish,
	schema, layout_config, slides_config, music_config, curations, playlist_id, playlist_url, schema_rev, published_at, created_at, updated_at`

func seasonDefaults(s *KpopSeason) {
	if len(s.Title) == 0 {
		s.Title = json.RawMessage(`{}`)
	}
	if s.Status == "" {
		s.Status = "draft"
	}
	if s.Timezone == "" {
		s.Timezone = "UTC"
	}
	if s.MinFill < 0 {
		s.MinFill = 85
	}
	if s.SchemaRev == 0 {
		s.SchemaRev = 1
	}
	for _, p := range []*json.RawMessage{&s.Schema, &s.LayoutConfig, &s.SlidesConfig, &s.MusicConfig, &s.Curations} {
		if len(*p) == 0 {
			*p = json.RawMessage(`{}`)
		}
	}
}

type KpopSeasonSummaryRow struct {
	KpopSeason
	BallotCount int `db:"ballot_count"`
}

func (s *Store) ListSeasonSummaries(ctx context.Context, includeDrafts bool, limit int) ([]KpopSeasonSummaryRow, error) {
	if limit <= 0 {
		limit = 50
	}
	return list[KpopSeasonSummaryRow](ctx, s.pool, `SELECT s.id, s.slug, s.title, s.status, s.opens_at, s.deadline_at, s.timezone, s.min_fill,
		s.avatar_open_until_publish, s.schema, s.layout_config, s.slides_config, s.music_config, s.curations,
		s.playlist_id, s.playlist_url, s.schema_rev, s.published_at, s.created_at, s.updated_at,
		COUNT(b.id)::int AS ballot_count
		FROM kpop_seasons s
		LEFT JOIN kpop_ballots b ON b.season_id = s.id AND b.deleted_at IS NULL
		WHERE ($1 OR s.status <> 'draft')
		GROUP BY s.id
		ORDER BY s.created_at DESC, s.id DESC
		LIMIT $2`, includeDrafts, limit)
}

func (s *Store) ListSeasons(ctx context.Context) ([]KpopSeason, error) {
	return list[KpopSeason](ctx, s.pool, `SELECT `+kpopSeasonColumns+` FROM kpop_seasons ORDER BY created_at DESC, id DESC`)
}

func (s *Store) SeasonBySlug(ctx context.Context, slug string) (KpopSeason, error) {
	return one[KpopSeason](ctx, s.pool, `SELECT `+kpopSeasonColumns+` FROM kpop_seasons WHERE slug = $1`, slug)
}

func (s *Store) SeasonByID(ctx context.Context, id int64) (KpopSeason, error) {
	return one[KpopSeason](ctx, s.pool, `SELECT `+kpopSeasonColumns+` FROM kpop_seasons WHERE id = $1`, id)
}

func (s *Store) CreateSeason(ctx context.Context, season KpopSeason) (int64, error) {
	seasonDefaults(&season)
	var id int64
	err := s.pagesTx(ctx, func(tx *pageTx) error {
		tx.lists()
		var err error
		id, err = value[int64](ctx, tx, `INSERT INTO kpop_seasons (
			slug, title, status, opens_at, deadline_at, timezone, min_fill, avatar_open_until_publish,
			schema, layout_config, slides_config, music_config, curations, playlist_id, playlist_url, schema_rev, published_at
		) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17) RETURNING id`,
			season.Slug, season.Title, season.Status, season.OpensAt, season.DeadlineAt, season.Timezone, season.MinFill, season.AvatarOpenUntilPub,
			season.Schema, season.LayoutConfig, season.SlidesConfig, season.MusicConfig, season.Curations, season.PlaylistID, season.PlaylistURL, season.SchemaRev, season.PublishedAt)
		return err
	})
	return id, err
}

func (s *Store) UpdateSeason(ctx context.Context, season KpopSeason) error {
	seasonDefaults(&season)
	return s.pagesTx(ctx, func(tx *pageTx) error {
		tx.lists()
		return mustAffect(tx.Exec(ctx, `UPDATE kpop_seasons SET
			slug = $2, title = $3, status = $4, opens_at = $5, deadline_at = $6, timezone = $7, min_fill = $8,
			avatar_open_until_publish = $9, schema = $10, layout_config = $11, slides_config = $12, music_config = $13,
			curations = $14, playlist_id = $15, playlist_url = $16, schema_rev = $17, published_at = $18, updated_at = now()
			WHERE id = $1`,
			season.ID, season.Slug, season.Title, season.Status, season.OpensAt, season.DeadlineAt, season.Timezone, season.MinFill,
			season.AvatarOpenUntilPub, season.Schema, season.LayoutConfig, season.SlidesConfig, season.MusicConfig,
			season.Curations, season.PlaylistID, season.PlaylistURL, season.SchemaRev, season.PublishedAt))
	})
}

func (s *Store) SetSeasonStatus(ctx context.Context, id int64, status string, publishedAt *time.Time) error {
	return s.pagesTx(ctx, func(tx *pageTx) error {
		cur, err := value[string](ctx, tx, `SELECT status FROM kpop_seasons WHERE id = $1 FOR UPDATE`, id)
		if err != nil {
			return err
		}
		if (cur == "published" || cur == "archived") && (status == "draft" || status == "open") {
			return board.Invalid("Published seasons cannot be reopened.")
		}
		tx.lists()
		return mustAffect(tx.Exec(ctx, `UPDATE kpop_seasons SET
			status = $2, published_at = COALESCE($3, published_at), updated_at = now() WHERE id = $1`, id, status, publishedAt))
	})
}

func (s *Store) UpdateSeasonSchema(ctx context.Context, id int64, expectedRev int, schema json.RawMessage) (int, error) {
	if len(schema) == 0 {
		schema = json.RawMessage(`{}`)
	}
	var rev int
	err := s.pagesTx(ctx, func(tx *pageTx) error {
		tx.lists()
		var err error
		rev, err = value[int](ctx, tx, `UPDATE kpop_seasons SET
			schema = $3, schema_rev = schema_rev + 1, updated_at = now()
			WHERE id = $1 AND schema_rev = $2 AND status NOT IN ('published','archived')
			RETURNING schema_rev`, id, expectedRev, schema)
		return err
	})
	return rev, err
}

func (s *Store) UpdateSeasonCurations(ctx context.Context, id int64, curations json.RawMessage) error {
	if len(curations) == 0 {
		curations = json.RawMessage(`{}`)
	}
	return s.pagesTx(ctx, func(tx *pageTx) error {
		tx.lists()
		return mustAffect(tx.Exec(ctx, `UPDATE kpop_seasons SET curations = $2, updated_at = now() WHERE id = $1 AND status NOT IN ('published', 'archived')`, id, curations))
	})
}

func (s *Store) UpdateSeasonSlides(ctx context.Context, id int64, slides json.RawMessage) error {
	if len(slides) == 0 {
		slides = json.RawMessage(`{}`)
	}
	return s.pagesTx(ctx, func(tx *pageTx) error {
		tx.lists()
		return mustAffect(tx.Exec(ctx, `UPDATE kpop_seasons SET slides_config = $2, schema_rev = schema_rev + 1, updated_at = now() WHERE id = $1 AND status NOT IN ('published', 'archived')`, id, slides))
	})
}

func (s *Store) UpdateSeasonMusic(ctx context.Context, id int64, music json.RawMessage) error {
	if len(music) == 0 {
		music = json.RawMessage(`{}`)
	}
	return s.pagesTx(ctx, func(tx *pageTx) error {
		tx.lists()
		return mustAffect(tx.Exec(ctx, `UPDATE kpop_seasons SET music_config = $2, schema_rev = schema_rev + 1, updated_at = now() WHERE id = $1`, id, music))
	})
}

type KpopSeasonSnapshot struct {
	SeasonID     int64           `db:"season_id"`
	RulesVersion string          `db:"rules_version"`
	SchemaJSON   json.RawMessage `db:"schema_json"`
	LayoutJSON   json.RawMessage `db:"layout_json"`
	WrappedJSON  json.RawMessage `db:"wrapped_json"`
	DetailsJSON  json.RawMessage `db:"details_json"`
	CuesJSON     json.RawMessage `db:"cues_json"`
	FrozenAt     time.Time       `db:"frozen_at"`
}

func upsertSeasonSnapshot(ctx context.Context, tx pgx.Tx, snap KpopSeasonSnapshot) error {
	_, err := tx.Exec(ctx, `INSERT INTO kpop_season_snapshots (season_id, rules_version, schema_json, layout_json, wrapped_json, details_json, cues_json, frozen_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7,now())
		ON CONFLICT (season_id) DO UPDATE SET
			rules_version = excluded.rules_version,
			schema_json = excluded.schema_json,
			layout_json = excluded.layout_json,
			wrapped_json = excluded.wrapped_json,
			details_json = excluded.details_json,
			cues_json = excluded.cues_json,
			frozen_at = now()`,
		snap.SeasonID, snap.RulesVersion, snap.SchemaJSON, snap.LayoutJSON, snap.WrappedJSON, snap.DetailsJSON, snap.CuesJSON)
	return err
}

func (s *Store) FreezeSeasonSnapshot(ctx context.Context, snap KpopSeasonSnapshot) error {
	return s.pagesTx(ctx, func(tx *pageTx) error {
		tx.lists()
		if err := upsertSeasonSnapshot(ctx, tx, snap); err != nil {
			return err
		}
		return mustAffect(tx.Exec(ctx, `UPDATE kpop_seasons SET schema_rev = schema_rev + 1, updated_at = now() WHERE id = $1`, snap.SeasonID))
	})
}

func (s *Store) PublishSeason(ctx context.Context, snap KpopSeasonSnapshot) (int, error) {
	var rev int
	err := s.pagesTx(ctx, func(tx *pageTx) error {
		status, err := value[string](ctx, tx, `SELECT status FROM kpop_seasons WHERE id = $1 FOR UPDATE`, snap.SeasonID)
		if err != nil {
			return err
		}
		if status != "closed" && status != "published" {
			return board.Invalid("Close the season before publishing.")
		}
		tx.lists()
		if err := upsertSeasonSnapshot(ctx, tx, snap); err != nil {
			return err
		}
		rev, err = value[int](ctx, tx, `UPDATE kpop_seasons SET
			status = 'published', published_at = COALESCE(published_at, now()), schema_rev = schema_rev + 1, updated_at = now()
			WHERE id = $1 AND status IN ('closed', 'published') RETURNING schema_rev`, snap.SeasonID)
		return err
	})
	return rev, err
}

func (s *Store) SeasonSnapshot(ctx context.Context, seasonID int64) (KpopSeasonSnapshot, error) {
	return one[KpopSeasonSnapshot](ctx, s.pool, `SELECT season_id, rules_version, schema_json, layout_json, wrapped_json, details_json, cues_json, frozen_at
		FROM kpop_season_snapshots WHERE season_id = $1`, seasonID)
}

func (s *Store) DeleteSeasonSnapshot(ctx context.Context, seasonID int64) error {
	return s.pagesTx(ctx, func(tx *pageTx) error {
		tx.lists()
		return mustAffect(tx.Exec(ctx, `DELETE FROM kpop_season_snapshots WHERE season_id = $1`, seasonID))
	})
}

type KpopBallot struct {
	ID             int64           `db:"id"`
	SeasonID       int64           `db:"season_id"`
	PublicID       string          `db:"public_id"`
	EditSecretHash []byte          `db:"edit_secret_hash"`
	LegacyID       *string         `db:"legacy_id"`
	AuthorNick     string          `db:"author_nick"`
	Version        int             `db:"version"`
	State          json.RawMessage `db:"state"`
	StateHash      []byte          `db:"state_hash"`
	Excluded       bool            `db:"excluded"`
	DeletedAt      *time.Time      `db:"deleted_at"`
	PosterFileID   *int64          `db:"poster_file_id"`
	PosterVersion  int             `db:"poster_version"`
	CreatedAt      time.Time       `db:"created_at"`
	UpdatedAt      time.Time       `db:"updated_at"`
}

const kpopBallotColumns = `id, season_id, public_id, edit_secret_hash, legacy_id, author_nick, version, state, state_hash,
	excluded, deleted_at, poster_file_id, poster_version, created_at, updated_at`

func (s *Store) CreateBallot(ctx context.Context, b KpopBallot) (KpopBallot, error) {
	if len(b.State) == 0 {
		b.State = json.RawMessage(`{}`)
	}
	if b.StateHash == nil {
		b.StateHash = []byte{}
	}
	if b.Version <= 0 {
		b.Version = 1
	}
	return one[KpopBallot](ctx, s.pool, `INSERT INTO kpop_ballots (season_id, public_id, edit_secret_hash, legacy_id, author_nick, version, state, state_hash, excluded)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9) RETURNING `+kpopBallotColumns,
		b.SeasonID, b.PublicID, b.EditSecretHash, b.LegacyID, b.AuthorNick, b.Version, b.State, b.StateHash, b.Excluded)
}

func (s *Store) BallotByPublicID(ctx context.Context, publicID string) (KpopBallot, error) {
	return one[KpopBallot](ctx, s.pool, `SELECT `+kpopBallotColumns+` FROM kpop_ballots WHERE public_id = $1 AND deleted_at IS NULL`, publicID)
}

func (s *Store) BallotByLegacyID(ctx context.Context, legacyID string) (KpopBallot, error) {
	return one[KpopBallot](ctx, s.pool, `SELECT `+kpopBallotColumns+` FROM kpop_ballots WHERE legacy_id = $1 AND deleted_at IS NULL`, legacyID)
}

func (s *Store) BallotBySecretHash(ctx context.Context, hash []byte) (KpopBallot, error) {
	return one[KpopBallot](ctx, s.pool, `SELECT `+kpopBallotColumns+` FROM kpop_ballots WHERE edit_secret_hash = $1 AND deleted_at IS NULL`, hash)
}

func (s *Store) ListSeasonBallots(ctx context.Context, seasonID int64, includeDeleted bool) ([]KpopBallot, error) {
	return list[KpopBallot](ctx, s.pool, `SELECT `+kpopBallotColumns+` FROM kpop_ballots
		WHERE season_id = $1 AND ($2 OR deleted_at IS NULL) ORDER BY id`, seasonID, includeDeleted)
}

func (s *Store) SaveBallotState(ctx context.Context, id int64, version int, authorNick string, state json.RawMessage, stateHash []byte) (newVersion int, changed bool, err error) {
	if len(state) == 0 {
		state = json.RawMessage(`{}`)
	}
	if stateHash == nil {
		stateHash = []byte{}
	}
	err = s.runTx(ctx, func(tx pgx.Tx) error {
		cur, err := one[struct {
			Version   int    `db:"version"`
			StateHash []byte `db:"state_hash"`
		}](ctx, tx, `SELECT version, state_hash FROM kpop_ballots WHERE id = $1 AND deleted_at IS NULL FOR UPDATE`, id)
		if err != nil {
			return err
		}
		if cur.Version != version {
			return ErrBallotConflict
		}
		if bytes.Equal(cur.StateHash, stateHash) {
			newVersion = cur.Version
			return nil
		}
		newVersion, err = value[int](ctx, tx, `UPDATE kpop_ballots SET
			author_nick = $2, state = $3, state_hash = $4, version = version + 1, updated_at = now()
			WHERE id = $1 AND version = $5 RETURNING version`, id, authorNick, state, stateHash, version)
		if errors.Is(err, board.ErrNotFound) {
			return ErrBallotConflict
		}
		changed = err == nil
		return err
	})
	return newVersion, changed, err
}

func (s *Store) SetBallotExcluded(ctx context.Context, by *board.Staff, id int64, excluded bool) error {
	return s.runTx(ctx, func(tx pgx.Tx) error {
		if err := mustAffect(tx.Exec(ctx, `UPDATE kpop_ballots SET excluded = $2, updated_at = now() WHERE id = $1`, id, excluded)); err != nil {
			return err
		}
		if by != nil {
			action := "Ballot included"
			if excluded {
				action = "Ballot excluded"
			}
			return logAction(ctx, tx, by, action, nil, nil, fmt.Sprintf("ballot: %d", id))
		}
		return nil
	})
}

func (s *Store) SoftDeleteBallot(ctx context.Context, by *board.Staff, id int64) error {
	return s.runTx(ctx, func(tx pgx.Tx) error {
		if err := mustAffect(tx.Exec(ctx, `UPDATE kpop_ballots SET deleted_at = now(), updated_at = now() WHERE id = $1 AND deleted_at IS NULL`, id)); err != nil {
			return err
		}
		if by != nil {
			return logAction(ctx, tx, by, "Ballot deleted", nil, nil, fmt.Sprintf("ballot: %d", id))
		}
		return nil
	})
}

func (s *Store) SaveBallotPoster(ctx context.Context, id int64, fileID *int64) (int, error) {
	return value[int](ctx, s.pool, `UPDATE kpop_ballots SET poster_file_id = $2, poster_version = poster_version + 1, updated_at = now()
		WHERE id = $1 RETURNING poster_version`, id, fileID)
}

type KpopBallotFile struct {
	BallotID int64  `db:"ballot_id"`
	Slot     string `db:"slot"`
	FileID   int64  `db:"file_id"`
	SrcURL   string `db:"src_url"`
}

func (s *Store) PutBallotFile(ctx context.Context, ballotID int64, slot string, fileID int64, srcURL string) error {
	_, err := s.pool.Exec(ctx, `INSERT INTO kpop_ballot_files (ballot_id, slot, file_id, src_url)
		VALUES ($1, $2, $3, $4)
		ON CONFLICT (ballot_id, slot) DO UPDATE SET file_id = excluded.file_id, src_url = excluded.src_url`, ballotID, slot, fileID, srcURL)
	return err
}

func (s *Store) DeleteBallotFile(ctx context.Context, ballotID int64, slot string) error {
	_, err := s.pool.Exec(ctx, `DELETE FROM kpop_ballot_files WHERE ballot_id = $1 AND slot = $2`, ballotID, slot)
	return err
}

func (s *Store) ListBallotFiles(ctx context.Context, ballotID int64) ([]KpopBallotFile, error) {
	return list[KpopBallotFile](ctx, s.pool, `SELECT ballot_id, slot, file_id, src_url FROM kpop_ballot_files WHERE ballot_id = $1 ORDER BY slot`, ballotID)
}

func (s *Store) ListSeasonBallotFiles(ctx context.Context, seasonID int64) (map[int64][]KpopBallotFile, error) {
	rows, err := list[KpopBallotFile](ctx, s.pool, `SELECT bf.ballot_id, bf.slot, bf.file_id, bf.src_url
		FROM kpop_ballot_files bf
		JOIN kpop_ballots b ON b.id = bf.ballot_id
		WHERE b.season_id = $1 AND b.deleted_at IS NULL
		ORDER BY bf.ballot_id, bf.slot`, seasonID)
	if err != nil {
		return nil, err
	}
	out := make(map[int64][]KpopBallotFile)
	for _, r := range rows {
		out[r.BallotID] = append(out[r.BallotID], r)
	}
	return out, nil
}

// AnsweredTextKeys returns raw non-empty text keys across active ballots without stripping suffixes.
func (s *Store) AnsweredTextKeys(ctx context.Context, seasonID int64) ([]string, error) {
	return column[string](ctx, s.pool, `SELECT DISTINCT e.key FROM kpop_ballots,
		jsonb_each_text(CASE WHEN jsonb_typeof(state->'texts') = 'object' THEN state->'texts' ELSE '{}'::jsonb END) AS e(key, val)
		WHERE season_id = $1 AND deleted_at IS NULL AND NOT excluded AND btrim(e.val) <> ''
		ORDER BY e.key`, seasonID)
}

type KpopSeasonMatch struct {
	SeasonID  int64           `db:"season_id"`
	Kind      string          `db:"kind"`
	Key       string          `db:"key"`
	URI       string          `db:"uri"`
	Tracks    json.RawMessage `db:"tracks"`
	How       string          `db:"how"`
	UpdatedAt time.Time       `db:"updated_at"`
}

func (s *Store) ListSeasonMatches(ctx context.Context, seasonID int64) ([]KpopSeasonMatch, error) {
	return list[KpopSeasonMatch](ctx, s.pool, `SELECT season_id, kind, key, uri, tracks, how, updated_at
		FROM kpop_season_matches WHERE season_id = $1 ORDER BY kind, key`, seasonID)
}

func (s *Store) UpsertSeasonMatch(ctx context.Context, m KpopSeasonMatch) error {
	if len(m.Tracks) == 0 {
		m.Tracks = json.RawMessage(`[]`)
	}
	if m.How == "" {
		m.How = "name"
	}
	_, err := s.pool.Exec(ctx, `INSERT INTO kpop_season_matches (season_id, kind, key, uri, tracks, how, updated_at)
		VALUES ($1, $2, $3, $4, $5, $6, now())
		ON CONFLICT (season_id, kind, key) DO UPDATE SET
			uri = excluded.uri, tracks = excluded.tracks, how = excluded.how, updated_at = now()`,
		m.SeasonID, m.Kind, m.Key, m.URI, m.Tracks, m.How)
	return err
}

func (s *Store) DeleteSeasonMatch(ctx context.Context, seasonID int64, kind, key string) error {
	return mustAffect(s.pool.Exec(ctx, `DELETE FROM kpop_season_matches WHERE season_id = $1 AND kind = $2 AND key = $3`, seasonID, kind, key))
}
