package store

import (
	"cmp"
	"context"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/rawizhere/pabochan/internal/board"
	"github.com/rawizhere/pabochan/internal/markup"
)

const (
	threadCost = 10
	replyCost  = 1
)

// NewPost is a checked post with its files already saved. ThreadID 0 starts a thread.
type NewPost struct {
	Board     string
	ThreadID  int64
	Subject   string
	Body      string
	Sage      bool
	Sticky    bool
	Capcode   bool
	Author    string
	Tripcode  string
	Icon      string
	StickerID string
	Files     []Attachment
	Actor     []byte
	Poster    []byte
	Staff     *board.Staff
	Telegram  *TelegramOrigin
	Room      *NewRoom
	Video     *board.Video
	Videos    []board.Video
	Poll      *board.NewPoll
	// PassOptional spends captcha credits only if the poster has them.
	PassOptional bool
}

type Attachment struct {
	FileID  int64
	Name    string
	Spoiler bool
}

// TelegramOrigin ties a post to its chat messages; OwnThread enforces the normal thread pause.
type TelegramOrigin struct {
	TopicID    int64
	Dedicated  bool
	ChatID     int64
	MessageIDs []int64
	UpdateIDs  []int64
	OwnThread  bool
}

// CreatePost applies every posting rule and saves the post in one transaction. It returns the post number.
func (s *Store) CreatePost(ctx context.Context, n NewPost) (int64, error) {
	var id int64
	err := s.threadsTx(ctx, func(tx pgx.Tx) ([]int64, error) {
		b, err := s.admitForm(ctx, tx, n)
		if err != nil {
			return nil, err
		}
		// The number is taken under the thread lock, so numbers in a thread grow in commit order.
		if id, err = value[int64](ctx, tx, `SELECT nextval('post_number')`); err != nil {
			return nil, err
		}
		changed, err := insertPost(ctx, tx, b, id, n, s.Settings().SimilarBans)
		if err != nil {
			return nil, err
		}
		if n.Room != nil {
			if err := createRoom(ctx, tx, id, n); err != nil {
				return nil, err
			}
			if len(n.Videos) > 0 {
				if _, err := s.enqueueVideos(ctx, tx, id, &id, n, n.Videos, true); err != nil {
					return nil, err
				}
			} else if n.Video != nil {
				if err := s.enqueueVideo(ctx, tx, id, &id, n); err != nil {
					return nil, err
				}
			}
		}
		if n.Telegram != nil {
			if n.Telegram.Dedicated {
				if err := mustAffect(tx.Exec(ctx, `SELECT FROM telegram_routes WHERE thread_id=$1 AND chat_id=$2 AND topic_id=$3 AND dedicated AND to_board`, n.ThreadID, n.Telegram.ChatID, n.Telegram.TopicID)); err != nil {
					return nil, err
				}
			}
			return changed, recordTelegram(ctx, tx, id, n)
		}
		if s.Settings().Telegram == board.TelegramOff {
			return changed, nil
		}
		_, err = tx.Exec(ctx, enqueuePost, id, cmp.Or(n.ThreadID, id))
		return changed, err
	})
	return id, err
}

func (s *Store) admitForm(ctx context.Context, tx pgx.Tx, n NewPost) (board.Board, error) {
	// Openings must see the previous archive cutoff. Replies can share the board lock.
	lock := " FOR SHARE"
	if n.ThreadID == 0 {
		lock = " FOR NO KEY UPDATE"
	}
	b, err := one[board.Board](ctx, tx, `SELECT `+boardColumns+` FROM boards WHERE slug = $1`+lock, n.Board)
	if err != nil {
		return b, err
	}
	if err := s.admit(ctx, tx, b, n); err != nil {
		return b, err
	}
	if n.ThreadID != 0 {
		if err := lockForReply(ctx, tx, b, n); err != nil {
			return b, err
		}
	}
	return b, nil
}

