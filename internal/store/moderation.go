package store

import (
	"context"
	"fmt"
	"slices"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"

	"github.com/rawizhere/pabochan/internal/board"
)

const (
	banColumns        = `id, board, reason, created_by, created_at, expires_at, post_id`
	selfDeleteWindow  = time.Hour
	reportsPerHour    = 10
	maxBan            = 10 * 365 * 24 * time.Hour
	modLogPageSize    = 200
	reportsPageSize   = 100
	noAuthorOnPost    = board.Invalid("The author's data is already erased, so you cannot ban them.")
	tooLateToDelete   = board.Invalid("You can delete your post only within an hour.")
	notYourPost       = board.Invalid("This is not your post, or your cookie has changed.")
	threadHasReplies  = board.Invalid("The thread already has replies. Only a moderator can delete it.")
	tooManyReports    = board.Invalid("Too many reports. Try again in an hour.")
	reportReasonRule  = board.Invalid("The reason must have 1 to 200 characters.")
	banDurationRule   = board.Invalid("Choose the ban length.")
	nothingToModerate = board.Invalid("Choose an action.")
)

// Verdict is what staff decided about a post. A zero BanFor means no ban.
type Verdict struct {
	Delete    bool
	DeleteAll bool
	BanFiles  bool
	BanFor    time.Duration
	Global    bool
	Reason    string
}

func (v Verdict) minimumRole() board.Role {
	switch {
	case v.Global, v.BanFiles:
		return board.Admin
	case v.BanFor > 0, v.DeleteAll:
		return board.Moderator
	}
	return board.Janitor
}

func (v Verdict) validate() error {
	switch {
	case v.BanFor < 0 || v.BanFor > maxBan:
		return banDurationRule
	case v.BanFor > 0 && (v.Reason == "" || utf8.RuneCountInString(v.Reason) > board.MaxReason):
		return reportReasonRule
	case !v.Delete && !v.DeleteAll && !v.BanFiles && v.BanFor == 0:
		return nothingToModerate
	}
	return nil
}

// Removed tells open pages which post to drop. The whole thread is gone when both numbers match.
type Removed struct {
	PostID   int64
	ThreadID int64
}

type target struct {
	Board    string
	ThreadID int64
	Actor    []byte
}

// Moderate applies a verdict to a post and logs it.
func (s *Store) Moderate(ctx context.Context, by *board.Staff, postID int64, v Verdict) ([]Removed, error) {
	if err := v.validate(); err != nil {
		return nil, err
	}
	var removed []Removed
	err := s.pagesTx(ctx, func(tx *pageTx) error {
		t, err := one[target](ctx, tx, `SELECT t.board, p.thread_id, p.actor
			FROM posts p JOIN threads t ON t.id = p.thread_id WHERE p.id = $1`, postID)
		if err != nil {
			return err
		}
		if by.RoleOn(t.Board) < v.minimumRole() {
			return board.ErrForbidden
		}
		if (v.BanFor > 0 || v.DeleteAll) && t.Actor == nil {
			return noAuthorOnPost
		}
		if v.BanFor > 0 {
			if err := ban(ctx, tx, by, t, postID, v); err != nil {
				return err
			}
		}
		if v.BanFiles {
			if err := banFiles(ctx, tx, by, t.Board, postID); err != nil {
				return err
			}
		}
		// A verdict without a deletion or a file ban changes no page.
		tx.threads()
		removed, err = applyDelete(ctx, tx, by, t, postID, v)
		return err
	})
	return removed, err
}

func ban(ctx context.Context, tx pgx.Tx, by *board.Staff, t target, postID int64, v Verdict) error {
	scope := &t.Board
	if v.Global {
		scope = nil
	}
	expires := time.Now().Add(v.BanFor)
	_, err := tx.Exec(ctx, `INSERT INTO bans (actor, board, reason, created_by, expires_at, post_id)
		VALUES ($1, $2, $3, $4, $5, $6)`, t.Actor, scope, v.Reason, by.Name, expires, postID)
	if err != nil {
		return err
	}
	detail := fmt.Sprintf("until %s UTC: %s", expires.UTC().Format("02.01.2006 15:04"), v.Reason)
	return logAction(ctx, tx, by, "Ban", scope, &postID, detail)
}

// banFiles forbids the files of a post and takes them out of every other post.
func banFiles(ctx context.Context, tx *pageTx, by *board.Staff, slug string, postID int64) error {
	ids, err := column[int64](ctx, tx, `UPDATE files SET touched_at = '-infinity'
		WHERE id IN (SELECT file_id FROM post_files WHERE post_id = $1) RETURNING id`, postID)
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `INSERT INTO banned_files (sha256, created_by, fingerprint) SELECT sha256, $2, fingerprint FROM files WHERE id = ANY($1)
		ON CONFLICT DO NOTHING`, ids, by.Name)
	if err != nil {
		return err
	}
	if err := detachFiles(ctx, tx, ids); err != nil {
		return err
	}
	return logAction(ctx, tx, by, "Files banned", &slug, &postID, fmt.Sprintf("files: %d", len(ids)))
}

