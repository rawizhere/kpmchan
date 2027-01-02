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
	schema, slides_config, music_config, curations, playlist_id, playlist_url, schema_rev, published_at, created_at, updated_at`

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
	if s.SchemaRev == 0 {
		s.SchemaRev = 1
	}
	for _, p := range []*json.RawMessage{&s.Schema, &s.SlidesConfig, &s.MusicConfig, &s.Curations} {
		if len(*p) == 0 {
			*p = json.RawMessage(`{}`)
		}
	}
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
	if season.PublicResults() {
		return 0, board.Invalid("Use the Wrapped tab to freeze and publish a season.")
	}
	var id int64
	err := s.seasonTx(ctx, func(tx *pageTx) error {
		var err error
		id, err = value[int64](ctx, tx, `INSERT INTO kpop_seasons (
			slug, title, status, opens_at, deadline_at, timezone, min_fill, avatar_open_until_publish,
			schema, slides_config, music_config, curations, playlist_id, playlist_url, schema_rev, published_at
		) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16) RETURNING id`,
			season.Slug, season.Title, season.Status, season.OpensAt, season.DeadlineAt, season.Timezone, season.MinFill, season.AvatarOpenUntilPub,
			season.Schema, season.SlidesConfig, season.MusicConfig, season.Curations, season.PlaylistID, season.PlaylistURL, season.SchemaRev, season.PublishedAt)
		return err
	})
	return id, err
}

// ErrSeasonChanged means that staff edited an outdated copy of a season.
const ErrSeasonChanged = board.Invalid("The season was changed elsewhere. Copy your edits, reload the page and try again.")

// lockSeason waits for ballot writes to finish and holds back new ones.
func lockSeason(ctx context.Context, tx pgx.Tx, id int64, rev int) (KpopSeason, error) {
	se, err := one[KpopSeason](ctx, tx, `SELECT `+kpopSeasonColumns+` FROM kpop_seasons WHERE id = $1 FOR UPDATE`, id)
	if err == nil && se.SchemaRev != rev {
		err = ErrSeasonChanged
	}
	return se, err
}

func hasSnapshot(ctx context.Context, tx pgx.Tx, id int64) (bool, error) {
	return value[bool](ctx, tx, `SELECT EXISTS (SELECT FROM kpop_season_snapshots WHERE season_id = $1)`, id)
}

// editSeason changes a season without frozen results, if it is still at the revision that staff saw.
func (s *Store) editSeason(ctx context.Context, id int64, rev int, edit func(pgx.Tx, KpopSeason) error) error {
	return s.seasonTx(ctx, func(tx *pageTx) error {
		se, err := lockSeason(ctx, tx, id, rev)
		if err != nil {
			return err
		}
		if se.PublicResults() {
			return board.Invalid("The results are public, so the season cannot change.")
		}
		frozen, err := hasSnapshot(ctx, tx, id)
		if err != nil {
			return err
		}
		if frozen {
			return board.Invalid("The results are frozen. Unfreeze the season first.")
		}
		if err := edit(tx, se); err != nil {
			return err
		}
		return mustAffect(tx.Exec(ctx, `UPDATE kpop_seasons SET schema_rev = schema_rev + 1, updated_at = now() WHERE id = $1`, id))
	})
}

// UpdateSeason saves the dates, rules and names.
func (s *Store) UpdateSeason(ctx context.Context, season KpopSeason) error {
	return s.editSeason(ctx, season.ID, season.SchemaRev, func(tx pgx.Tx, _ KpopSeason) error {
		return mustAffect(tx.Exec(ctx, `UPDATE kpop_seasons SET
			title = $2, opens_at = $3, deadline_at = $4, timezone = $5, min_fill = $6,
			avatar_open_until_publish = $7 WHERE id = $1`,
			season.ID, season.Title, season.OpensAt, season.DeadlineAt, season.Timezone, season.MinFill, season.AvatarOpenUntilPub))
	})
}

// UpdateSeasonSchema saves the schema that next makes from the stored season and the keys that ballots already answered.
func (s *Store) UpdateSeasonSchema(ctx context.Context, id int64, rev int, next func(KpopSeason, []string) (json.RawMessage, error)) error {
	return s.editSeason(ctx, id, rev, func(tx pgx.Tx, se KpopSeason) error {
		answered, err := answeredKeys(ctx, tx, id)
		if err != nil {
			return err
		}
		schema, err := next(se, answered)
		if err != nil {
			return err
		}
		return mustAffect(tx.Exec(ctx, `UPDATE kpop_seasons SET schema = $2 WHERE id = $1`, id, schema))
	})
}

func (s *Store) UpdateSeasonCurations(ctx context.Context, id int64, rev int, curations json.RawMessage) error {
	return s.editSeason(ctx, id, rev, func(tx pgx.Tx, _ KpopSeason) error {
		return mustAffect(tx.Exec(ctx, `UPDATE kpop_seasons SET curations = $2 WHERE id = $1`, id, curations))
	})
}

func (s *Store) UpdateSeasonSlides(ctx context.Context, id int64, rev int, slides json.RawMessage) error {
	return s.editSeason(ctx, id, rev, func(tx pgx.Tx, _ KpopSeason) error {
		return mustAffect(tx.Exec(ctx, `UPDATE kpop_seasons SET slides_config = $2 WHERE id = $1`, id, slides))
	})
}

// UpdateSeasonMusic works after publishing too, because the music is made from the published cue sheet.
func (s *Store) UpdateSeasonMusic(ctx context.Context, id int64, music json.RawMessage) error {
	return s.seasonTx(ctx, func(tx *pageTx) error {
		return mustAffect(tx.Exec(ctx, `UPDATE kpop_seasons SET music_config = $2, schema_rev = schema_rev + 1, updated_at = now() WHERE id = $1`, id, music))
	})
}

// SetSeasonPlaylist works after publishing too, because the playlist is filled from the results.
func (s *Store) SetSeasonPlaylist(ctx context.Context, id int64, playlistID, link string) error {
	return s.seasonTx(ctx, func(tx *pageTx) error {
		return mustAffect(tx.Exec(ctx, `UPDATE kpop_seasons SET playlist_id = $2, playlist_url = $3, updated_at = now() WHERE id = $1`, id, playlistID, link))
	})
}

func (se KpopSeason) PublicResults() bool { return se.Status == "published" || se.Status == "archived" }

func (se KpopSeason) CanSetStatus(next string) bool {
	switch next {
	case "draft", "open", "closed":
		return !se.PublicResults()
	case "archived":
		return se.PublicResults()
	default:
		return false
	}
}

// Only committed changes to season metadata or frozen results invalidate public artifacts.
func (s *Store) SeasonEpoch() uint64 { return s.seasonEpoch.Load() }

func (s *Store) seasonTx(ctx context.Context, fn func(*pageTx) error) error {
	return s.pagesTx(ctx, func(tx *pageTx) error {
		tx.lists()
		tx.seasons = true
		return fn(tx)
	})
}

func (s *Store) SetSeasonStatus(ctx context.Context, id int64, rev int, status string) error {
	return s.seasonTx(ctx, func(tx *pageTx) error {
		cur, err := lockSeason(ctx, tx, id, rev)
		if err != nil {
			return err
		}
		if cur.Status == status {
			return nil
		}
		if !cur.CanSetStatus(status) {
			return board.Invalid("Invalid season transition. Publish results from the Wrapped tab before archiving.")
		}
		if status == "draft" || status == "open" { // new answers would not be in the frozen results
			if _, err := tx.Exec(ctx, `DELETE FROM kpop_season_snapshots WHERE season_id = $1`, id); err != nil {
				return err
			}
		}
		return mustAffect(tx.Exec(ctx, `UPDATE kpop_seasons SET status=$2, schema_rev=schema_rev+1, updated_at=now() WHERE id=$1`, id, status))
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
	// file_ids keep the pictures of frozen results from the cleanup after staff replace them in the catalog.
	files, err := value[[]int64](ctx, tx, `INSERT INTO kpop_season_snapshots (season_id, rules_version, schema_json, layout_json, wrapped_json, details_json, cues_json, frozen_at, file_ids)
		VALUES ($1,$2,$3,$4,$5::jsonb,$6::jsonb,$7,now(), ARRAY(SELECT id FROM files WHERE sha256 IN (
			SELECT m[1] FROM regexp_matches($5::jsonb::text || $6::jsonb::text, '/(?:media|thumb)/([0-9a-f]{64})', 'g') m)))
		ON CONFLICT (season_id) DO UPDATE SET
			rules_version = excluded.rules_version,
			schema_json = excluded.schema_json,
			layout_json = excluded.layout_json,
			wrapped_json = excluded.wrapped_json,
			details_json = excluded.details_json,
			cues_json = excluded.cues_json,
			file_ids = excluded.file_ids,
			frozen_at = now()
		RETURNING file_ids`,
		snap.SeasonID, snap.RulesVersion, snap.SchemaJSON, snap.LayoutJSON, snap.WrappedJSON, snap.DetailsJSON, snap.CuesJSON)
	if err != nil {
		return err
	}
	return lockFiles(ctx, tx, files, false) // the catalog was read before, and a picture may be banned since
}

type SeasonInputs struct {
	Ballots []KpopBallot
	Files   map[int64][]KpopBallotFile
	Matches []KpopSeasonMatch
}

func (s *Store) SeasonInputs(ctx context.Context, id int64) (SeasonInputs, error) {
	return readSeasonInputs(ctx, s.pool, id, false)
}

func readSeasonInputs(ctx context.Context, q querier, id int64, lock bool) (SeasonInputs, error) {
	var in SeasonInputs
	var err error
	suffix := ""
	if lock {
		suffix = " FOR SHARE"
	}
	in.Ballots, err = list[KpopBallot](ctx, q, `SELECT `+kpopBallotColumns+` FROM kpop_ballots WHERE season_id=$1 AND deleted_at IS NULL ORDER BY id`+suffix, id)
	if err != nil {
		return in, err
	}
	in.Files, err = seasonFiles(ctx, q, id, suffix)
	if err != nil {
		return in, err
	}
	in.Matches, err = list[KpopSeasonMatch](ctx, q, `SELECT season_id, kind, key, uri, tracks, how, updated_at
 FROM kpop_season_matches WHERE season_id=$1 ORDER BY kind,key`+suffix, id)
	return in, err
}

// SaveSeasonSnapshot freezes the results of a closed season or publishes them. Results that staff froze are published as they are.
func (s *Store) SaveSeasonSnapshot(ctx context.Context, se KpopSeason, publish bool, build func(SeasonInputs) (KpopSeasonSnapshot, error)) (int, error) {
	var rev int
	err := s.seasonTx(ctx, func(tx *pageTx) error {
		cur, err := lockSeason(ctx, tx, se.ID, se.SchemaRev)
		if err != nil {
			return err
		}
		if cur.Status != "closed" && (cur.Status != "published" || !publish) {
			return board.Invalid("Close the season first.")
		}
		frozen := false
		if publish && cur.Status == "closed" {
			if frozen, err = hasSnapshot(ctx, tx, se.ID); err != nil {
				return err
			}
		}
		if !frozen {
			in, err := readSeasonInputs(ctx, tx, se.ID, true)
			if err != nil {
				return err
			}
			snap, err := build(in)
			if err != nil {
				return err
			}
			snap.SeasonID = se.ID
			if err := upsertSeasonSnapshot(ctx, tx, snap); err != nil {
				return err
			}
		}
		rev, err = value[int](ctx, tx, `UPDATE kpop_seasons SET
 status=CASE WHEN $2 THEN 'published' ELSE status END,
 published_at=CASE WHEN $2 THEN COALESCE(published_at,now()) ELSE published_at END,
 schema_rev=schema_rev+1,updated_at=now() WHERE id=$1 RETURNING schema_rev`, se.ID, publish)
		return err
	})
	return rev, err
}

func (s *Store) SeasonSnapshot(ctx context.Context, seasonID int64) (KpopSeasonSnapshot, error) {
	return one[KpopSeasonSnapshot](ctx, s.pool, `SELECT season_id, rules_version, schema_json, layout_json, wrapped_json, details_json, cues_json, frozen_at
		FROM kpop_season_snapshots WHERE season_id = $1`, seasonID)
}

func (s *Store) DeleteSeasonSnapshot(ctx context.Context, seasonID int64, rev int) error {
	return s.seasonTx(ctx, func(tx *pageTx) error {
		se, err := lockSeason(ctx, tx, seasonID, rev)
		if err != nil {
			return err
		}
		if se.PublicResults() {
			return board.Invalid("Cannot unfreeze public results.")
		}
		if err := mustAffect(tx.Exec(ctx, `DELETE FROM kpop_season_snapshots WHERE season_id = $1`, seasonID)); err != nil {
			return err
		}
		return mustAffect(tx.Exec(ctx, `UPDATE kpop_seasons SET schema_rev = schema_rev + 1, updated_at = now() WHERE id = $1`, seasonID))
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

// CreateBallot adds a ballot unless allow refuses it by the season as it is now.
func (s *Store) CreateBallot(ctx context.Context, b KpopBallot, allow func(KpopSeason) error) (out KpopBallot, err error) {
	if len(b.State) == 0 {
		b.State = json.RawMessage(`{}`)
	}
	if b.StateHash == nil {
		b.StateHash = []byte{}
	}
	if b.Version <= 0 {
		b.Version = 1
	}
	err = s.runTx(ctx, func(tx pgx.Tx) error {
		se, err := one[KpopSeason](ctx, tx, `SELECT `+kpopSeasonColumns+` FROM kpop_seasons WHERE id = $1 FOR SHARE`, b.SeasonID)
		if err != nil {
			return err
		}
		if err := allow(se); err != nil {
			return err
		}
		out, err = one[KpopBallot](ctx, tx, `INSERT INTO kpop_ballots (season_id, public_id, edit_secret_hash, legacy_id, author_nick, version, state, state_hash, excluded, created_at, updated_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,COALESCE($10,now()),COALESCE($11,now())) RETURNING `+kpopBallotColumns,
			b.SeasonID, b.PublicID, b.EditSecretHash, b.LegacyID, b.AuthorNick, b.Version, b.State, b.StateHash, b.Excluded, orNull(b.CreatedAt), orNull(b.UpdatedAt))
		return err
	})
	return out, err
}

func orNull(t time.Time) *time.Time {
	if t.IsZero() {
		return nil
	}
	return &t
}

func (s *Store) BallotByPublicID(ctx context.Context, publicID string) (KpopBallot, error) {
	return one[KpopBallot](ctx, s.pool, `SELECT `+kpopBallotColumns+` FROM kpop_ballots WHERE public_id = $1 AND deleted_at IS NULL`, publicID)
}

// BallotByLegacyID also finds deleted ballots, so that an import does not bring them back.
func (s *Store) BallotByLegacyID(ctx context.Context, legacyID string) (KpopBallot, error) {
	return one[KpopBallot](ctx, s.pool, `SELECT `+kpopBallotColumns+` FROM kpop_ballots WHERE legacy_id = $1`, legacyID)
}

func (s *Store) BallotBySecretHash(ctx context.Context, hash []byte) (KpopBallot, error) {
	return one[KpopBallot](ctx, s.pool, `SELECT `+kpopBallotColumns+` FROM kpop_ballots WHERE edit_secret_hash = $1 AND deleted_at IS NULL`, hash)
}

func (s *Store) ListSeasonBallots(ctx context.Context, seasonID int64, includeDeleted bool) ([]KpopBallot, error) {
	return list[KpopBallot](ctx, s.pool, `SELECT `+kpopBallotColumns+` FROM kpop_ballots
		WHERE season_id = $1 AND ($2 OR deleted_at IS NULL) ORDER BY id`, seasonID, includeDeleted)
}

// BallotWrite is one change to a ballot. It is applied whole or not at all.
type BallotWrite struct {
	ID    int64
	Actor []byte
	// By is set when staff change a ballot that is not theirs.
	By *board.Staff
	// Version, when set, must match the stored one.
	Version *int
	// Edit sees the season and the ballot as they are now. It refuses the write or returns the new answers, nil to keep the old ones.
	Edit func(KpopSeason, KpopBallot) (*BallotText, error)

	Put    []KpopBallotFile
	Delete []string
	Poster *int64
}

type BallotText struct {
	State json.RawMessage
	Hash  []byte
	Nick  string
}

type BallotWritten struct {
	Version int
	// Changed reports a new ballot version.
	Changed bool
}

// WriteBallot checks the ban, the season and the version, then writes state, files and poster together.
func (s *Store) WriteBallot(ctx context.Context, w BallotWrite) (out BallotWritten, err error) {
	err = s.runTx(ctx, func(tx pgx.Tx) error {
		if err := checkBan(ctx, tx, w.Actor, ""); err != nil {
			return err
		}
		se, err := one[KpopSeason](ctx, tx, `SELECT `+kpopSeasonColumns+` FROM kpop_seasons
			WHERE id = (SELECT season_id FROM kpop_ballots WHERE id = $1) FOR SHARE`, w.ID)
		if err != nil {
			return err
		}
		cur, err := one[KpopBallot](ctx, tx, `SELECT `+kpopBallotColumns+` FROM kpop_ballots WHERE id = $1 AND deleted_at IS NULL FOR UPDATE`, w.ID)
		if err != nil {
			return err
		}
		if w.Version != nil && *w.Version != cur.Version {
			return ErrBallotConflict
		}
		text, err := w.Edit(se, cur)
		if err != nil {
			return err
		}
		out = BallotWritten{Version: cur.Version}
		var files []int64
		for _, f := range w.Put {
			files = append(files, f.FileID)
		}
		if w.Poster != nil {
			files = append(files, *w.Poster)
		}
		if err := lockFiles(ctx, tx, files, s.Settings().SimilarBans); err != nil {
			return err
		}
		stateChanged := text != nil && !bytes.Equal(cur.StateHash, text.Hash)
		out.Changed = stateChanged || len(w.Put) > 0
		if len(w.Delete) > 0 {
			tag, err := tx.Exec(ctx, `DELETE FROM kpop_ballot_files WHERE ballot_id = $1 AND slot = ANY($2)`, w.ID, w.Delete)
			if err != nil {
				return err
			}
			out.Changed = out.Changed || tag.RowsAffected() > 0
		}
		for _, f := range w.Put {
			if err := putBallotFile(ctx, tx, w.ID, f); err != nil {
				return err
			}
		}
		if w.Poster != nil {
			if _, err := tx.Exec(ctx, `UPDATE kpop_ballots SET poster_file_id = $2, poster_version = poster_version + 1, updated_at = now() WHERE id = $1`, w.ID, *w.Poster); err != nil {
				return err
			}
		}
		if !out.Changed {
			return nil
		}
		if w.By != nil {
			if err := logBallotEdit(ctx, tx, w.By, w.ID); err != nil {
				return err
			}
		}
		if stateChanged {
			if _, err := tx.Exec(ctx, `UPDATE kpop_ballots SET author_nick = $2, state = $3, state_hash = $4 WHERE id = $1`, w.ID, text.Nick, text.State, text.Hash); err != nil {
				return err
			}
		}
		// A poster of older answers goes, and staff can draw the missing ones at once.
		out.Version, err = value[int](ctx, tx, `UPDATE kpop_ballots SET version = version + 1, updated_at = now(),
			poster_file_id = CASE WHEN $2 THEN poster_file_id END WHERE id = $1 RETURNING version`, w.ID, w.Poster != nil)
		return err
	})
	if err != nil {
		return BallotWritten{}, err
	}
	return out, nil
}

// logBallotEdit writes one line an hour, because the editor saves after every pause in typing.
func logBallotEdit(ctx context.Context, tx pgx.Tx, by *board.Staff, id int64) error {
	const action = "Ballot edited"
	detail := fmt.Sprintf("ballot: %d", id)
	recent, err := value[bool](ctx, tx, `SELECT EXISTS (SELECT FROM mod_log
		WHERE created_at > now() - interval '1 hour' AND staff = $1 AND action = $2 AND detail = $3)`, by.Name, action, detail)
	if err != nil || recent {
		return err
	}
	return logAction(ctx, tx, by, action, nil, nil, detail)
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

type KpopBallotFile struct {
	BallotID int64  `db:"ballot_id"`
	Slot     string `db:"slot"`
	FileID   int64  `db:"file_id"`
	SrcURL   string `db:"src_url"`
}

func putBallotFile(ctx context.Context, q querier, ballotID int64, f KpopBallotFile) error {
	_, err := q.Exec(ctx, `INSERT INTO kpop_ballot_files (ballot_id, slot, file_id, src_url)
		VALUES ($1, $2, $3, $4)
		ON CONFLICT (ballot_id, slot) DO UPDATE SET file_id = excluded.file_id, src_url = excluded.src_url`, ballotID, f.Slot, f.FileID, f.SrcURL)
	return err
}

func (s *Store) ListBallotFiles(ctx context.Context, ballotID int64) ([]KpopBallotFile, error) {
	return list[KpopBallotFile](ctx, s.pool, `SELECT ballot_id, slot, file_id, src_url FROM kpop_ballot_files WHERE ballot_id = $1 ORDER BY slot`, ballotID)
}

func seasonFiles(ctx context.Context, q querier, seasonID int64, suffix string) (map[int64][]KpopBallotFile, error) {
	rows, err := list[KpopBallotFile](ctx, q, `SELECT bf.ballot_id, bf.slot, bf.file_id, bf.src_url
		FROM kpop_ballot_files bf
		JOIN kpop_ballots b ON b.id = bf.ballot_id
		WHERE b.season_id = $1 AND b.deleted_at IS NULL
		ORDER BY bf.ballot_id, bf.slot`+suffix, seasonID)
	if err != nil {
		return nil, err
	}
	out := make(map[int64][]KpopBallotFile)
	for _, r := range rows {
		out[r.BallotID] = append(out[r.BallotID], r)
	}
	return out, nil
}

// answeredKeys lists the filled text fields and the picture slots of every ballot that staff may still count.
func answeredKeys(ctx context.Context, tx pgx.Tx, seasonID int64) ([]string, error) {
	return column[string](ctx, tx, `SELECT e.key FROM kpop_ballots,
			jsonb_each_text(CASE WHEN jsonb_typeof(state->'texts') = 'object' THEN state->'texts' ELSE '{}'::jsonb END) AS e(key, val)
			WHERE season_id = $1 AND deleted_at IS NULL AND btrim(e.val) <> ''
		UNION SELECT bf.slot FROM kpop_ballot_files bf JOIN kpop_ballots b ON b.id = bf.ballot_id
			WHERE b.season_id = $1 AND b.deleted_at IS NULL`, seasonID)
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

// UpsertSeasonMatch replaces a match only with one that staff chose.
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
			uri = excluded.uri, tracks = excluded.tracks, how = excluded.how, updated_at = now()
			WHERE excluded.how = 'manual' OR kpop_season_matches.uri = ''`,
		m.SeasonID, m.Kind, m.Key, m.URI, m.Tracks, m.How)
	return err
}