// admit checks who may write: access, bans, frequency and captcha credits.
func (s *Store) admit(ctx context.Context, tx pgx.Tx, b board.Board, n NewPost) error {
	if err := checkBan(ctx, tx, n.Actor, b.Slug); err != nil {
		return err
	}
	if n.Telegram != nil {
		if b.StaffOnly {
			return board.ErrForbidden
		}
		if n.Telegram.OwnThread {
			return takeTurn(ctx, tx, n.Actor, "thread", s.threadInterval())
		}
		return nil
	}
	switch {
	case !n.Staff.CanView(b):
		return board.ErrNotFound
	case !n.Staff.CanPost(b):
		return board.Invalid("Only moderators can post on this board.")
	case len(n.Files) > b.MaxFiles:
		return board.Invalid("Too many files.")
	case n.Staff.RoleOn(b.Slug) >= board.Janitor:
		return nil
	}
	settings := s.Settings()
	if !settings.Posting {
		return board.Invalid("Posting is temporarily closed.")
	}
	cost := replyCost
	if n.ThreadID == 0 {
		cost = threadCost
		if err := takeTurn(ctx, tx, n.Actor, "thread", s.threadInterval()); err != nil {
			return err
		}
	}
	if !settings.Captcha {
		return nil
	}
	tag, err := tx.Exec(ctx, `UPDATE passes SET credits = credits - $2
		WHERE poster = $1 AND credits >= $2 AND expires_at > now()`, n.Poster, cost)
	if err == nil && tag.RowsAffected() == 0 && !n.PassOptional {
		return board.ErrCaptchaNeeded
	}
	return err
}

func (s *Store) threadInterval() time.Duration {
	return time.Duration(s.Settings().ThreadInterval) * time.Second
}

func takeTurn(ctx context.Context, tx pgx.Tx, actor []byte, kind string, interval time.Duration) error {
	tag, err := tx.Exec(ctx, `INSERT INTO post_rates (actor, kind, posted_at) VALUES ($1, $2, now())
		ON CONFLICT (actor, kind) DO UPDATE SET posted_at = now() WHERE post_rates.posted_at <= now() - $3::interval`,
		actor, kind, interval)
	if err != nil || tag.RowsAffected() == 1 {
		return err
	}
	last, err := value[time.Time](ctx, tx, `SELECT posted_at FROM post_rates WHERE actor = $1 AND kind = $2`, actor, kind)
	if err != nil {
		return err
	}
	return board.TooFast{Wait: max(0, interval-time.Since(last))}
}

func checkBan(ctx context.Context, q querier, actor []byte, slug string) error {
	bans, err := list[board.Ban](ctx, q, `SELECT `+banColumns+` FROM bans
		WHERE actor = $1 AND (board IS NULL OR board = $2) AND expires_at > now() ORDER BY expires_at DESC LIMIT 1`, actor, slug)
	if err != nil || len(bans) == 0 {
		return err
	}
	return board.Banned{Ban: bans[0]}
}

func lockForReply(ctx context.Context, tx pgx.Tx, b board.Board, n NewPost) error {
	t, err := one[struct{ Locked, Archived bool }](ctx, tx, `SELECT locked, archived_at IS NOT NULL AS archived FROM threads WHERE id = $1 AND board = $2 FOR UPDATE`,
		n.ThreadID, b.Slug)
	switch {
	case err != nil:
		return err
	case t.Archived:
		return board.Invalid("This thread is archived. You cannot reply.")
	// A lock on the thread of a chat stops visitors of the site, the chat goes on.
	case t.Locked && (n.Telegram == nil || n.Telegram.Dedicated) && n.Staff.RoleOn(b.Slug) < board.Moderator:
		return board.Invalid("This thread is locked.")
	}
	return nil
}

// insertPost returns its own thread, the threads it quotes and the threads it pushed into the archive.
func insertPost(ctx context.Context, tx pgx.Tx, b board.Board, id int64, n NewPost, similar bool) (threadIDs []int64, err error) {
	threadID, source, capcode := n.ThreadID, board.SourceWeb, ""
	if n.Telegram != nil {
		source = board.SourceTelegram
	}
	if role := n.Staff.RoleOn(b.Slug); n.Capcode && role >= board.Janitor {
		capcode = role.String()
	}
	if threadID == 0 {
		threadID = id
		_, err := tx.Exec(ctx, `INSERT INTO threads (id, board, subject, file_count, sticky) VALUES ($1, $2, $3, $4, $5)`,
			id, b.Slug, n.Subject, len(n.Files), n.Sticky)
		if err != nil {
			return nil, err
		}
	}
	nodes := markup.Parse(n.Body)
	_, err = tx.Exec(ctx, `INSERT INTO posts
		(id, thread_id, body, rolls, sage, capcode, author, tripcode, icon, sticker_id, source, actor, poster, by_op)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13,
			coalesce((SELECT poster = $13 FROM posts WHERE id = $2), false))`,
		id, threadID, n.Body, markup.Throw(nodes), n.Sage, capcode, n.Author, n.Tripcode, n.Icon, n.StickerID, source, n.Actor, n.Poster)
	if err != nil {
		return nil, err
	}
	if err := attachFiles(ctx, tx, id, n.Files, similar); err != nil {
		return nil, err
	}
	linked, err := writeLinks(ctx, tx, id, b.Slug, nodes)
	if err != nil {
		return nil, err
	}
	if n.Poll != nil {
		if err := insertPoll(ctx, tx, id, *n.Poll); err != nil {
			return nil, err
		}
	}
	if n.ThreadID == 0 {
		archived, err := archiveOverflow(ctx, tx, b)
		return append(append(linked, archived...), threadID), err
	}
	_, err = tx.Exec(ctx, `UPDATE threads t SET post_count = post_count + 1, file_count = file_count + $2,
		bumped_at = CASE WHEN $3 OR (post_count >= $4 AND board <> '`+board.RoomsSlug+`' AND NOT `+linkedToChat+`) THEN bumped_at ELSE now() END WHERE id = $1`,
		threadID, len(n.Files), n.Sage, b.BumpLimit)
	return append(linked, threadID), err
}

