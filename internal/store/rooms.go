package store

import (
	"bytes"
	"context"
	"slices"

	"github.com/jackc/pgx/v5"

	"github.com/rawizhere/pabochan/internal/board"
)

const (
	roomFull         = board.Invalid("You have reached the queue limit. Wait until one of your videos starts.")
	roomRepeat       = board.Invalid("This video is already in the queue or played recently. The host limits repeats in this room.")
	roomTooLong      = board.Invalid("This video is longer than the room allows.")
	roomHostOnly     = board.Invalid("Only the host adds videos in this room.")
	roomPlaylistHost = board.Invalid("Only the room host can load playlists.")
	roomQueueFull    = board.Invalid("You already have the maximum number of videos in the queue.")
	roomPlaylistNone = board.Invalid("No videos from the playlist could be added to the queue.")
	roomVideoEnded   = board.Invalid("This video is no longer playing.")
	roomOwnVideo     = board.Invalid("You cannot vote for your own video.")
	roomNotWatched   = board.Invalid("Only people who have the room open can vote.")

	playedState  = "played"
	skippedState = "skipped"
	removedState = "removed"
)

type NewRoom struct {
	HostOnly      bool
	MaxSeconds    int
	RepeatSeconds int
}

type RoomActor struct {
	Actor  []byte
	Poster []byte
	Staff  *board.Staff
}

func (a RoomActor) hosts(host []byte) bool { return host != nil && bytes.Equal(a.Poster, host) }

func (a RoomActor) moderates() bool { return a.Staff.RoleOn(board.RoomsSlug) >= board.Moderator }

func (s *Store) roomQuery(archived bool) string {
	state := "IS NULL"
	if archived {
		state = "IS NOT NULL"
	}
	return `SELECT r.id, ` + s.visibleText("t.subject") + ` AS name, t.sticky AS shared, r.host_poster, r.host_only, r.max_seconds, r.repeat_seconds,
		r.paused_at IS NOT NULL AS paused, r.idle, r.active_at,
		` + s.visibleText("op.author") + ` AS host, op.tripcode AS host_trip,
		queue.queued, queue.newest_queued,
		coalesce(v.id, 0) AS playing_id, coalesce(v.video, '') AS video, coalesce(v.title, '') AS title, coalesce(v.seconds, 0) AS seconds,
		coalesce(extract(epoch FROM coalesce(r.paused_at, now()) - v.plays_from), 0)::float8 AS elapsed,
		coalesce(` + s.visibleText("v.author") + `, '') AS author, coalesce(v.tripcode, '') AS tripcode, coalesce(v.ups, 0) AS ups,
		(SELECT count(*) FROM room_votes o WHERE o.video_id = v.id AND o.kind = 'skip') AS skips,
		coalesce(extract(epoch FROM v.plays_from), 0)::float8 AS plays_from
		FROM rooms r JOIN threads t ON t.id = r.id JOIN posts op ON op.id = r.id
		CROSS JOIN LATERAL (
			SELECT count(*) AS queued, coalesce(max(q.id), 0) AS newest_queued FROM room_videos q
			WHERE q.room_id = r.id AND q.state = 'queued'
		) queue
		LEFT JOIN room_videos v ON v.room_id = r.id AND v.state = 'playing'
		WHERE t.archived_at ` + state
}

const roomQueue = `SELECT q.id, q.video, q.title, q.seconds, q.author, q.tripcode, q.mine, q.prev_id, q.next_id FROM (
		SELECT v.*, coalesce(v.poster = $2, false) AS mine,
			row_number() OVER (PARTITION BY v.actor, greatest(v.rank, 0) ORDER BY v.position, v.id) AS turn,
			lag(v.id, 1, 0) OVER owner AS prev_id, lead(v.id, 1, 0) OVER owner AS next_id,
			played.last
		FROM room_videos v
		LEFT JOIN (
			SELECT actor, max(plays_from) AS last FROM room_videos
			WHERE room_id = $1 AND plays_from IS NOT NULL GROUP BY actor
		) played ON played.actor = v.actor
		WHERE v.room_id = $1 AND v.state = 'queued'
		WINDOW owner AS (PARTITION BY v.actor, v.poster ORDER BY v.rank, v.position, v.id)) q
	ORDER BY q.rank, q.turn, q.last NULLS FIRST, q.position, q.id`

