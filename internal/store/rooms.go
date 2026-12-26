package store

import (
	"bytes"
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/rawizhere/kpmchan/internal/board"
)

const (
	roomsPerPerson = 1

	roomFull       = board.Invalid("В очереди уже три ваших видео. Дождитесь, пока одно сыграет.")
	roomRepeat     = board.Invalid("Это видео уже в очереди или играло меньше часа назад.")
	roomTooLong    = board.Invalid("Видео длиннее, чем разрешено в этой комнате.")
	roomHostOnly   = board.Invalid("В этой комнате видео ставит только ведущий.")
	roomTaken      = board.Invalid("У вас уже есть комната. Новую можно открыть, когда старая закроется.")
	roomVideoEnded = board.Invalid("Это видео уже не играет.")
	roomOwnVideo   = board.Invalid("За своё видео голосовать нельзя.")
	roomNotWatched = board.Invalid("Голосовать могут только те, у кого открыта комната.")
	roomNoHost     = board.Invalid("Пароль не подходит к этой комнате.")

	playedState  = "played"
	skippedState = "skipped"
	removedState = "removed"
)

type NewRoom struct {
	HostOnly   bool
	MaxSeconds int
}

type RoomActor struct {
	Actor  []byte
	Poster []byte
	Staff  *board.Staff
}

func (a RoomActor) hosts(host []byte) bool { return host != nil && bytes.Equal(a.Poster, host) }

func (a RoomActor) moderates() bool { return a.Staff.RoleOn(board.RoomsSlug) >= board.Moderator }

func (s *Store) roomQuery() string {
	return `SELECT r.id, ` + s.visibleText("t.subject") + ` AS name, t.sticky AS shared, r.host_poster, r.host_only, r.max_seconds,
		r.paused_at IS NOT NULL AS paused, r.idle, r.active_at,
		` + s.visibleText("op.author") + ` AS host, op.tripcode AS host_trip,
		(SELECT count(*) FROM room_videos q WHERE q.room_id = r.id AND q.state = 'queued' AND (NOT q.requires_post OR q.post_id IS NOT NULL)) AS queued,
		coalesce(v.id, 0) AS playing_id, coalesce(v.video, '') AS video, coalesce(v.title, '') AS title, coalesce(v.seconds, 0) AS seconds,
		coalesce(extract(epoch FROM coalesce(r.paused_at, now()) - v.plays_from), 0)::float8 AS elapsed,
		coalesce(` + s.visibleText("v.author") + `, '') AS author, coalesce(v.tripcode, '') AS tripcode, coalesce(v.ups, 0) AS ups,
		(SELECT count(*) FROM room_votes o WHERE o.video_id = v.id AND o.kind = 'skip') AS skips,
		coalesce(extract(epoch FROM v.plays_from), 0)::float8 AS plays_from,
		v.id IS NOT NULL AND v.requires_post AND v.post_id IS NULL AS gone
		FROM rooms r JOIN threads t ON t.id = r.id JOIN posts op ON op.id = r.id
		LEFT JOIN room_videos v ON v.room_id = r.id AND v.state = 'playing'
		WHERE t.archived_at IS NULL`
}

const roomQueue = `SELECT q.id, q.video, q.title, q.seconds, q.author, q.tripcode, q.mine, q.prev_id, q.next_id FROM (
		SELECT v.*, coalesce(v.poster = $2, false) AS mine,
			row_number() OVER (PARTITION BY v.actor ORDER BY v.position, v.id) AS turn,
			lag(v.id, 1, 0) OVER owner AS prev_id, lead(v.id, 1, 0) OVER owner AS next_id,
			(SELECT max(l.plays_from) FROM room_videos l
				WHERE l.room_id = v.room_id AND l.actor = v.actor) AS last
		FROM room_videos v WHERE v.room_id = $1 AND v.state = 'queued' AND (NOT v.requires_post OR v.post_id IS NOT NULL)
		WINDOW owner AS (PARTITION BY v.actor, v.poster ORDER BY v.position, v.id)) q
	ORDER BY q.turn, q.last NULLS FIRST, q.position, q.id`