func detachFiles(ctx context.Context, tx *pageTx, ids []int64) error {
	threads, err := column[int64](ctx, tx, `WITH gone AS (DELETE FROM post_files WHERE file_id = ANY($1) RETURNING post_id)
		SELECT DISTINCT p.thread_id FROM gone JOIN posts p ON p.id = gone.post_id`, ids)
	if err != nil {
		return err
	}
	tx.threads(threads...)
	// Without these references the cleanup removes the files, also from the catalog and from frozen results.
	for _, drop := range []string{
		`DELETE FROM kpop_ballot_files WHERE file_id = ANY($1)`,
		`UPDATE kpop_ballots SET poster_file_id = NULL WHERE poster_file_id = ANY($1)`,
		`UPDATE release_artists SET photo_file_id = NULL WHERE photo_file_id = ANY($1)`,
		`UPDATE releases SET mv_cover_file_id = NULL WHERE mv_cover_file_id = ANY($1)`,
		`UPDATE kpop_agencies SET logo_file_id = NULL WHERE logo_file_id = ANY($1)`,
		`UPDATE kpop_idols SET photo_file_id = NULL WHERE photo_file_id = ANY($1)`,
		`UPDATE kpop_tracks SET img_file_id = NULL WHERE img_file_id = ANY($1)`,
		`UPDATE kpop_season_snapshots SET file_ids = ARRAY(SELECT unnest(file_ids) EXCEPT SELECT unnest($1::bigint[])) WHERE file_ids && $1`,
		`UPDATE kpop_seasons SET music_config = music_config - 'audio_file_id' - 'audio_url' WHERE (music_config->>'audio_file_id')::bigint = ANY($1)`,
	} {
		if _, err := tx.Exec(ctx, drop, ids); err != nil {
			return err
		}
	}
	return recount(ctx, tx, threads)
}

func applyDelete(ctx context.Context, tx *pageTx, by *board.Staff, t target, postID int64, v Verdict) (removed []Removed, err error) {
	ids := []int64{postID}
	switch {
	case v.DeleteAll:
		ids, err = column[int64](ctx, tx, `SELECT p.id FROM posts p JOIN threads t ON t.id = p.thread_id
			WHERE p.actor = $1 AND ($2 OR t.board = $3)`, t.Actor, v.Global, t.Board)
		if err != nil {
			return nil, err
		}
	case !v.Delete:
		return nil, nil
	}
	if err := logAction(ctx, tx, by, "Deletion", &t.Board, &postID, fmt.Sprintf("posts: %d", len(ids))); err != nil {
		return nil, err
	}
	return deletePosts(ctx, tx, ids)
}

// lockForDelete also names the threads that quote these posts or are quoted by them.
func lockForDelete(ctx context.Context, tx *pageTx, ids []int64) error {
	for _, lock := range []string{
		`SELECT FROM threads WHERE id IN (SELECT thread_id FROM posts WHERE id = ANY($1)) ORDER BY id FOR UPDATE`,
		`SELECT FROM posts WHERE id = ANY($1) OR thread_id = ANY($1) ORDER BY id FOR UPDATE`,
	} {
		if _, err := tx.Exec(ctx, lock, ids); err != nil {
			return err
		}
	}
	linked, err := column[int64](ctx, tx, `WITH gone AS (SELECT id FROM posts WHERE id = ANY($1) OR thread_id = ANY($1)),
		linked AS (SELECT target AS id FROM post_links JOIN gone ON gone.id = source
			UNION SELECT source FROM post_links JOIN gone ON gone.id = target)
		SELECT DISTINCT thread_id FROM posts JOIN linked USING (id)`, ids)
	tx.threads(linked...)
	return err
}