func (s *Store) Rooms(ctx context.Context) ([]board.Room, error) {
	return list[board.Room](ctx, s.pool, s.roomQuery(false)+` ORDER BY r.id DESC`)
}

func (s *Store) RoomView(ctx context.Context, id int64, by RoomActor, rows int) (board.RoomView, error) {
	var v board.RoomView
	var err error
	if v.Room, err = one[board.Room](ctx, s.pool, s.roomQuery(false)+` AND r.id = $1`, id); err != nil {
		return v, err
	}
	if v.Queue, err = list[board.QueuedVideo](ctx, s.pool, roomQueue+` LIMIT $3`, id, by.Poster, min(max(rows, board.RoomQueuePage), board.RoomQueueMaxRows)); err != nil {
		return v, err
	}
	own, err := one[struct {
		Mine, Upped, Voted bool
		OwnQueued          int
	}](ctx, s.pool, `SELECT EXISTS (SELECT FROM room_videos v WHERE v.id = $1 AND v.poster = $3) AS mine,
		EXISTS (SELECT FROM room_votes WHERE video_id = $1 AND kind = 'up' AND actor = $2) AS upped,
		EXISTS (SELECT FROM room_votes WHERE video_id = $1 AND kind = 'skip' AND actor = $2) AS voted,
		(SELECT count(*) FROM room_videos q WHERE q.room_id = $4 AND q.state = 'queued' AND q.poster = $3) AS own_queued`,
		v.PlayingID, by.Actor, by.Poster, id)
	if err != nil {
		return v, err
	}
	v.OwnQueued = own.OwnQueued
	v.IsHost = by.hosts(v.HostPoster)
	v.Manages = v.IsHost || by.moderates()
	v.CanSkip = own.Mine || v.Manages
	v.Upped, v.Voted = own.Upped, own.Voted
	return v, nil
}

func openRooms(ctx context.Context, tx pgx.Tx) error {
	b := board.RoomsBoard
	_, err := tx.Exec(ctx, `INSERT INTO boards (`+boardColumns+`)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11) ON CONFLICT DO NOTHING`, boardValues(b)...)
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
	if _, err := insertPost(ctx, tx, b, id, NewPost{Subject: board.SharedRoomName, Body: board.SharedRoomText, Sticky: true}, false); err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `INSERT INTO rooms (id, max_seconds) VALUES ($1, $2)`, id, board.SharedRoomSeconds)
	return err
}

func createRoom(ctx context.Context, tx pgx.Tx, id int64, n NewPost) error {
	_, err := tx.Exec(ctx, `INSERT INTO rooms (id, host_poster, host_only, max_seconds, repeat_seconds) VALUES ($1, $2, $3, $4, $5)`,
		id, n.Poster, n.Room.HostOnly, n.Room.MaxSeconds, n.Room.RepeatSeconds)
	return err
}

func lockRoom(ctx context.Context, tx pgx.Tx, id int64) (roomState, error) {
	return readRoom(ctx, tx, id, " FOR UPDATE OF r")
}

func readRoom(ctx context.Context, q querier, id int64, lock string) (roomState, error) {
	return one[roomState](ctx, q, `SELECT r.host_poster, r.host_only, r.max_seconds, r.repeat_seconds,
		coalesce((SELECT id FROM room_videos WHERE room_id = r.id AND state = 'playing'), 0) AS playing_id
		FROM rooms r JOIN threads t ON t.id = r.id WHERE r.id = $1 AND t.archived_at IS NULL`+lock, id)
}

type roomState struct {
	HostPoster    []byte
	HostOnly      bool
	MaxSeconds    int
	RepeatSeconds int
	PlayingID     int64
}

// CheckVideo refuses early what AddVideo and AddPlaylist would refuse without knowing the videos. Leave video empty for a playlist.
func (s *Store) CheckVideo(ctx context.Context, n NewPost, video string) error {
	if err := checkThread(ctx, s.pool, n, ""); err != nil {
		return err
	}
	r, err := readRoom(ctx, s.pool, n.ThreadID, "")
	if err != nil {
		return err
	}
	if _, err := s.queueSpace(ctx, s.pool, r, n.ThreadID, n, video == ""); err != nil || video == "" {
		return err
	}
	blocked, err := blockedRepeats(ctx, s.pool, r, n.ThreadID)
	if err == nil && blocked[video] {
		return roomRepeat
	}
	return err
}