func (s *Store) DeleteSeasonMatch(ctx context.Context, seasonID int64, kind, key string) error {
	return mustAffect(s.pool.Exec(ctx, `DELETE FROM kpop_season_matches WHERE season_id = $1 AND kind = $2 AND key = $3`, seasonID, kind, key))
}

// detachKpopFiles takes banned files out of the ballots, the catalog and the results, so that the cleanup can remove them. A poster shows the pictures of its ballot and goes with them.
func detachKpopFiles(ctx context.Context, tx *pageTx, ids []int64) error {
	for _, drop := range []string{
		`WITH gone AS (DELETE FROM kpop_ballot_files WHERE file_id = ANY($1) RETURNING ballot_id)
			UPDATE kpop_ballots SET poster_file_id = NULL, version = version + 1 WHERE poster_file_id = ANY($1) OR id IN (SELECT ballot_id FROM gone)`,
		`UPDATE release_artists SET photo_file_id = NULL WHERE photo_file_id = ANY($1)`,
		`UPDATE releases SET mv_cover_file_id = NULL WHERE mv_cover_file_id = ANY($1)`,
		`UPDATE kpop_agencies SET logo_file_id = NULL WHERE logo_file_id = ANY($1)`,
		`UPDATE kpop_idols SET photo_file_id = NULL WHERE photo_file_id = ANY($1)`,
		`UPDATE kpop_tracks SET img_file_id = NULL WHERE img_file_id = ANY($1)`,
	} {
		if _, err := tx.Exec(ctx, drop, ids); err != nil {
			return err
		}
	}
	// Only a whole value that is the picture's address goes. A note of a voter may have the same link in it.
	tag, err := tx.Exec(ctx, `WITH banned AS (SELECT '(?<!\\)"/(media|thumb)/(' || string_agg(sha256, '|') || ')[^"\\]*"' AS link FROM files WHERE id = ANY($1)),
		cut AS (UPDATE kpop_season_snapshots SET
			file_ids = ARRAY(SELECT unnest(file_ids) EXCEPT SELECT unnest($1::bigint[])),
			wrapped_json = regexp_replace(wrapped_json::text, link, '""', 'g')::jsonb,
			details_json = regexp_replace(details_json::text, link, '""', 'g')::jsonb
			FROM banned WHERE file_ids && $1 RETURNING season_id)
		UPDATE kpop_seasons SET schema_rev = schema_rev + 1, updated_at = now(),
			music_config = CASE WHEN (music_config->>'audio_file_id')::bigint = ANY($1) THEN music_config - 'audio_file_id' - 'audio_url' ELSE music_config END
			WHERE (music_config->>'audio_file_id')::bigint = ANY($1) OR id IN (SELECT season_id FROM cut)`, ids)
	tx.seasons = tx.seasons || tag.RowsAffected() > 0
	return err
}