func (s *Store) Rooms(ctx context.Context) ([]board.Room, error) {
	return list[board.Room](ctx, s.pool, s.roomQuery()+` ORDER BY r.id DESC`)
}

func (s *Store) RoomView(ctx context.Context, id int64, by RoomActor) (board.RoomView, error) {
	var v board.RoomView
	var err error
	if v.Room, err = one[board.Room](ctx, s.pool, s.roomQuery()+` AND r.id = $1`, id); err != nil {
		return v, err
	}
	if v.Queue, err = list[board.QueuedVideo](ctx, s.pool, roomQueue, id, by.Poster); err != nil {
		return v, err
	}
	own, err := one[struct {
		Mine, Upped, Voted bool
	}](ctx, s.pool, `SELECT EXISTS (SELECT FROM room_videos v WHERE v.id = $1 AND v.poster = $3) AS mine,
		EXISTS (SELECT FROM room_votes WHERE video_id = $1 AND kind = 'up' AND actor = $2) AS upped,
		EXISTS (SELECT FROM room_votes WHERE video_id = $1 AND kind = 'skip' AND actor = $2) AS voted`, v.PlayingID, by.Actor, by.Poster)
	if err != nil {
		return v, err
	}
	v.IsHost = by.hosts(v.HostPoster)
	v.Manages = v.IsHost || by.moderates()
	v.CanSkip = own.Mine || v.Manages
	v.Upped, v.Voted = own.Upped, own.Voted
	return v, nil
}

func openRooms(ctx context.Context, tx pgx.Tx) error {
	b := board.RoomsBoard
	_, err := tx.Exec(ctx, `INSERT INTO boards (`+boardColumns+`)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12) ON CONFLICT DO NOTHING`, boardValues(b)...)
	if err != nil {
		return err
	}
	exists, err := value[bool](ctx, tx, `SELECT EXISTS (SELECT FROM threads WHERE board = $1 AND sticky AND archived_at IS NULL)`, b.Slug)
	if err != nil || exists {
		return err
	}
	id, err := value[int64](ctx, tx, `SELECT nextval('post_number')`)
	if err != nil {
		return err
	}
	if err := insertPost(ctx, tx, b, id, NewPost{Subject: board.SharedRoomName, Body: board.SharedRoomText, Sticky: true}, false); err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `INSERT INTO rooms (id, max_seconds) VALUES ($1, $2)`, id, board.SharedRoomSeconds)
	return err
}

func createRoom(ctx context.Context, tx pgx.Tx, id int64, n NewPost) error {
	open, err := value[int](ctx, tx, `SELECT count(*) FROM rooms r JOIN threads t ON t.id = r.id JOIN posts p ON p.id = r.id
		WHERE t.archived_at IS NULL AND r.id <> $1 AND (p.actor = $2 OR r.host_poster = $3)`, id, n.Actor, n.Poster)
	if err != nil {
		return err
	}
	if open >= roomsPerPerson && n.Staff.RoleOn(board.RoomsSlug) < board.Moderator {
		return roomTaken
	}
	_, err = tx.Exec(ctx, `INSERT INTO rooms (id, host_poster, host_only, max_seconds) VALUES ($1, $2, $3, $4)`,
		id, n.Poster, n.Room.HostOnly, n.Room.MaxSeconds)
	return err
}

func lockRoom(ctx context.Context, tx pgx.Tx, id int64) (roomState, error) {
	return one[roomState](ctx, tx, `SELECT r.host_poster, r.host_only, r.max_seconds,
		coalesce((SELECT id FROM room_videos WHERE room_id = r.id AND state = 'playing'), 0) AS playing_id
		FROM rooms r JOIN threads t ON t.id = r.id WHERE r.id = $1 AND t.archived_at IS NULL FOR UPDATE OF r`, id)
}