func (s *Store) AddVideo(ctx context.Context, n NewPost) error {
	return s.runTx(ctx, func(tx pgx.Tx) error {
		if _, err := s.admitForm(ctx, tx, n); err != nil {
			return err
		}
		return s.enqueueVideo(ctx, tx, n.ThreadID, n)
	})
}

func (s *Store) AddPlaylist(ctx context.Context, n NewPost, videos []board.Video) (int, error) {
	var added int
	err := s.runTx(ctx, func(tx pgx.Tx) error {
		if _, err := s.admitForm(ctx, tx, n); err != nil {
			return err
		}
		var err error
		added, err = s.enqueueVideos(ctx, tx, n.ThreadID, n, videos, true)
		return err
	})
	return added, err
}

func (s *Store) ClearQueue(ctx context.Context, roomID int64, by RoomActor) error {
	return s.runTx(ctx, func(tx pgx.Tx) error {
		r, err := lockRoom(ctx, tx, roomID)
		if err != nil {
			return err
		}
		if !by.hosts(r.HostPoster) {
			return board.ErrForbidden
		}
		_, err = tx.Exec(ctx, `UPDATE room_videos SET state = $1
			WHERE room_id = $2 AND state = 'queued'
			AND (actor = $3 OR ($4::bytea IS NOT NULL AND poster = $4))`,
			removedState, roomID, by.Actor, by.Poster)
		return err
	})
}

func (s *Store) ShuffleOwnVideos(ctx context.Context, roomID int64, by RoomActor) error {
	return s.runTx(ctx, func(tx pgx.Tx) error {
		if _, err := lockRoom(ctx, tx, roomID); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `WITH mine AS (
				SELECT id, actor, rank, position,
					row_number() OVER (PARTITION BY actor ORDER BY id) AS place,
					row_number() OVER (PARTITION BY actor ORDER BY random()) AS pick
				FROM room_videos
				WHERE room_id = $1 AND poster = $2 AND state = 'queued'
			)
			UPDATE room_videos v SET rank = target.rank, position = target.position
			FROM mine JOIN mine target ON target.actor = mine.actor AND target.place = mine.pick
			WHERE v.id = mine.id`, roomID, by.Poster)
		return err
	})
}

func (s *Store) enqueueVideo(ctx context.Context, tx pgx.Tx, roomID int64, n NewPost) error {
	_, err := s.enqueueVideos(ctx, tx, roomID, n, []board.Video{*n.Video}, false)
	return err
}

func (s *Store) enqueueVideos(ctx context.Context, tx pgx.Tx, roomID int64, n NewPost, videos []board.Video, playlist bool) (int, error) {
	r, err := lockRoom(ctx, tx, roomID)
	if err != nil {
		return 0, err
	}
	space, err := s.queueSpace(ctx, tx, r, roomID, n, playlist)
	if err != nil {
		return 0, err
	}
	blocked, err := blockedRepeats(ctx, tx, r, roomID)
	if err != nil {
		return 0, err
	}
	var ready []board.Video
	for _, v := range videos {
		if len(ready) >= space {
			break
		}
		if v.Seconds > r.MaxSeconds {
			if !playlist {
				return 0, roomTooLong
			}
			continue
		}
		if blocked[v.Video] {
			if !playlist {
				return 0, roomRepeat
			}
			continue
		}
		blocked[v.Video] = r.RepeatSeconds > 0
		ready = append(ready, v)
	}
	if len(ready) == 0 {
		return 0, roomPlaylistNone
	}
	vids := make([]string, len(ready))
	titles := make([]string, len(ready))
	secs := make([]int, len(ready))
	for i, v := range ready {
		vids[i], titles[i], secs[i] = v.Video, v.Title, v.Seconds
	}
	_, err = tx.Exec(ctx, `WITH rows AS (
			SELECT nextval(pg_get_serial_sequence('room_videos', 'id')) AS id, v.video, v.title, v.seconds
			FROM unnest($2::text[], $3::text[], $4::int[]) WITH ORDINALITY AS v(video, title, seconds, ord)
			ORDER BY v.ord
		)
		INSERT INTO room_videos (id, position, room_id, video, title, seconds, author, tripcode, actor, poster)
		OVERRIDING SYSTEM VALUE
		SELECT id, id, $1, video, title, seconds, $5, $6, $7, $8 FROM rows`,
		roomID, vids, titles, secs, n.Author, n.Tripcode, n.Actor, n.Poster)
	if err != nil || r.PlayingID != 0 {
		return len(ready), err
	}
	return len(ready), playNext(ctx, tx, roomID)
}

