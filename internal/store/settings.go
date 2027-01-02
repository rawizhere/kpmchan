package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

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

// SaveSiteSettings preserves calendar and kpop changes submitted through the other forms.
func (s *Store) SaveSiteSettings(ctx context.Context, by *board.Staff, settings board.Settings) error {
	s.saving.Lock()
	defer s.saving.Unlock()
	cur := s.Settings()
	settings.ReleaseSettings = cur.ReleaseSettings
	settings.KpopSettings = cur.KpopSettings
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

// SaveKpopSettings updates only the kpop and kpopmaxxing switches.
func (s *Store) SaveKpopSettings(ctx context.Context, by *board.Staff, kpop board.KpopSettings) error {
	s.saving.Lock()
	defer s.saving.Unlock()
	next := s.Settings()
	next.KpopSettings = kpop
	return s.saveSettings(ctx, by, next)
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
	return s.pagesTx(ctx, func(tx *pageTx) error {
		tx.publish = func() { s.settings.Store(&settings) }
		_, err := tx.Exec(ctx, `INSERT INTO settings (data) VALUES ($1) ON CONFLICT (single) DO UPDATE SET data = excluded.data`, settings)
		if err != nil {
			return err
		}
		if settings.Rooms != old.Rooms {
			if err := toggleRoomTopics(ctx, tx, settings.Rooms); err != nil {
				return err
			}
		}
		if settings.Rooms {
			if err := openRooms(ctx, tx); err != nil {
				return err
			}
		}
		if onThreads {
			tx.everyPage()
		}
		tx.lists()
		return logAction(ctx, tx, by, "Site settings", nil, nil, changes)
	})
}