func archiveOverflow(ctx context.Context, tx pgx.Tx, b board.Board) (threadIDs []int64, err error) {
	return column[int64](ctx, tx, `UPDATE threads SET archived_at = now() WHERE id IN (
		SELECT t.id FROM threads t WHERE t.board = $1 AND t.archived_at IS NULL AND NOT t.sticky AND NOT `+linkedToChat+`
		ORDER BY t.bumped_at DESC, t.id DESC OFFSET $2) RETURNING id`, b.Slug, b.ThreadLimit)
}

// GrantPass refills the credits of a browser after a solved captcha.
func (s *Store) GrantPass(ctx context.Context, poster []byte) error {
	settings := s.Settings()
	_, err := s.pool.Exec(ctx, `INSERT INTO passes (poster, credits, expires_at) VALUES ($1, $2, now() + $3::interval)
		ON CONFLICT (poster) DO UPDATE SET credits = excluded.credits, expires_at = excluded.expires_at`,
		poster, settings.PassCredits, time.Duration(settings.PassHours)*time.Hour)
	return err
}

// HasPass tells whether the next post needs no captcha.
func (s *Store) HasPass(ctx context.Context, poster []byte, newThread bool) (bool, error) {
	if !s.Settings().Captcha {
		return true, nil
	}
	cost := replyCost
	if newThread {
		cost = threadCost
	}
	return value[bool](ctx, s.pool, `SELECT EXISTS (
		SELECT FROM passes WHERE poster = $1 AND credits >= $2 AND expires_at > now())`, poster, cost)
}

// CheckBan returns board.Banned when the author may not write on the board.
func (s *Store) CheckBan(ctx context.Context, actor []byte, slug string) error {
	return checkBan(ctx, s.pool, actor, slug)
}

func attachFiles(ctx context.Context, tx pgx.Tx, id int64, files []Attachment, similar bool) error {
	if len(files) == 0 {
		return nil
	}
	ids := make([]int64, len(files))
	names := make([]string, len(files))
	spoilers := make([]bool, len(files))
	for i, f := range files {
		ids[i], names[i], spoilers[i] = f.FileID, f.Name, f.Spoiler
	}
	// Lock in ID order, then check bans in a fresh snapshot after any concurrent moderator commits.
	_, err := tx.Exec(ctx, `SELECT id FROM files WHERE id=ANY($1) ORDER BY id FOR UPDATE`, ids)
	if err != nil {
		return err
	}
	if err := checkFileBan(ctx, tx, ids, "", similar); err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `INSERT INTO post_files (post_id,position,file_id,name,spoiler)
		SELECT $1,ord-1,file_id,name,spoiler
		FROM unnest($2::bigint[], $3::text[], $4::boolean[]) WITH ORDINALITY AS f(file_id,name,spoiler,ord)`, id, ids, names, spoilers)
	return err
}

func writeLinks(ctx context.Context, tx pgx.Tx, id int64, slug string, nodes []markup.Node) (threadIDs []int64, err error) {
	refs := markup.Refs(nodes)
	if len(refs) == 0 {
		return nil, nil
	}
	return column[int64](ctx, tx, `WITH targets AS (
  SELECT p.id,p.thread_id FROM posts p JOIN threads t ON t.id=p.thread_id JOIN boards b ON b.slug=t.board
  WHERE p.id=ANY($2) AND p.id<>$1 AND (NOT b.staff_only OR b.slug=$3)
 ), inserted AS (
  INSERT INTO post_links (source,target) SELECT $1,id FROM targets
 ) SELECT DISTINCT thread_id FROM targets`, id, refs, slug)
}