type roomState struct {
	HostPoster []byte
	HostOnly   bool
	MaxSeconds int
	PlayingID  int64
}

func (s *Store) AddVideo(ctx context.Context, n NewPost) error {
	return s.tx(ctx, func(tx pgx.Tx) error {
		if _, err := s.admitForm(ctx, tx, n); err != nil {
			return err
		}
		return enqueueVideo(ctx, tx, n.ThreadID, nil, n)
	})
}

func enqueueVideo(ctx context.Context, tx pgx.Tx, roomID int64, postID *int64, n NewPost) error {
	r, err := lockRoom(ctx, tx, roomID)
	if err != nil {
		return err
	}
	by := RoomActor{n.Actor, n.Poster, n.Staff}
	if r.HostOnly && !by.hosts(r.HostPoster) && !by.moderates() {
		return roomHostOnly
	}
	if n.Video.Seconds > r.MaxSeconds {
		return roomTooLong
	}
	queue, err := one[struct {
		Mine   int
		Repeat bool
	}](ctx, tx, `SELECT (SELECT count(*) FROM room_videos v
			WHERE v.room_id = $1 AND v.state = 'queued' AND (NOT v.requires_post OR v.post_id IS NOT NULL) AND v.actor = $2) AS mine,
		EXISTS (SELECT FROM room_videos WHERE room_id = $1 AND video = $3
			AND ((state IN ('queued', 'playing') AND (NOT requires_post OR post_id IS NOT NULL))
				OR (state = 'played' AND plays_from > now() - interval '1 hour'))) AS repeat`,
		roomID, n.Actor, n.Video.Video)
	switch {
	case err != nil:
		return err
	case queue.Mine >= board.RoomQueueLimit:
		return roomFull
	case queue.Repeat:
		return roomRepeat
	}
	_, err = tx.Exec(ctx, `WITH slot AS (SELECT nextval(pg_get_serial_sequence('room_videos', 'id')) AS id)
		INSERT INTO room_videos (id, position, room_id, post_id, video, title, seconds, author, tripcode, actor, poster, requires_post)
		OVERRIDING SYSTEM VALUE SELECT id, id, $1, $2, $3, $4, $5, $6, $7, $8, $9, $2::bigint IS NOT NULL FROM slot`,
		roomID, postID, n.Video.Video, n.Video.Title, n.Video.Seconds, n.Author, n.Tripcode, n.Actor, n.Poster)
	if err != nil || r.PlayingID != 0 {
		return err
	}
	return playNext(ctx, tx, roomID)
}

func playNext(ctx context.Context, tx pgx.Tx, roomID int64) error {
	next, err := list[board.QueuedVideo](ctx, tx, roomQueue+` LIMIT 1`, roomID, nil)
	if err != nil {
		return err
	}
	if len(next) > 0 {
		if _, err := tx.Exec(ctx, `UPDATE room_videos SET state = 'playing', plays_from = now() WHERE id = $1`, next[0].ID); err != nil {
			return err
		}
	}
	_, err = tx.Exec(ctx, `UPDATE rooms SET paused_at = CASE WHEN idle THEN now() END WHERE id = $1`, roomID)
	return err
}

func finishVideo(ctx context.Context, tx pgx.Tx, roomID, videoID int64, state string) error {
	if _, err := tx.Exec(ctx, `UPDATE room_videos SET state = $2 WHERE id = $1`, videoID, state); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `DELETE FROM room_votes WHERE video_id = $1`, videoID); err != nil {
		return err
	}
	return playNext(ctx, tx, roomID)
}

func (s *Store) EndVideo(ctx context.Context, r board.Room) error {
	state := playedState
	if r.Gone {
		state = removedState
	}
	return s.runTx(ctx, func(tx pgx.Tx) error {
		now, err := lockRoom(ctx, tx, r.ID)
		if err != nil || now.PlayingID != r.PlayingID {
			return err
		}
		return finishVideo(ctx, tx, r.ID, r.PlayingID, state)
	})
}

