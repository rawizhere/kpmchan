package store

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/rawizhere/pabochan/internal/board"
	"github.com/rawizhere/pabochan/internal/identity"
)

const (
	linkCodeLifetime = 15 * time.Minute
	albumSettle      = 2 * time.Second

	bridgeColumns = `b.board, b.chat_id, b.topic_id, b.chat_title, b.thread_id, b.to_chat, b.to_board, b.new_threads,
		b.show_names, b.media, b.originals, b.thread_topics, b.room_topics, b.now_watching`

	// Threads opened from the chat are forwarded too, otherwise their authors would miss the answers.
	enqueuePost = `INSERT INTO telegram_outbox (board, chat_id, topic_id, post_id, media, originals)
		SELECT b.board, b.chat_id, b.topic_id, $1, b.media, b.originals
		FROM telegram_routes b JOIN threads t ON t.id = b.thread_id JOIN posts op ON op.id = t.id
		WHERE t.id = $2 AND b.chat_id IS NOT NULL AND CASE b.to_chat
			WHEN 'all' THEN true
			WHEN 'common' THEN b.dedicated OR b.common OR op.source = 'telegram'
			WHEN 'replies' THEN EXISTS (SELECT FROM post_links l JOIN telegram_messages m ON m.post_id = l.target
				WHERE l.source = $1 AND m.chat_id = b.chat_id AND NOT m.outgoing AND m.topic_id=b.topic_id)
			ELSE false END`
)

// Bridge connects a board with a Telegram chat or with one topic of it.
type Bridge struct {
	Board             string
	ChatID            *int64
	TopicID           int64
	ChatTitle         string
	DedicatedThreadID int64 `db:"-"`
	BridgeOptions
}

// Linked is false while the board waits for the /link command.
func (b Bridge) Linked() bool { return b.ChatID != nil }

// BridgeMedia says which files cross a bridge. The others become links or notes.
type BridgeMedia string

const (
	MediaAll    BridgeMedia = "all"
	MediaImages BridgeMedia = "images"
	MediaNone   BridgeMedia = "none"
)

// IsCommon tells whether the chat is this thread.
func (o BridgeOptions) IsCommon(threadID int64) bool {
	return o.ThreadID != nil && *o.ThreadID == threadID
}

// Skips tells whether a file of this kind stays on its side.
func (m BridgeMedia) Skips(image bool) bool { return m == MediaNone || (m == MediaImages && !image) }

// BridgeScope says which board posts go to the chat.
type BridgeScope string

const (
	ScopeCommon  BridgeScope = "common"
	ScopeReplies BridgeScope = "replies"
	ScopeAll     BridgeScope = "all"
	ScopeNone    BridgeScope = "none"
)

// BridgeOptions configures one board-chat bridge (nil ThreadID starts a new thread on /link).
type BridgeOptions struct {
	ThreadID     *int64
	ToChat       BridgeScope
	ToBoard      bool
	NewThreads   bool
	ShowNames    bool
	Media        BridgeMedia
	Originals    bool
	ThreadTopics bool
	RoomTopics   bool
	NowWatching  bool
}

func (s *Store) Bridge(ctx context.Context, slug string) (Bridge, error) {
	return one[Bridge](ctx, s.pool, `SELECT `+bridgeColumns+` FROM telegram_bridges b WHERE b.board = $1`, slug)
}

func (s *Store) BridgeByChat(ctx context.Context, chatID, topicID int64) (Bridge, error) {
	bridge, err := one[Bridge](ctx, s.pool, `SELECT `+bridgeColumns+` FROM telegram_bridges b
		WHERE b.chat_id = $1 AND b.topic_id = $2`, chatID, topicID)
	if errors.Is(err, board.ErrNotFound) && topicID != 0 {
		return s.topicBridge(ctx, chatID, topicID)
	}
	return bridge, err
}