// deletePosts removes posts, threads for OP deletions, and Telegram copies after waiting for PartSent locks.
func deletePosts(ctx context.Context, tx *pageTx, ids []int64) (removed []Removed, err error) {
	if err := lockForDelete(ctx, tx, ids); err != nil {
		return nil, err
	}
	_, err = tx.Exec(ctx, `INSERT INTO telegram_outbox (board, chat_id, topic_id, delete_message)
		SELECT t.board, m.chat_id, 0, m.message_id FROM telegram_messages m
		JOIN posts p ON p.id = m.post_id JOIN threads t ON t.id = p.thread_id
		WHERE m.outgoing AND (p.id = ANY($1) OR p.thread_id = ANY($1))
        AND NOT (p.thread_id = ANY($1) AND EXISTS (
            SELECT FROM telegram_topics x WHERE x.thread_id=p.thread_id
            AND x.chat_id=m.chat_id AND x.topic_id=m.topic_id))`, ids)
	if err != nil {
		return nil, err
	}
	removed, err = list[Removed](ctx, tx, `DELETE FROM posts WHERE id = ANY($1) RETURNING id AS post_id, thread_id`, ids)
	if err != nil {
		return nil, err
	}
	if _, err := tx.Exec(ctx, `DELETE FROM threads WHERE id = ANY($1)`, ids); err != nil {
		return nil, err
	}
	threads := make([]int64, len(removed))
	for i, r := range removed {
		threads[i] = r.ThreadID
	}
	slices.Sort(threads)
	threads = slices.Compact(threads)
	tx.threads(threads...)
	return removed, recount(ctx, tx, threads)
}

func recount(ctx context.Context, tx pgx.Tx, threads []int64) error {
	_, err := tx.Exec(ctx, `UPDATE threads t SET
		post_count = (SELECT count(*) FROM posts WHERE thread_id = t.id),
		file_count = (SELECT count(*) FROM post_files pf JOIN posts p ON p.id = pf.post_id WHERE p.thread_id = t.id),
		bumped_at = coalesce((SELECT max(created_at) FROM (
			SELECT created_at, sage FROM posts WHERE thread_id = t.id ORDER BY id LIMIT CASE WHEN t.board<>'`+board.RoomsSlug+`' AND NOT `+linkedToChat+` THEN b.bump_limit END) counted
			WHERE NOT sage), t.bumped_at)
		FROM boards b WHERE b.slug = t.board AND t.id = ANY($1)`, threads)
	return err
}

// OwnPosts returns only IDs, never the browser identifier used to match them.
func (s *Store) OwnPosts(ctx context.Context, poster []byte, boards []string) ([]string, error) {
	return column[string](ctx, s.pool, `SELECT p.id::text FROM posts p JOIN threads t ON t.id=p.thread_id
		WHERE p.poster=$1 AND t.board=ANY($2)`, poster, boards)
}

func selfDeleteError(own bool, created time.Time, op bool, count int) error {
	switch {
	case !own:
		return notYourPost
	case time.Since(created) > selfDeleteWindow:
		return tooLateToDelete
	case op && count > 1:
		return threadHasReplies
	}
	return nil
}

func (s *Store) CanDeleteOwn(ctx context.Context, p board.Post, t board.Thread, poster []byte) (bool, error) {
	if poster == nil || selfDeleteError(true, p.CreatedAt, p.IsOP(), t.PostCount) != nil {
		return false, nil
	}
	return value[bool](ctx, s.pool, `SELECT EXISTS (SELECT FROM posts WHERE id=$1 AND poster=$2)`, p.ID, poster)
}

// DeleteOwn lets the author remove a fresh post from the same browser.
func (s *Store) DeleteOwn(ctx context.Context, postID int64, poster []byte) ([]Removed, error) {
	var removed []Removed
	err := s.pagesTx(ctx, func(tx *pageTx) error {
		p, err := one[struct {
			Own       bool
			CreatedAt time.Time
			PostCount int
			IsOP      bool `db:"is_op"`
		}](ctx, tx, `SELECT coalesce(p.poster = $2, false) AS own, p.created_at, t.post_count, p.id = t.id AS is_op
			FROM posts p JOIN threads t ON t.id = p.thread_id WHERE p.id = $1 FOR UPDATE OF t`, postID, poster)
		if err != nil {
			return err
		}
		if err = selfDeleteError(p.Own, p.CreatedAt, p.IsOP, p.PostCount); err != nil {
			return err
		}
		removed, err = deletePosts(ctx, tx, []int64{postID})
		return err
	})
	return removed, err
}

// SetThreadFlags pins or locks a thread.
func (s *Store) SetThreadFlags(ctx context.Context, by *board.Staff, threadID int64, sticky, locked bool) error {
	return s.pagesTx(ctx, func(tx *pageTx) error {
		slug, err := value[string](ctx, tx, `SELECT board FROM threads WHERE id = $1 FOR UPDATE`, threadID)
		if err != nil {
			return err
		}
		if by.RoleOn(slug) < board.Moderator {
			return board.ErrForbidden
		}
		sticky, err = value[bool](ctx, tx, `UPDATE threads SET sticky = CASE WHEN board='`+board.RoomsSlug+`' THEN sticky ELSE $2 END,
 locked = $3 WHERE id = $1 RETURNING sticky`, threadID, sticky, locked)
		if err != nil {
			return err
		}
		detail := fmt.Sprintf("sticky: %s, locked: %s", yesNo(sticky), yesNo(locked))
		tx.threads(threadID)
		return logAction(ctx, tx, by, "Thread settings", &slug, &threadID, detail)
	})
}