func (s *Store) MoveVideo(ctx context.Context, roomID, videoID int64, by RoomActor, dir string) error {
	return s.tx(ctx, func(tx pgx.Tx) error {
		r, err := lockRoom(ctx, tx, roomID)
		if err != nil {
			return err
		}
		v, err := one[board.QueuedVideo](ctx, tx, `SELECT * FROM (`+roomQueue+`) queue WHERE id = $3`, roomID, by.Poster, videoID)
		if err != nil {
			return err
		}
		if !v.Mine && !by.hosts(r.HostPoster) && !by.moderates() {
			return board.ErrForbidden
		}
		var other int64
		switch dir {
		case "up":
			other = v.PrevID
		case "down":
			other = v.NextID
		}
		if other == 0 {
			return board.Invalid("Видео нельзя переместить в эту сторону.")
		}
		_, err = tx.Exec(ctx, `UPDATE room_videos v SET position = other.position FROM room_videos other
			WHERE v.id IN ($1, $2) AND other.id IN ($1, $2) AND v.id <> other.id`, videoID, other)
		return err
	})
}

func (s *Store) SkipVideo(ctx context.Context, roomID, videoID int64, by RoomActor, audience board.Audience) error {
	return s.runTx(ctx, func(tx pgx.Tx) error {
		r, err := lockRoom(ctx, tx, roomID)
		if err != nil {
			return err
		}
		v, err := one[struct {
			State string
			Title string
			Mine  bool
		}](ctx, tx, `SELECT v.state, v.title, coalesce(v.poster = $3, false) AS mine
			FROM room_videos v WHERE v.id = $1 AND v.room_id = $2`, videoID, roomID, by.Poster)
		if err != nil {
			return err
		}
		owner := v.Mine || by.hosts(r.HostPoster)
		allowed := owner || by.moderates()
		if allowed && !owner {
			slug := board.RoomsSlug
			if err := logAction(ctx, tx, by.Staff, "Пропуск видео", &slug, &roomID, v.Title); err != nil {
				return err
			}
		}
		switch {
		case v.State == "queued" && allowed:
			_, err = tx.Exec(ctx, `UPDATE room_videos SET state = $2 WHERE id = $1`, videoID, removedState)
			return err
		case v.State == "queued":
			return board.ErrForbidden
		case r.PlayingID != videoID:
			return roomVideoEnded
		case allowed:
			return finishVideo(ctx, tx, roomID, videoID, skippedState)
		case !audience.Watching:
			return roomNotWatched
		}
		if _, err = tx.Exec(ctx, `INSERT INTO room_votes (video_id, kind, actor) VALUES ($1, 'skip', $2) ON CONFLICT DO NOTHING`, videoID, by.Actor); err != nil {
			return err
		}
		votes, err := value[int](ctx, tx, `SELECT count(*) FROM room_votes WHERE video_id = $1 AND kind = 'skip'`, videoID)
		if err != nil || votes < audience.SkipsNeeded() {
			return err
		}
		return finishVideo(ctx, tx, roomID, videoID, skippedState)
	})
}

func (s *Store) UpVideo(ctx context.Context, roomID, videoID int64, by RoomActor) error {
	return s.runTx(ctx, func(tx pgx.Tx) error {
		r, err := lockRoom(ctx, tx, roomID)
		if err != nil {
			return err
		}
		if r.PlayingID != videoID {
			return roomVideoEnded
		}
		own, err := value[bool](ctx, tx, `SELECT EXISTS (SELECT FROM room_videos v
			WHERE v.id = $1 AND (v.actor = $2 OR v.poster = $3))`, videoID, by.Actor, by.Poster)
		if err != nil {
			return err
		}
		if own {
			return roomOwnVideo
		}
		change := 1
		tag, err := tx.Exec(ctx, `INSERT INTO room_votes (video_id, kind, actor) VALUES ($1, 'up', $2) ON CONFLICT DO NOTHING`, videoID, by.Actor)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			change = -1
			if _, err := tx.Exec(ctx, `DELETE FROM room_votes WHERE video_id = $1 AND kind = 'up' AND actor = $2`, videoID, by.Actor); err != nil {
				return err
			}
		}
		_, err = tx.Exec(ctx, `UPDATE room_videos SET ups = ups + $2 WHERE id = $1`, videoID, change)
		return err
	})
}