// NewLinkCode returns a one-time code for the /link command. A nil threadID means that linking starts a thread.
func (s *Store) NewLinkCode(ctx context.Context, by *board.Staff, slug string, threadID *int64) (string, error) {
	code := identity.NewToken()[:16]
	err := s.txIfChanged(ctx, func(tx pgx.Tx) (bool, []int64, error) {
		if err := mustAffect(tx.Exec(ctx, `SELECT FROM boards WHERE slug=$1 AND NOT staff_only FOR SHARE`, slug)); err != nil {
			return false, nil, err
		}
		if err := pinChatThread(ctx, tx, slug, threadID); err != nil {
			return false, nil, err
		}
		tag, err := tx.Exec(ctx, `INSERT INTO telegram_bridges (board, link_code, code_expires_at, thread_id)
			VALUES ($1, $2, now() + $3::interval, $4)
			ON CONFLICT (board) DO UPDATE SET link_code = excluded.link_code, code_expires_at = excluded.code_expires_at,
				thread_id = excluded.thread_id WHERE telegram_bridges.chat_id IS NULL`,
			slug, identity.TokenHash(code), linkCodeLifetime, threadID)
		if err != nil {
			return false, nil, err
		}
		if tag.RowsAffected() == 0 {
			return false, nil, board.Invalid("Unlink the previous chat first.")
		}
		var pinned []int64
		if threadID != nil {
			pinned = []int64{*threadID}
		}
		return threadID != nil, pinned, logAction(ctx, tx, by, "Telegram code", &slug, nil, "")
	})
	return code, err
}

// LinkChat spends a code and connects the chat. It returns the board.
func (s *Store) LinkChat(ctx context.Context, code string, chatID, topicID int64, title string) (board.Board, error) {
	var b board.Board
	err := s.threadsTx(ctx, func(tx pgx.Tx) ([]int64, error) {
		if topicID != 0 {
			taken, err := value[bool](ctx, tx, `SELECT EXISTS(SELECT FROM telegram_topics WHERE chat_id=$1 AND topic_id=$2)`, chatID, topicID)
			if err != nil {
				return nil, err
			}
			if taken {
				return nil, board.Invalid("This topic is already linked to a thread.")
			}
		}
		slug, err := value[string](ctx, tx, `UPDATE telegram_bridges SET chat_id = $2, topic_id = $3, chat_title = $4,
			link_code = NULL, code_expires_at = NULL
			WHERE link_code = $1 AND chat_id IS NULL AND code_expires_at > now() RETURNING board`, identity.TokenHash(code), chatID, topicID, title)
		if isUnique(err) {
			return nil, board.Invalid("This chat is already linked to another board.")
		}
		if err != nil {
			return nil, err
		}
		id, changed, err := chatThread(ctx, tx, slug)
		if err != nil {
			return nil, err
		}
		b, err = getBoard(ctx, tx, slug)
		return append(changed, id), err
	})
	return b, err
}

// ChatThread returns the thread that the chat shares and starts one when it is missing or deleted.
func (s *Store) ChatThread(ctx context.Context, slug string) (int64, error) {
	// Most messages reuse a thread, so avoid a write lock and cache invalidation.
	current, err := value[*int64](ctx, s.pool, `SELECT thread_id FROM telegram_bridges WHERE board=$1`, slug)
	if err != nil {
		return 0, err
	}
	if current != nil {
		return *current, nil
	}
	var id int64
	err = s.threadsTx(ctx, func(tx pgx.Tx) (changed []int64, err error) {
		id, changed, err = chatThread(ctx, tx, slug)
		return changed, err
	})
	return id, err
}

