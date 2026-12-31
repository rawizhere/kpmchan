package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"

	"github.com/rawizhere/pabochan/internal/board"
)

// Settings returns the current switches from memory.
func (s *Store) Settings() board.Settings { return *s.settings.Load() }

// loadSettings reads the saved values over the defaults, so a new switch needs no migration.
func (s *Store) loadSettings(ctx context.Context) error {
	settings := board.DefaultSettings()
	raw, err := value[json.RawMessage](ctx, s.pool, `SELECT data FROM settings`)
	if err != nil && !errors.Is(err, board.ErrNotFound) {
		return err
	}
	if err == nil {
		if err := json.Unmarshal(raw, &settings); err != nil {
			return fmt.Errorf("settings: %w", err)
		}
	}
	s.settings.Store(&settings)
	return nil
}

// SaveSettings applies at once in this process.
func (s *Store) SaveSettings(ctx context.Context, by *board.Staff, settings board.Settings) error {
	s.saving.Lock()
	defer s.saving.Unlock()
	return s.saveSettings(ctx, by, settings)
}

// SaveSiteSettings preserves calendar changes submitted through the other form.
func (s *Store) SaveSiteSettings(ctx context.Context, by *board.Staff, settings board.Settings) error {
	s.saving.Lock()
	defer s.saving.Unlock()
	settings.ReleaseSettings = s.Settings().ReleaseSettings
	return s.saveSettings(ctx, by, settings)
}

// SaveReleaseSettings reports whether the calendar needs its first refresh.
func (s *Store) SaveReleaseSettings(ctx context.Context, by *board.Staff, release board.ReleaseSettings) (bool, error) {
	s.saving.Lock()
	defer s.saving.Unlock()
	next := s.Settings()
	started := release.Releases && !next.Releases
	next.ReleaseSettings = release
	err := s.saveSettings(ctx, by, next)
	return started && err == nil, err
}

func (s *Store) saveSettings(ctx context.Context, by *board.Staff, settings board.Settings) error {
	if err := settings.Validate(); err != nil {
		return err
	}
	changes := settings.Changes(s.Settings())
	if changes == "" {
		return nil
	}
	old := s.Settings()
	onThreads := settings.MaskMentions != old.MaskMentions || settings.Reactions != old.Reactions || settings.Polls != old.Polls
	return s.publishTx(ctx, func(tx pgx.Tx) (pageChange, error) {
		_, err := tx.Exec(ctx, `INSERT INTO settings (data) VALUES ($1) ON CONFLICT (single) DO UPDATE SET data = excluded.data`, settings)
		if err != nil {
			return pageChange{}, err
		}
		if settings.Rooms != old.Rooms {
			if err := toggleRoomTopics(ctx, tx, settings.Rooms); err != nil {
				return pageChange{}, err
			}
		}
		if settings.Rooms {
			if err := openRooms(ctx, tx); err != nil {
				return pageChange{}, err
			}
		}
		return pageChange{allPages: onThreads}, logAction(ctx, tx, by, "Site settings", nil, nil, changes)
	}, func() { s.settings.Store(&settings) })
}
