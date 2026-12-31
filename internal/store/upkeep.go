package store

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"

	"github.com/rawizhere/pabochan/internal/board"
)

func (s *Store) Expire(ctx context.Context) error {
	for _, sql := range []string{
		`DELETE FROM sessions WHERE expires_at < now()`,
		`DELETE FROM passes WHERE expires_at < now()`,
		`DELETE FROM bans WHERE expires_at < now()`,
		`UPDATE reports SET actor = NULL WHERE actor IS NOT NULL AND created_at < now() - interval '7 days'`,
		`DELETE FROM post_rates WHERE posted_at < now() - interval '1 day'`,
		`DELETE FROM mod_log WHERE created_at < now() - interval '90 days'`,
		`UPDATE telegram_bridges SET link_code = NULL, code_expires_at = NULL WHERE code_expires_at < now()`,
		`DELETE FROM telegram_inbox WHERE failed_at < now() - interval '30 days'`,
		`DELETE FROM room_votes WHERE created_at < now() - interval '7 days'`,
		fmt.Sprintf(`DELETE FROM room_videos WHERE tripcode = '' AND (room_id IS NULL
			OR (state NOT IN ('queued', 'playing') AND coalesce(plays_from, created_at) < now() - make_interval(secs => %d)
				AND NOT EXISTS (SELECT FROM threads t WHERE t.id = room_id
					AND (t.archived_at IS NOT NULL OR (state = 'played' AND NOT t.sticky)))))`, board.RoomHistorySeconds),
		`UPDATE room_videos SET actor = NULL, poster = NULL
			WHERE created_at < now() - interval '7 days' AND (actor IS NOT NULL OR poster IS NOT NULL)`,
		`UPDATE posts SET actor = NULL, poster = NULL
			WHERE created_at < now() - interval '7 days' AND (actor IS NOT NULL OR poster IS NOT NULL)`,
	} {
		if _, err := s.pool.Exec(ctx, sql); err != nil {
			return fmt.Errorf("expire: %w", err)
		}
	}
	if err := s.dropOldThreads(ctx); err != nil {
		return fmt.Errorf("expire: %w", err)
	}
	return s.archiveIdleRooms(ctx)
}

func (s *Store) dropOldThreads(ctx context.Context) error {
	return s.txIfChanged(ctx, func(tx pgx.Tx) (bool, []int64, error) {
		ids, err := column[int64](ctx, tx, `SELECT id FROM threads WHERE archived_at < now() - interval '7 days' AND board <> '`+board.RoomsSlug+`'`)
		if err != nil || len(ids) == 0 {
			return false, nil, err
		}
		linked, err := lockForDelete(ctx, tx, ids)
		if err != nil {
			return false, nil, err
		}
		_, err = tx.Exec(ctx, `DELETE FROM threads WHERE id = ANY($1)`, ids)
		return true, append(linked, ids...), err
	})
}

func (s *Store) archiveIdleRooms(ctx context.Context) error {
	err := s.txIfChanged(ctx, func(tx pgx.Tx) (bool, []int64, error) {
		ids, err := column[int64](ctx, tx, archiveRooms(`NOT t.sticky AND greatest(r.active_at, t.bumped_at) < now() - make_interval(hours => $1)`), s.Settings().RoomHours)
		return len(ids) > 0, ids, err
	})
	if err != nil {
		return fmt.Errorf("archive idle rooms: %w", err)
	}
	return nil
}