func chatThread(ctx context.Context, tx pgx.Tx, slug string) (id int64, changed []int64, err error) {
	bridge, err := one[Bridge](ctx, tx, `SELECT `+bridgeColumns+` FROM telegram_bridges b WHERE b.board = $1 FOR UPDATE`, slug)
	if err != nil {
		return 0, nil, err
	}
	if bridge.ThreadID != nil {
		return *bridge.ThreadID, nil, nil
	}
	b, err := getBoard(ctx, tx, slug)
	if err != nil {
		return 0, nil, err
	}
	id, err = value[int64](ctx, tx, `SELECT nextval('post_number')`)
	if err != nil {
		return 0, nil, err
	}
	title := cmp.Or(board.NormalizeLine(bridge.ChatTitle), "Telegram")
	changed, err = insertPost(ctx, tx, b, id, NewPost{
		Subject: board.CutSubject("Chat: " + title), Sticky: true,
		Body: "This thread is linked to the Telegram chat “" + title + "”.",
	}, false)
	if err != nil {
		return 0, nil, err
	}
	_, err = tx.Exec(ctx, `UPDATE telegram_bridges SET thread_id = $2 WHERE board = $1`, slug, id)
	return id, changed, err
}

// pinChatThread checks the chosen thread. A pinned thread never goes to the archive.
func pinChatThread(ctx context.Context, tx pgx.Tx, slug string, threadID *int64) error {
	if threadID == nil {
		return nil
	}
	err := mustAffect(tx.Exec(ctx, `UPDATE threads SET sticky = true WHERE id = $1 AND board = $2 AND archived_at IS NULL AND NOT EXISTS(SELECT FROM telegram_topics WHERE thread_id=$1 AND enabled)`, *threadID, slug))
	if errors.Is(err, board.ErrNotFound) {
		return board.Invalid("This board has no such open thread.")
	}
	return err
}

// PinnedThreads lists what an admin can link to the chat.
func (s *Store) PinnedThreads(ctx context.Context, slug string) ([]board.Thread, error) {
	return list[board.Thread](ctx, s.pool, `SELECT `+s.threadFields()+` FROM threads t
		WHERE t.board = $1 AND t.archived_at IS NULL AND NOT EXISTS (SELECT FROM telegram_topics WHERE thread_id=t.id AND enabled) AND (t.sticky OR `+linkedToChat+`) ORDER BY t.id DESC`, slug)
}

type bridgePages struct {
	ThreadID                 *int64
	ThreadTopics, RoomTopics bool
}

func (b bridgePages) change(slug string) (c pageChange) {
	if b.ThreadID != nil {
		c.threadIDs = []int64{*b.ThreadID}
	}
	if b.ThreadTopics {
		c.boards = append(c.boards, slug)
	}
	if b.RoomTopics {
		c.boards = append(c.boards, board.RoomsSlug)
	}
	return c
}

