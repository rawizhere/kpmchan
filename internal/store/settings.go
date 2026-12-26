package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"

	"github.com/rawizhere/kpmchan/internal/board"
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
	if err := settings.Validate(); err != nil {
		return err
	}
	s.saving.Lock()
	defer s.saving.Unlock()
	changes := settings.Changes(s.Settings())
	if changes == "" {
		return nil
	}
	err := s.runTx(ctx, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `INSERT INTO settings (data) VALUES ($1) ON CONFLICT (single) DO UPDATE SET data = excluded.data`, settings)
		if err != nil {
			return err
		}
		if settings.Rooms {
			if err := openRooms(ctx, tx); err != nil {
				return err
			}
		}
		return logAction(ctx, tx, by, "Настройки сайта", nil, nil, changes)
	})
	if err == nil {
		s.settings.Store(&settings)
		s.changes.Add(1)
	}
	return err
}
