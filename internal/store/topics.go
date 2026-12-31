package store

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/rawizhere/pabochan/internal/board"
)

const topicHost = `b.chat_id IS NOT NULL AND b.thread_id IS DISTINCT FROM t.id
 AND ((b.board=t.board AND b.thread_topics) OR (t.board='` + board.RoomsSlug + `' AND b.room_topics))`

func (o BridgeOptions) AllowsTopic(slug string) bool {
	if slug == board.RoomsSlug {
		return o.RoomTopics
	}
	return o.ThreadTopics
}

type Topic struct {
	ThreadID, ChatID, TopicID int64
	Board, Subject            string
	Enabled, Broken, Closed   bool
}

func (s *Store) Topics(ctx context.Context, slug string) ([]Topic, error) {
	return list[Topic](ctx, s.pool, `SELECT t.id AS thread_id,x.chat_id,x.topic_id,t.board,`+s.visibleText("t.subject")+` AS subject,
		x.enabled,x.broken,t.locked OR t.archived_at IS NOT NULL AS closed
		FROM telegram_topics x JOIN threads t ON t.id=x.thread_id JOIN telegram_bridges b ON b.board=x.board AND b.chat_id=x.chat_id WHERE x.board=$1 AND b.thread_id IS DISTINCT FROM t.id ORDER BY t.id DESC`, slug)
}

func (s *Store) Topic(ctx context.Context, id int64) (Topic, error) {
	return one[Topic](ctx, s.pool, `SELECT t.id AS thread_id,b.chat_id,coalesce(x.topic_id,0) AS topic_id,t.board,
		`+s.visibleText("t.subject")+` AS subject,coalesce(x.enabled,false) AS enabled,coalesce(x.broken,false) AS broken,
		t.locked OR t.archived_at IS NOT NULL AS closed
		FROM threads t JOIN telegram_bridges b ON `+topicHost+`
		LEFT JOIN telegram_topics x ON x.thread_id=t.id AND x.chat_id=b.chat_id
		WHERE t.id=$1`, id)
}

func (s *Store) SetTopic(ctx context.Context, by *board.Staff, topic Topic, enabled bool) error {
	if by.RoleOn(topic.Board) < board.Moderator {
		return board.ErrForbidden
	}
	return s.threadsTx(ctx, func(tx pgx.Tx) ([]int64, error) {
		slug, err := value[string](ctx, tx, `SELECT b.board FROM threads t JOIN telegram_bridges b ON `+topicHost+`
			WHERE t.id=$1 AND t.board=$2 AND b.chat_id=$3
			AND (NOT $4 OR (NOT t.locked AND t.archived_at IS NULL)) FOR UPDATE OF t,b`, topic.ThreadID, topic.Board, topic.ChatID, enabled)
		if err != nil {
			return nil, err
		}
		created, err := value[bool](ctx, tx, `SELECT NOT EXISTS(SELECT FROM telegram_topics WHERE thread_id=$1 AND topic_id=$2 AND chat_id=$3)`, topic.ThreadID, topic.TopicID, topic.ChatID)
		if err != nil {
			return nil, err
		}
		if created && !enabled {
			return nil, board.ErrNotFound
		}
		_, err = tx.Exec(ctx, `INSERT INTO telegram_topics(thread_id,board,chat_id,topic_id,enabled)
			VALUES($1,$2,$3,$4,$5)
			ON CONFLICT(thread_id) DO UPDATE SET enabled=excluded.enabled,
			broken=telegram_topics.broken AND telegram_topics.topic_id=excluded.topic_id AND telegram_topics.chat_id=excluded.chat_id,
			board=excluded.board,chat_id=excluded.chat_id,
			topic_id=excluded.topic_id,
			widget_message=CASE WHEN telegram_topics.topic_id=excluded.topic_id AND telegram_topics.chat_id=excluded.chat_id THEN telegram_topics.widget_message END,
			widget_pinned=telegram_topics.widget_pinned AND telegram_topics.topic_id=excluded.topic_id AND telegram_topics.chat_id=excluded.chat_id`, topic.ThreadID, slug, topic.ChatID, topic.TopicID, enabled)
		if err != nil {
			return nil, err
		}
		if created {
			_, err = tx.Exec(ctx, `INSERT INTO telegram_outbox(board,chat_id,topic_id,post_id,media,originals)
				SELECT board,chat_id,topic_id,thread_id,media,originals FROM telegram_routes WHERE thread_id=$1 AND dedicated AND to_chat<>'none'`, topic.ThreadID)
			if err != nil {
				return nil, err
			}
		}
		return []int64{topic.ThreadID}, logAction(ctx, tx, by, "Telegram topic", &topic.Board, &topic.ThreadID, yesNo(enabled))
	})
}