func (s *Store) SetBridgeOptions(ctx context.Context, by *board.Staff, slug string, o BridgeOptions) error {
	if !slices.Contains([]BridgeMedia{MediaAll, MediaImages, MediaNone}, o.Media) {
		return board.Invalid("Choose which files to send.")
	}
	if !slices.Contains([]BridgeScope{ScopeCommon, ScopeReplies, ScopeAll, ScopeNone}, o.ToChat) {
		return board.Invalid("Choose which posts to send to the chat.")
	}
	return s.publishTx(ctx, func(tx pgx.Tx) (pageChange, error) {
		if err := pinChatThread(ctx, tx, slug, o.ThreadID); err != nil {
			return pageChange{}, err
		}
		old, err := one[bridgePages](ctx, tx, `UPDATE telegram_bridges b SET to_chat = $2, to_board = $3, new_threads = $4,
			show_names = $5, media = $6, originals = $7, thread_id = $8,
			thread_topics=$9, room_topics=$10, now_watching=$11
			FROM (SELECT board, thread_id, thread_topics, room_topics FROM telegram_bridges WHERE board = $1 FOR UPDATE) old
			WHERE b.board = old.board AND (NOT ($9 OR $10) OR (b.chat_id IS NOT NULL AND b.topic_id=0))
			RETURNING old.thread_id, old.thread_topics, old.room_topics`,
			slug, o.ToChat, o.ToBoard, o.NewThreads, o.ShowNames, o.Media, o.Originals, o.ThreadID,
			o.ThreadTopics, o.RoomTopics, o.NowWatching && o.RoomTopics)
		if errors.Is(err, board.ErrNotFound) && (o.ThreadTopics || o.RoomTopics) {
			return pageChange{}, board.Invalid("Link the bot to the General topic of the Telegram group.")
		}
		if isUnique(err) {
			return pageChange{}, board.Invalid("Rooms are already linked to another group.")
		}
		if err == nil {
			_, err = tx.Exec(ctx, `UPDATE telegram_topics x SET enabled=false FROM threads t
				WHERE x.thread_id=t.id AND x.board=$1 AND x.enabled
				AND NOT CASE WHEN t.board='`+board.RoomsSlug+`' THEN $2::boolean ELSE $3::boolean END`, slug, o.RoomTopics, o.ThreadTopics)
		}
		if err != nil {
			return pageChange{}, err
		}
		thread, changed, err := chatThread(ctx, tx, slug)
		if err != nil {
			return pageChange{}, err
		}
		change := bridgePages{old.ThreadID, old.ThreadTopics != o.ThreadTopics, old.RoomTopics != o.RoomTopics}.change(slug)
		change.threadIDs = append(append(change.threadIDs, changed...), thread)
		return change, logAction(ctx, tx, by, "Bridge settings", &slug, &thread, fmt.Sprintf("to chat: %s, to board: %s, threads from chat: %s, names: %s, files: %s, originals: %s, thread topics: %s, room topics: %s, Now watching: %s",
			o.ToChat, yesNo(o.ToBoard), yesNo(o.NewThreads), yesNo(o.ShowNames), o.Media, yesNo(o.Originals), yesNo(o.ThreadTopics), yesNo(o.RoomTopics), yesNo(o.RoomTopics && o.NowWatching)))
	}, func() {})
}

// Unlink disconnects the chat and drops what was still queued for it.
func (s *Store) Unlink(ctx context.Context, by *board.Staff, slug string) error {
	return s.publishTx(ctx, func(tx pgx.Tx) (pageChange, error) {
		change, err := unlink(ctx, tx, slug)
		if err != nil {
			return change, err
		}
		return change, logAction(ctx, tx, by, "Telegram unlinked", &slug, nil, "")
	}, func() {})
}

func unlink(ctx context.Context, tx pgx.Tx, slug string) (pageChange, error) {
	if _, err := tx.Exec(ctx, `UPDATE telegram_topics SET enabled=false WHERE board=$1 AND enabled`, slug); err != nil {
		return pageChange{}, err
	}
	old, missing := one[bridgePages](ctx, tx, `DELETE FROM telegram_bridges WHERE board = $1 RETURNING thread_id, thread_topics, room_topics`, slug)
	if missing != nil && !errors.Is(missing, board.ErrNotFound) {
		return pageChange{}, missing
	}
	if _, err := tx.Exec(ctx, `DELETE FROM telegram_outbox WHERE board = $1 AND delete_message IS NULL AND topic_action IS DISTINCT FROM 'close'`, slug); err != nil {
		return pageChange{}, err
	}
	return old.change(slug), missing
}

// MoveChat follows a group that became a supergroup and got a new id.
func (s *Store) MoveChat(ctx context.Context, from, to int64) error {
	return s.runTx(ctx, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `UPDATE telegram_bridges SET chat_id = $2 WHERE chat_id = $1`, from, to); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE telegram_topics SET chat_id=$2 WHERE chat_id=$1`, from, to); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE telegram_inbox SET chat_id = $2 WHERE chat_id = $1`, from, to); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `UPDATE telegram_outbox SET chat_id = $2 WHERE chat_id = $1 AND delete_message IS NULL`, from, to)
		return err
	})
}

// Update is a raw Telegram update waiting in the inbox.
type Update struct {
	UpdateID int64
	ChatID   int64
	Album    string
	Payload  json.RawMessage
	Attempts int
}

