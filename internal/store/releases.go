package store

import (
	"context"
	"fmt"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/rawizhere/pabochan/internal/board"
)

const (
	shownPost    = `EXISTS (SELECT 1 FROM release_artists a WHERE a.enabled AND a.id = ANY(p.artist_ids))`
	releaseOrder = "day, at NULLS LAST, artist"
)

func (s *Store) Releases(ctx context.Context, f board.ReleaseFilter) ([]board.Release, error) {
	order := "day DESC, at DESC NULLS LAST, artist"
	if f.OneMonth() {
		order = releaseOrder
	}
	var from, to *time.Time
	monthOnly := 0
	if f.Year != 0 {
		var start, end time.Time
		if f.Month != 0 {
			start = time.Date(f.Year, f.Month, 1, 0, 0, 0, 0, time.UTC)
			end = start.AddDate(0, 1, 0)
		} else {
			start = time.Date(f.Year, time.January, 1, 0, 0, 0, 0, time.UTC)
			end = start.AddDate(1, 0, 0)
		}
		from, to = &start, &end
	} else if f.Month != 0 {
		monthOnly = int(f.Month)
	}
	return s.listReleases(ctx, `($1::date IS NULL OR (r.day >= $1 AND r.day < $2))
		AND ($3 = 0 OR extract(month FROM r.day) = $3)
		AND ($4 = 0 OR $4 = ANY(p.artist_ids))
		AND ($5 = '' OR strpos(lower(r.artist), lower($5)) > 0 OR strpos(lower(r.title), lower($5)) > 0 OR strpos(lower(r.track), lower($5)) > 0)`, order, board.ReleaseLimit, from, to, monthOnly, f.ArtistID, f.Query)
}

func (s *Store) NextReleases(ctx context.Context, from time.Time, limit int) ([]board.Release, error) {
	return s.listReleases(ctx, `r.day >= $1`, releaseOrder, limit, from)
}

func (s *Store) listReleases(ctx context.Context, where, order string, limit int, args ...any) ([]board.Release, error) {
	return list[board.Release](ctx, s.pool, `SELECT * FROM (
			SELECT DISTINCT ON (r.day, lower(r.title), p.artist_ids[1])
				r.post_id, r.day, r.at, r.artist, r.kind, r.title, r.track, r.youtube, r.spotify, p.source_url, p.cover, p.artist_ids
			FROM releases r JOIN release_posts p ON p.id = r.post_id
			WHERE `+shownPost+` AND `+where+`
			ORDER BY r.day, lower(r.title), p.artist_ids[1], r.position, r.at NULLS LAST, r.post_id
		) found ORDER BY `+order+` LIMIT `+strconv.Itoa(limit), args...)
}

func (s *Store) ReleaseYears(ctx context.Context) ([]int, error) {
	return column[int](ctx, s.pool, `SELECT DISTINCT extract(year FROM r.day)::int AS year
		FROM releases r JOIN release_posts p ON p.id = r.post_id WHERE `+shownPost+` ORDER BY year DESC`)
}

func (s *Store) ReleaseArtists(ctx context.Context) ([]board.ReleaseArtist, error) {
	return list[board.ReleaseArtist](ctx, s.pool, `SELECT a.id, a.name, a.enabled, count(*) AS posts
		FROM release_artists a JOIN release_posts p ON a.id = ANY(p.artist_ids)
		GROUP BY a.id ORDER BY lower(a.name), a.id`)
}

// listsTx is for writes to releases, which no thread page shows.
func (s *Store) listsTx(ctx context.Context, fn func(pgx.Tx) error) error {
	return s.threadsTx(ctx, func(tx pgx.Tx) ([]int64, error) { return nil, fn(tx) })
}

// Keep state for artists absent from shown, since the form did not list them.
func (s *Store) SetReleaseArtists(ctx context.Context, by *board.Staff, shown, enabled []int64) error {
	return s.listsTx(ctx, func(tx pgx.Tx) error {
		changed, err := column[bool](ctx, tx, `UPDATE release_artists SET enabled = NOT enabled
			WHERE id = ANY($1) AND enabled <> (id = ANY($2)) RETURNING enabled`, shown, enabled)
		if err != nil || len(changed) == 0 {
			return err
		}
		on := 0
		for _, enabled := range changed {
			if enabled {
				on++
			}
		}
		return logAction(ctx, tx, by, "Release artists", nil, nil, fmt.Sprintf("on: %d, off: %d", on, len(changed)-on))
	})
}

func (s *Store) ReleaseIndex(ctx context.Context) (map[int64]time.Time, error) {
	posts, err := list[struct {
		ID       int64
		Modified time.Time
	}](ctx, s.pool, `SELECT id, modified FROM release_posts`)
	index := make(map[int64]time.Time, len(posts))
	for _, p := range posts {
		index[p.ID] = p.Modified
	}
	return index, err
}