func yesNo(v bool) string {
	if v {
		return "yes"
	}
	return "no"
}

// Report files a complaint. A second one from the same author replaces the first.
func (s *Store) Report(ctx context.Context, postID int64, actor []byte, reason string) error {
	if reason == "" || utf8.RuneCountInString(reason) > board.MaxReason {
		return reportReasonRule
	}
	return s.runTx(ctx, func(tx pgx.Tx) error {
		// The first report has no row to lock, so serialize the count and insert by actor.
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended(encode($1::bytea,'hex'), 0))`, actor); err != nil {
			return err
		}
		recent, err := value[int](ctx, tx, `SELECT count(*) FROM reports
		WHERE actor = $1 AND created_at > now() - interval '1 hour'`, actor)
		if err != nil {
			return err
		}
		if recent >= reportsPerHour {
			return tooManyReports
		}
		return mustAffect(tx.Exec(ctx, `INSERT INTO reports (post_id, actor, reason)
		SELECT id, $2, $3 FROM posts WHERE id = $1
		ON CONFLICT (post_id, actor) DO UPDATE SET reason = excluded.reason`, postID, actor, reason))
	})
}

// Reports groups complaints by post, most reported first. A nil list of boards means all.
func (s *Store) Reports(ctx context.Context, boards []string) ([]board.Report, error) {
	return list[board.Report](ctx, s.pool, `SELECT p.id AS post_id, p.thread_id, t.board, `+s.visibleText("p.body")+` AS body,
			array_agg(r.reason ORDER BY r.created_at) AS reasons, min(r.created_at) AS created_at
		FROM reports r JOIN posts p ON p.id = r.post_id JOIN threads t ON t.id = p.thread_id
		WHERE $1::text[] IS NULL OR t.board = ANY($1)
		GROUP BY p.id, t.board ORDER BY count(*) DESC, min(r.created_at) LIMIT $2`, boards, reportsPageSize)
}

// DismissReports clears the complaints about a post that breaks no rules.
func (s *Store) DismissReports(ctx context.Context, by *board.Staff, postID int64) error {
	return s.runTx(ctx, func(tx pgx.Tx) error {
		slug, err := value[string](ctx, tx, `SELECT t.board FROM posts p JOIN threads t ON t.id = p.thread_id WHERE p.id = $1`, postID)
		if err != nil {
			return err
		}
		if by.RoleOn(slug) < board.Janitor {
			return board.ErrForbidden
		}
		if _, err := tx.Exec(ctx, `DELETE FROM reports WHERE post_id = $1`, postID); err != nil {
			return err
		}
		return logAction(ctx, tx, by, "Reports dismissed", &slug, &postID, "")
	})
}

// Bans lists active bans. Site-wide bans are visible to admins only.
func (s *Store) Bans(ctx context.Context, boards []string) ([]board.Ban, error) {
	return list[board.Ban](ctx, s.pool, `SELECT `+banColumns+` FROM bans
		WHERE expires_at > now() AND ($1::text[] IS NULL OR board = ANY($1)) ORDER BY id DESC LIMIT $2`, boards, modLogPageSize)
}

func (s *Store) Unban(ctx context.Context, by *board.Staff, id int64) error {
	return s.runTx(ctx, func(tx pgx.Tx) error {
		b, err := one[board.Ban](ctx, tx, `DELETE FROM bans WHERE id = $1 RETURNING `+banColumns, id)
		if err != nil {
			return err
		}
		allowed := by.RoleOn("") == board.Admin
		if b.Board != nil {
			allowed = by.RoleOn(*b.Board) >= board.Moderator
		}
		if !allowed {
			return board.ErrForbidden
		}
		return logAction(ctx, tx, by, "Ban lifted", b.Board, b.PostID, b.Reason)
	})
}

func (s *Store) ModLog(ctx context.Context, boards []string) ([]board.LogEntry, error) {
	return list[board.LogEntry](ctx, s.pool, `SELECT staff, action, board, post_id, detail, created_at FROM mod_log
		WHERE $1::text[] IS NULL OR board = ANY($1) ORDER BY id DESC LIMIT $2`, boards, modLogPageSize)
}

func logAction(ctx context.Context, tx pgx.Tx, by *board.Staff, action string, slug *string, postID *int64, detail string) error {
	_, err := tx.Exec(ctx, `INSERT INTO mod_log (staff, action, board, post_id, detail) VALUES ($1, $2, $3, $4, $5)`,
		by.Name, action, slug, postID, detail)
	return err
}
