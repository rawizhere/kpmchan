package store

import (
	"context"
	"fmt"
)

// Expire deletes everything that has outlived its purpose.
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
		`DELETE FROM room_videos WHERE tripcode = '' AND (room_id IS NULL
			OR (state NOT IN ('queued', 'playing') AND coalesce(plays_from, created_at) < now() - interval '1 day'))`,
	} {
		if _, err := s.pool.Exec(ctx, sql); err != nil {
			return fmt.Errorf("expire: %w", err)
		}
	}
	for _, sql := range []string{
		`UPDATE room_videos SET actor = NULL, poster = NULL
			WHERE created_at < now() - interval '7 days' AND (actor IS NOT NULL OR poster IS NOT NULL)`,
		`UPDATE posts SET actor = NULL, poster = NULL
			WHERE created_at < now() - interval '7 days' AND (actor IS NOT NULL OR poster IS NOT NULL)`,
		`DELETE FROM threads WHERE archived_at < now() - interval '7 days'`,
	} {
		tag, err := s.pool.Exec(ctx, sql)
		if err != nil {
			return fmt.Errorf("expire: %w", err)
		}
		if tag.RowsAffected() > 0 {
			s.changes.Add(1)
		}
	}
	return s.dropRooms(ctx)
}

func (s *Store) dropRooms(ctx context.Context) error {
	tag, err := s.pool.Exec(ctx, `DELETE FROM threads t USING rooms r WHERE r.id = t.id AND NOT t.sticky
		AND greatest(r.active_at, t.bumped_at) < now() - make_interval(hours => $1)`, s.Settings().RoomHours)
	if err != nil {
		return fmt.Errorf("expire rooms: %w", err)
	}
	if tag.RowsAffected() > 0 {
		s.changes.Add(1)
	}
	return nil
}