func (s *Store) ControlRoom(ctx context.Context, roomID int64, by RoomActor, action string, seconds int) error {
	return s.runTx(ctx, func(tx pgx.Tx) error {
		r, err := lockRoom(ctx, tx, roomID)
		if err != nil {
			return err
		}
		if !by.hosts(r.HostPoster) {
			return board.ErrForbidden
		}
		if r.PlayingID == 0 {
			return roomVideoEnded
		}
		switch action {
		case "pause":
			_, err = tx.Exec(ctx, `UPDATE rooms SET paused_at = coalesce(paused_at, now()), idle = false WHERE id = $1`, roomID)
			return err
		case "resume":
			return resumeRoom(ctx, tx, roomID)
		case "seek":
			_, err = tx.Exec(ctx, `UPDATE room_videos v SET plays_from = coalesce(r.paused_at, now()) - make_interval(secs => greatest(0, least($2, v.seconds)))
				FROM rooms r WHERE r.id = v.room_id AND v.id = $1`, r.PlayingID, seconds)
			return err
		case "back", "forward":
			step := 15
			if action == "back" {
				step = -step
			}
			_, err = tx.Exec(ctx, `UPDATE room_videos v SET plays_from = least(v.plays_from - make_interval(secs => $2), coalesce(r.paused_at, now()))
				FROM rooms r WHERE r.id = v.room_id AND v.id = $1`, r.PlayingID, step)
			return err
		}
		return board.ErrNotFound
	})
}

func resumeRoom(ctx context.Context, tx pgx.Tx, roomID int64) error {
	_, err := tx.Exec(ctx, `UPDATE room_videos v SET plays_from = v.plays_from + (now() - r.paused_at)
		FROM rooms r WHERE r.id = v.room_id AND r.id = $1 AND v.state = 'playing' AND r.paused_at IS NOT NULL`, roomID)
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `UPDATE rooms SET paused_at = NULL, idle = false WHERE id = $1`, roomID)
	return err
}

func (s *Store) RestRoom(ctx context.Context, id int64) error {
	_, err := s.pool.Exec(ctx, `UPDATE rooms SET paused_at = now(), idle = true WHERE id = $1 AND paused_at IS NULL`, id)
	return err
}

func (s *Store) WakeRoom(ctx context.Context, id int64) error {
	return s.runTx(ctx, func(tx pgx.Tx) error {
		idle, err := value[bool](ctx, tx, `SELECT idle FROM rooms WHERE id = $1 FOR UPDATE`, id)
		if err != nil || !idle {
			return err
		}
		return resumeRoom(ctx, tx, id)
	})
}

func (s *Store) TouchRooms(ctx context.Context, ids []int64) error {
	_, err := s.pool.Exec(ctx, `UPDATE rooms SET active_at = now() WHERE id = ANY($1)`, ids)
	return err
}

func (s *Store) ClaimRoom(ctx context.Context, id int64, tripcode string, poster []byte) error {
	tag, err := s.pool.Exec(ctx, `UPDATE rooms r SET host_poster = $3 FROM posts p, threads t
		WHERE r.id = $1 AND p.id = r.id AND t.id = r.id AND t.archived_at IS NULL AND $2 <> '' AND p.tripcode = $2`, id, tripcode, poster)
	if err == nil && tag.RowsAffected() == 0 {
		return roomNoHost
	}
	return err
}