// SaveUpdates stores a batch. Updates that are already waiting stay as they are.
func (s *Store) SaveUpdates(ctx context.Context, updates []Update) error {
	return s.runTx(ctx, func(tx pgx.Tx) error {
		var batch pgx.Batch
		for _, u := range updates {
			batch.Queue(`INSERT INTO telegram_inbox (update_id, chat_id, album, payload) VALUES ($1, $2, $3, $4)
				ON CONFLICT DO NOTHING`, u.UpdateID, u.ChatID, u.Album, u.Payload)
		}
		return tx.SendBatch(ctx, &batch).Close()
	})
}

// DueUpdates returns the oldest update of each chat, with its whole album once new parts stop arriving.
func (s *Store) DueUpdates(ctx context.Context) ([][]Update, error) {
	updates, err := list[Update](ctx, s.pool, `WITH heads AS (
		SELECT DISTINCT ON (chat_id) chat_id, update_id, album, next_at
		FROM telegram_inbox WHERE failed_at IS NULL ORDER BY chat_id, update_id
	)
	SELECT i.update_id, i.chat_id, i.album, i.payload, i.attempts
	FROM heads h JOIN telegram_inbox i ON i.chat_id=h.chat_id AND i.album=h.album
	WHERE h.next_at <= now() AND i.failed_at IS NULL
		AND (h.album <> '' OR i.update_id=h.update_id)
		AND (h.album = '' OR NOT EXISTS (
			SELECT FROM telegram_inbox recent WHERE recent.chat_id=h.chat_id AND recent.album=h.album
				AND recent.received_at > now() - $1::interval))
	ORDER BY h.update_id, i.update_id`, albumSettle)
	if err != nil {
		return nil, err
	}
	var groups [][]Update
	for len(updates) > 0 {
		n := 1
		for n < len(updates) && updates[n].ChatID == updates[0].ChatID {
			n++
		}
		groups = append(groups, updates[:n:n])
		updates = updates[n:]
	}
	return groups, nil
}

// DropUpdates removes updates that need no post.
func (s *Store) DropUpdates(ctx context.Context, ids []int64) error {
	_, err := s.pool.Exec(ctx, `DELETE FROM telegram_inbox WHERE update_id = ANY($1)`, ids)
	return err
}

// Delay says when to try again. Free tries do not count as attempts. With GiveUp the row waits for an admin.
type Delay struct {
	Cause  string
	For    time.Duration
	Free   bool
	GiveUp bool
}

const postpone = ` SET attempts = attempts + CASE WHEN $4 THEN 0 ELSE 1 END, last_error = $2,
	next_at = now() + $3::interval, failed_at = CASE WHEN $5 THEN now() END WHERE `

func (s *Store) PostponeUpdates(ctx context.Context, ids []int64, d Delay) error {
	_, err := s.pool.Exec(ctx, `UPDATE telegram_inbox`+postpone+`update_id = ANY($1)`, ids, d.Cause, d.For, d.Free, d.GiveUp)
	return err
}

func recordTelegram(ctx context.Context, tx pgx.Tx, postID int64, n NewPost) error {
	o := n.Telegram
	_, err := tx.Exec(ctx, `INSERT INTO telegram_messages (chat_id, message_id, post_id, outgoing,topic_id)
		SELECT $1, unnest($2::bigint[]), $3, false,$4`, o.ChatID, o.MessageIDs, postID, o.TopicID)
	if isUnique(err) {
		return board.ErrDuplicate
	}
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `DELETE FROM telegram_inbox WHERE update_id = ANY($1)`, o.UpdateIDs)
	return err
}

// Nick is how a chat member signs on the board.
type Nick struct {
	Name     string
	Tripcode string
	Icon     string
}