func (s *Store) queueSpace(ctx context.Context, q querier, r roomState, roomID int64, n NewPost, playlist bool) (int, error) {
	by := RoomActor{n.Actor, n.Poster, n.Staff}
	isHost := by.hosts(r.HostPoster)
	if playlist {
		if !isHost {
			return 0, roomPlaylistHost
		}
	} else if r.HostOnly && !isHost && !by.moderates() {
		return 0, roomHostOnly
	}
	limit := board.RoomPlaylistLimit
	limited := false
	if !isHost {
		if maxQueued := s.Settings().RoomQueueLimit; maxQueued > 0 && maxQueued < limit {
			limit, limited = maxQueued, true
		}
	}
	mine, err := value[int](ctx, q, `SELECT count(*) FROM room_videos v
		WHERE v.room_id = $1 AND v.state = 'queued'
		AND (v.actor = $2 OR ($3::bytea IS NOT NULL AND v.poster = $3))`,
		roomID, n.Actor, n.Poster)
	if err != nil {
		return 0, err
	}
	space := limit - mine
	if space <= 0 {
		if limited {
			return 0, roomFull
		}
		return 0, roomQueueFull
	}
	return space, nil
}

func blockedRepeats(ctx context.Context, q querier, r roomState, roomID int64) (map[string]bool, error) {
	blocked := map[string]bool{}
	if r.RepeatSeconds == 0 {
		return blocked, nil
	}
	recent, err := column[string](ctx, q, `SELECT video FROM room_videos WHERE room_id = $1
			AND (state IN ('queued', 'playing')
				OR (state = 'played' AND plays_from > now() - make_interval(secs => $2)))`, roomID, r.RepeatSeconds)
	for _, video := range recent {
		blocked[video] = true
	}
	return blocked, err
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
	return s.runTx(ctx, func(tx pgx.Tx) error {
		now, err := lockRoom(ctx, tx, r.ID)
		if err != nil || now.PlayingID != r.PlayingID {
			return err
		}
		return finishVideo(ctx, tx, r.ID, r.PlayingID, playedState)
	})
}

// MoveVideo lets the host and moderators reorder the whole queue. Others, and anyone with own set, only swap turns among their videos.
func (s *Store) MoveVideo(ctx context.Context, roomID, videoID int64, by RoomActor, dir string, own bool) error {
	return s.runTx(ctx, func(tx pgx.Tx) error {
		r, err := lockRoom(ctx, tx, roomID)
		if err != nil {
			return err
		}
		queue, err := list[board.QueuedVideo](ctx, tx, roomQueue, roomID, by.Poster)
		if err != nil {
			return err
		}
		from := slices.IndexFunc(queue, func(v board.QueuedVideo) bool { return v.ID == videoID })
		if from < 0 {
			return board.ErrNotFound
		}
		manages := by.hosts(r.HostPoster) || by.moderates()
		if !queue[from].Mine && !manages {
			return board.ErrForbidden
		}
		whole := manages && !own
		var ids []int64
		if whole {
			for _, v := range queue {
				ids = append(ids, v.ID)
			}
		} else {
			ids = ownerQueue(queue, queue[from])
			from = slices.Index(ids, videoID)
		}
		to := -1
		switch dir {
		case "up":
			to = from - 1
		case "down":
			to = from + 1
		case "top":
			to = 0
		case "bottom":
			to = len(ids) - 1
		}
		if to < 0 || to >= len(ids) || to == from {
			return board.Invalid("The video cannot move in that direction.")
		}
		if whole && dir == "bottom" {
			_, err = tx.Exec(ctx, `UPDATE room_videos SET rank = (SELECT greatest(max(rank), 0) + 1 FROM room_videos
				WHERE room_id = $1 AND state = 'queued') WHERE id = $2`, roomID, videoID)
			return err
		}
		moved := slices.Insert(slices.Delete(slices.Clone(ids), from, from+1), to, videoID)
		if whole {
			return pinToFront(ctx, tx, roomID, moved[:to+1])
		}
		_, err = tx.Exec(ctx, `UPDATE room_videos v SET rank = place.rank, position = place.position
			FROM unnest($1::bigint[], $2::bigint[]) AS m(id, place) JOIN room_videos place ON place.id = m.place
			WHERE v.id = m.id`, moved, ids)
		return err
	})
}