func (s *Store) SaveReleaseArtists(ctx context.Context, artists []board.ReleaseArtist, enabled bool) error {
	return s.txIfChanged(ctx, func(tx pgx.Tx) (bool, []int64, error) {
		ids, names := make([]int64, len(artists)), make([]string, len(artists))
		for i, a := range artists {
			ids[i], names[i] = a.ID, a.Name
		}
		tag, err := tx.Exec(ctx, `INSERT INTO release_artists (id, name, enabled) SELECT DISTINCT ON (id) id, name, $3::bool FROM unnest($1::bigint[], $2::text[]) AS t(id, name)
			ON CONFLICT (id) DO UPDATE SET name = excluded.name WHERE release_artists.name <> excluded.name`, ids, names, enabled)
		return tag.RowsAffected() > 0, nil, err
	})
}

func (s *Store) SaveReleasePosts(ctx context.Context, posts []board.ReleasePost) error {
	if len(posts) == 0 {
		return nil
	}
	return s.listsTx(ctx, func(tx pgx.Tx) error {
		var batch pgx.Batch
		for _, p := range posts {
			batch.Queue(`INSERT INTO release_posts (id, modified, source_url, artist_ids, cover_url) VALUES ($1, $2, $3, $4, $5)
				ON CONFLICT (id) DO UPDATE SET modified = excluded.modified, source_url = excluded.source_url,
					artist_ids = excluded.artist_ids, cover_url = excluded.cover_url`, p.ID, p.Modified, p.SourceURL, p.ArtistIDs, p.CoverURL)
			batch.Queue(`DELETE FROM releases WHERE post_id = $1`, p.ID)
			for i, r := range p.Releases {
				batch.Queue(`INSERT INTO releases (post_id, position, day, at, artist, kind, title, track, youtube, spotify)
					VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)`, p.ID, i, r.Day, r.At, r.Artist, r.Kind, r.Title, r.Track, r.YouTube, r.Spotify)
			}
		}
		return tx.SendBatch(ctx, &batch).Close()
	})
}

// Keep past releases as an archive even after the source removes their posts.
func (s *Store) DropCancelledReleases(ctx context.Context, present []int64, today time.Time) error {
	return s.txIfChanged(ctx, func(tx pgx.Tx) (bool, []int64, error) {
		tag, err := tx.Exec(ctx, `DELETE FROM release_posts p WHERE NOT id = ANY($1)
			AND EXISTS (SELECT 1 FROM releases r WHERE r.post_id = p.id AND r.day >= $2)`, present, today)
		return tag.RowsAffected() > 0, nil, err
	})
}

func (s *Store) StaleCovers(ctx context.Context) ([]board.ReleasePost, error) {
	posts, err := list[struct {
		ID       int64
		CoverURL string
	}](ctx, s.pool, `SELECT id, cover_url FROM release_posts p WHERE cover_url <> '' AND cover_url <> cover_from AND `+shownPost+` ORDER BY id DESC`)
	out := make([]board.ReleasePost, len(posts))
	for i, p := range posts {
		out[i] = board.ReleasePost{ID: p.ID, CoverURL: p.CoverURL}
	}
	return out, err
}

func (s *Store) SetReleaseCovers(ctx context.Context, posts []int64, from, names []string) error {
	return s.listsTx(ctx, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `UPDATE release_posts p SET cover = t.name, cover_from = t.source
			FROM unnest($1::bigint[], $2::text[], $3::text[]) AS t(id, source, name) WHERE p.id = t.id`, posts, from, names)
		return err
	})
}

func (s *Store) ReleaseCovers(ctx context.Context) ([]string, error) {
	return column[string](ctx, s.pool, `SELECT DISTINCT cover FROM release_posts WHERE cover <> ''`)
}

func (s *Store) CalendarStatus(ctx context.Context) (board.CalendarStatus, error) {
	return one[board.CalendarStatus](ctx, s.pool, `SELECT EXISTS (SELECT FROM release_posts) AS ready, finished_at FROM release_checks`)
}

func (s *Store) ReleaseStatus(ctx context.Context) (board.ReleaseStatus, error) {
	return one[board.ReleaseStatus](ctx, s.pool, `SELECT started_at, finished_at, error,
		(SELECT count(*) FROM release_posts) AS posts, (SELECT count(*) FROM release_posts WHERE cover <> '') AS covers FROM release_checks`)
}

// StartReleaseCheck leaves an error until the check ends, so a check cut off by a restart is repeated soon.
func (s *Store) StartReleaseCheck(ctx context.Context) error {
	_, err := s.pool.Exec(ctx, `UPDATE release_checks SET started_at = now(), error = 'interrupted'`)
	return err
}

// Skips Store.tx because pages read release status uncached; finished_at updates only on success.
func (s *Store) FinishReleaseCheck(ctx context.Context, failure string) error {
	_, err := s.pool.Exec(ctx, `UPDATE release_checks SET error = $1, finished_at = CASE WHEN $1 = '' THEN now() ELSE finished_at END`, failure)
	return err
}