func (s *Store) TopicBridge(ctx context.Context, chatID, topicID int64) (Bridge, error) {
	route, err := one[struct {
		Bridge
		Destination string
		Target      int64
	}](ctx, s.pool, `SELECT `+bridgeColumns+`,t.board AS destination,t.id AS target
		FROM telegram_routes x JOIN threads t ON t.id=x.thread_id JOIN telegram_bridges b ON b.board=x.board
		WHERE x.chat_id=$1 AND x.topic_id=$2 AND x.dedicated`, chatID, topicID)
	route.Board, route.DedicatedThreadID, route.TopicID = route.Destination, route.Target, topicID
	return route.Bridge, err
}

func (s *Store) BreakTopic(ctx context.Context, d Delivery) (bool, error) {
	var found bool
	err := s.txIfChanged(ctx, func(tx pgx.Tx) (bool, []int64, error) {
		ids, err := column[int64](ctx, tx, `WITH broken AS (
			UPDATE telegram_topics SET broken=true WHERE chat_id=$1 AND topic_id=$2 RETURNING thread_id
			) , discarded AS (DELETE FROM telegram_outbox WHERE chat_id=$1 AND topic_id=$2 AND delete_message IS NULL
			AND EXISTS (SELECT FROM broken)) SELECT thread_id FROM broken`, d.ChatID, d.TopicID)
		found = len(ids) > 0
		return found, ids, err
	})
	return found, err
}

// Widget is the pinned message about the shared room. Video is empty while nothing plays.
type Widget struct {
	RoomID, ChatID, TopicID, MessageID int64
	Pinned, Active                     bool
	Video, Title                       string
	Seconds, Queued                    int
	Viewers                            int `db:"-"`
}

// Widget also returns a message whose topic or option is off, so it does not keep showing an old video.
func (s *Store) Widget(ctx context.Context) (Widget, error) {
	return one[Widget](ctx, s.pool, `SELECT x.thread_id AS room_id,x.chat_id,x.topic_id,coalesce(x.widget_message,0) AS message_id,
		x.widget_pinned AS pinned,a.active,coalesce(v.video,'') AS video,coalesce(v.title,'') AS title,coalesce(v.seconds,0) AS seconds,
		CASE WHEN v.id IS NULL THEN 0 ELSE (SELECT count(*) FROM room_videos q WHERE q.room_id=r.id AND q.state='queued'
			AND (NOT q.requires_post OR q.post_id IS NOT NULL)) END AS queued
		FROM telegram_topics x JOIN telegram_bridges b ON b.board=x.board AND b.chat_id=x.chat_id
		JOIN threads t ON t.id=x.thread_id AND t.sticky JOIN rooms r ON r.id=t.id
		CROSS JOIN LATERAL (SELECT $1 AND x.enabled AND b.room_topics AND b.now_watching AND b.to_chat<>'none'
			AND NOT t.locked AND t.archived_at IS NULL AS active) a
		LEFT JOIN room_videos v ON v.room_id=r.id AND v.state='playing' AND r.paused_at IS NULL AND a.active
			AND (NOT v.requires_post OR v.post_id IS NOT NULL)
		WHERE NOT x.broken AND (a.active OR x.widget_message IS NOT NULL) ORDER BY a.active DESC,x.thread_id LIMIT 1`, s.Settings().Rooms)
}

func (s *Store) SaveWidget(ctx context.Context, w Widget) error {
	_, err := s.pool.Exec(ctx, `UPDATE telegram_topics SET widget_message=$4,widget_pinned=$5
		WHERE thread_id=$1 AND chat_id=$2 AND topic_id=$3`, w.RoomID, w.ChatID, w.TopicID, w.MessageID, w.Pinned)
	return err
}

func (s *Store) MatchDeliveryDestination(ctx context.Context, d Delivery, threadID int64) (threadOnly bool, err error) {
	return value[bool](ctx, s.pool, `SELECT dedicated OR coalesce(common,false) FROM telegram_destinations
		WHERE thread_id=$1 AND chat_id=$2 AND topic_id=$3 AND to_chat<>'none'`, threadID, d.ChatID, d.TopicID)
}

func toggleRoomTopics(ctx context.Context, tx pgx.Tx, enabled bool) error {
	_, err := tx.Exec(ctx, `WITH targets AS (
 SELECT x.board,x.chat_id,x.topic_id FROM telegram_routes x JOIN rooms r ON r.id=x.thread_id WHERE x.dedicated
 ), discarded AS (
 DELETE FROM telegram_outbox o USING targets t WHERE o.chat_id=t.chat_id AND o.topic_id=t.topic_id
 AND o.topic_action IS NOT NULL AND o.failed_at IS NOT NULL
 )
 INSERT INTO telegram_outbox(board,chat_id,topic_id,topic_action)
 SELECT board,chat_id,topic_id,CASE WHEN $1 THEN 'reopen' ELSE 'close' END FROM targets`, enabled)
	return err
}