// Nick returns board.ErrNotFound when the member has not chosen a nick or icon.
func (s *Store) Nick(ctx context.Context, actor []byte) (Nick, error) {
	return one[Nick](ctx, s.pool, `SELECT name, tripcode, icon FROM telegram_nicks WHERE actor = $1`, actor)
}

func (s *Store) SetNick(ctx context.Context, actor []byte, n Nick) error {
	_, err := s.pool.Exec(ctx, `INSERT INTO telegram_nicks (actor, name, tripcode) VALUES ($1, $2, $3)
		ON CONFLICT (actor) DO UPDATE SET name = excluded.name, tripcode = excluded.tripcode`, actor, n.Name, n.Tripcode)
	return err
}

func (s *Store) DropNick(ctx context.Context, actor []byte) error {
	_, err := s.pool.Exec(ctx, `UPDATE telegram_nicks SET name = '', tripcode = '' WHERE actor = $1`, actor)
	return err
}

func (s *Store) SetIcon(ctx context.Context, actor []byte, icon string) error {
	_, err := s.pool.Exec(ctx, `INSERT INTO telegram_nicks (actor, name, tripcode, icon) VALUES ($1, '', '', $2)
		ON CONFLICT (actor) DO UPDATE SET icon = excluded.icon`, actor, icon)
	return err
}

func (s *Store) PostByMessage(ctx context.Context, chatID, messageID int64) (board.Link, error) {
	return one[board.Link](ctx, s.pool, `SELECT p.id AS post_id, p.thread_id, t.board
		FROM telegram_messages m JOIN posts p ON p.id = m.post_id
		JOIN threads t ON t.id = p.thread_id
		WHERE m.chat_id = $1 AND m.message_id = $2`, chatID, messageID)
}

// ChatMessages finds which of the posts the chat has, with the first message of each.
func (s *Store) ChatMessages(ctx context.Context, chatID, topicID int64, posts []int64) (map[int64]int64, error) {
	rows, err := list[struct{ PostID, MessageID int64 }](ctx, s.pool, `SELECT post_id, min(message_id) AS message_id
		FROM telegram_messages WHERE chat_id = $1 AND post_id = ANY($2) AND topic_id=$3 GROUP BY post_id`, chatID, posts, topicID)
	out := make(map[int64]int64, len(rows))
	for _, r := range rows {
		out[r.PostID] = r.MessageID
	}
	return out, err
}

type TopicAction string

const (
	TopicClose  TopicAction = "close"
	TopicReopen TopicAction = "reopen"
)

// Delivery is a queued message for a chat: a post, deletion or reaction.
type Delivery struct {
	ID            int64
	TopicAction   TopicAction
	ChatID        int64
	TopicID       int64
	PostID        *int64
	Media         BridgeMedia
	Originals     bool
	DeleteMessage *int64
	Reaction      *string
	PartsSent     int
	SentKeys      []string
	Attempts      int
}

// DueDeliveries returns the oldest delivery of each chat, so messages keep their order.
func (s *Store) DueDeliveries(ctx context.Context) ([]Delivery, error) {
	return list[Delivery](ctx, s.pool, `SELECT id, coalesce(topic_action,'') AS topic_action, chat_id, topic_id, post_id, media, originals, delete_message, reaction, parts_sent, sent_keys, attempts FROM (
			SELECT DISTINCT ON (chat_id) * FROM telegram_outbox WHERE failed_at IS NULL ORDER BY chat_id, id
		) head WHERE next_at <= now() ORDER BY id`)
}