func pinToFront(ctx context.Context, tx pgx.Tx, roomID int64, videos []int64) error {
	_, err := tx.Exec(ctx, `UPDATE room_videos v SET rank = low.rank - cardinality($2::bigint[]) + m.ord - 1
		FROM unnest($2::bigint[]) WITH ORDINALITY AS m(id, ord),
			(SELECT least(min(rank), 0) AS rank FROM room_videos WHERE room_id = $1 AND state = 'queued') low
		WHERE v.id = m.id`, roomID, videos)
	return err
}

func ownerQueue(queue []board.QueuedVideo, v board.QueuedVideo) []int64 {
	byID := make(map[int64]board.QueuedVideo, len(queue))
	for _, q := range queue {
		byID[q.ID] = q
	}
	for v.PrevID != 0 {
		v = byID[v.PrevID]
	}
	ids := []int64{v.ID}
	for v.NextID != 0 {
		v = byID[v.NextID]
		ids = append(ids, v.ID)
	}
	return ids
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
			if err := logAction(ctx, tx, by.Staff, "Video skipped", &slug, &roomID, v.Title); err != nil {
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

// UpdateRoom changes what the host chose when the room was opened.
func (s *Store) UpdateRoom(ctx context.Context, id int64, by RoomActor, name string, n NewRoom) error {
	return s.hostTx(ctx, id, by, func(tx pgx.Tx) error {
		maskedName := s.visibleText("subject")
		if _, err := tx.Exec(ctx, `UPDATE threads SET subject = $2 WHERE id = $1 AND `+maskedName+` <> $2`, id, name); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `UPDATE rooms SET host_only = $2, max_seconds = $3, repeat_seconds = $4 WHERE id = $1`,
			id, n.HostOnly, n.MaxSeconds, n.RepeatSeconds)
		return err
	})
}

// ArchiveRoom stops the room and leaves it readable.
func (s *Store) ArchiveRoom(ctx context.Context, id int64, by RoomActor) error {
	return s.hostTx(ctx, id, by, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, archiveRooms(`r.id = $1`), id)
		return err
	})
}

func archiveRooms(which string) string {
	return `WITH closed AS (UPDATE threads t SET archived_at = now() FROM rooms r
			WHERE r.id = t.id AND t.archived_at IS NULL AND ` + which + ` RETURNING t.id)
		UPDATE rooms SET paused_at = coalesce(paused_at, now()), idle = false WHERE id IN (SELECT id FROM closed) RETURNING id`
}

func (s *Store) hostTx(ctx context.Context, id int64, by RoomActor, act func(pgx.Tx) error) error {
	return s.threadsTx(ctx, func(tx pgx.Tx) ([]int64, error) {
		r, err := lockRoom(ctx, tx, id)
		if err != nil {
			return nil, err
		}
		if !by.hosts(r.HostPoster) {
			return nil, board.ErrForbidden
		}
		return []int64{id}, act(tx)
	})
}

func (s *Store) ArchivedRooms(ctx context.Context) ([]board.Room, error) {
	return list[board.Room](ctx, s.pool, s.roomQuery(true)+` ORDER BY t.archived_at DESC LIMIT $1`, board.CatalogSize)
}

// RoomVideos lists what an archived room has played and what was still waiting.
func (s *Store) RoomVideos(ctx context.Context, id int64) ([]board.Video, error) {
	return list[board.Video](ctx, s.pool, `SELECT video, title, '' AS channel, seconds FROM room_videos
		WHERE room_id = $1 AND state IN ('played', 'playing', 'queued')
		ORDER BY plays_from NULLS LAST, position, id`, id)
}