// PartSent records delivered message IDs for retry, or queues copy removal if the post was deleted.
func (s *Store) PartSent(ctx context.Context, d Delivery, messages []int64) (gone bool, err error) {
	err = s.runTx(ctx, func(tx pgx.Tx) error {
		// A duplicate acknowledgement also inserts zero rows, even if the post still exists.
		gone, err = value[bool](ctx, tx, `WITH post AS (
 SELECT id FROM posts WHERE id = $3 FOR KEY SHARE
 ), recorded AS (
 INSERT INTO telegram_messages (chat_id, message_id, post_id, outgoing,topic_id)
 SELECT $1, message, post.id, true,$4 FROM post, unnest($2::bigint[]) message
 ON CONFLICT DO NOTHING
 ) SELECT NOT EXISTS (SELECT FROM post)`, d.ChatID, messages, d.PostID, d.TopicID)
		if err != nil {
			return err
		}
		if gone {
			_, err = tx.Exec(ctx, `INSERT INTO telegram_outbox (board, chat_id, topic_id, delete_message)
				SELECT board, $1, 0, unnest($2::bigint[]) FROM (SELECT board FROM telegram_bridges WHERE chat_id = $1 LIMIT 1) bridge`, d.ChatID, messages)
			return err
		}
		_, err = tx.Exec(ctx, `UPDATE telegram_outbox SET parts_sent = parts_sent + 1, sent_keys = coalesce($2, sent_keys), attempts = 0 WHERE id = $1`, d.ID, d.SentKeys)
		return err
	})
	return gone, err
}

func (s *Store) FinishDelivery(ctx context.Context, id int64) error {
	_, err := s.pool.Exec(ctx, `DELETE FROM telegram_outbox WHERE id = $1`, id)
	return err
}

func (s *Store) PostponeDelivery(ctx context.Context, id int64, d Delay) error {
	_, err := s.pool.Exec(ctx, `UPDATE telegram_outbox`+postpone+`id = $1`, id, d.Cause, d.For, d.Free, d.GiveUp)
	return err
}

// QueueState shows an admin what has not crossed the bridge yet.
type QueueState struct {
	Waiting   int
	Failed    int
	LastError string
}

func (s *Store) TelegramQueue(ctx context.Context) (QueueState, error) {
	return one[QueueState](ctx, s.pool, `WITH q AS (
			SELECT failed_at, last_error, next_at FROM telegram_inbox
			UNION ALL SELECT failed_at, last_error, next_at FROM telegram_outbox)
		SELECT count(*) FILTER (WHERE failed_at IS NULL) AS waiting, count(failed_at) AS failed,
			coalesce((SELECT last_error FROM q WHERE last_error <> '' ORDER BY next_at DESC LIMIT 1), '') AS last_error FROM q`)
}

// RetryFailed puts everything that was given up back into the queues.
func (s *Store) RetryFailed(ctx context.Context) error {
	return s.runTx(ctx, func(tx pgx.Tx) error {
		for _, table := range []string{"telegram_inbox", "telegram_outbox"} {
			_, err := tx.Exec(ctx, `UPDATE `+table+` SET failed_at = NULL, attempts = 0, next_at = now() WHERE failed_at IS NOT NULL`)
			if err != nil {
				return err
			}
		}
		return nil
	})
}

// ReactionTarget picks the first message of an album or multipart post.
func (s *Store) ReactionTarget(ctx context.Context, d Delivery) (int64, error) {
	if settings := s.Settings(); !settings.Reactions || !settings.ChatReactions {
		return 0, nil
	}
	return value[int64](ctx, s.pool, `SELECT coalesce((SELECT CASE WHEN m.bot_reaction <> o.reaction THEN m.message_id END
		FROM telegram_outbox o JOIN telegram_messages m ON m.post_id=o.post_id AND m.chat_id=o.chat_id AND m.topic_id=o.topic_id
		JOIN telegram_bridges b ON b.board=o.board AND b.chat_id=o.chat_id AND b.to_chat <> 'none'
		WHERE o.id=$1 ORDER BY m.message_id LIMIT 1),0)`, d.ID)
}

func (s *Store) RecordBotReaction(ctx context.Context, chatID, messageID int64, emoji string) error {
	_, err := s.pool.Exec(ctx, `UPDATE telegram_messages SET bot_reaction=$3 WHERE chat_id=$1 AND message_id=$2`, chatID, messageID, emoji)
	return err
}
