package store

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/rawizhere/kpmchan/internal/board"
)

const boardColumns = `slug, title, description, category, position, accent, bump_limit, thread_limit, max_files,
	nsfw, read_only, staff_only`

// Boards returns the current board list from memory.
func (s *Store) Boards() []board.Board { return *s.boards.Load() }

func readBoards(ctx context.Context, q querier) ([]board.Board, error) {
	return list[board.Board](ctx, q, `SELECT `+boardColumns+` FROM boards
 ORDER BY min(position) OVER (PARTITION BY category), category, position, slug`)
}

// Serialize changes so an older snapshot cannot replace a newer board list.
func (s *Store) changeBoards(ctx context.Context, change func(pgx.Tx) error) error {
	s.saving.Lock()
	defer s.saving.Unlock()
	var boards []board.Board
	err := s.runTx(ctx, func(tx pgx.Tx) error {
		if err := change(tx); err != nil {
			return err
		}
		var err error
		boards, err = readBoards(ctx, tx)
		return err
	})
	if err == nil {
		s.boards.Store(&boards)
		s.changes.Add(1)
	}
	return err
}

func (s *Store) Board(ctx context.Context, slug string) (board.Board, error) {
	return getBoard(ctx, s.pool, slug)
}

func getBoard(ctx context.Context, q querier, slug string) (board.Board, error) {
	return one[board.Board](ctx, q, `SELECT `+boardColumns+` FROM boards WHERE slug = $1`, slug)
}

func (s *Store) CreateBoard(ctx context.Context, by *board.Staff, b board.Board) error {
	if err := b.Validate(); err != nil {
		return err
	}
	return s.changeBoards(ctx, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `INSERT INTO boards (`+boardColumns+`)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12)`, boardValues(b)...)
		if isUnique(err) {
			return board.Invalid("Доска с таким адресом уже есть.")
		}
		if err != nil {
			return err
		}
		return logAction(ctx, tx, by, "Создание доски", &b.Slug, nil, b.Title)
	})
}

func (s *Store) UpdateBoard(ctx context.Context, by *board.Staff, b board.Board) error {
	if err := b.Validate(); err != nil {
		return err
	}
	return s.changeBoards(ctx, func(tx pgx.Tx) error {
		err := mustAffect(tx.Exec(ctx, `UPDATE boards SET title = $2, description = $3, category = $4, position = $5,
			accent = $6, bump_limit = $7, thread_limit = $8, max_files = $9, nsfw = $10, read_only = $11, staff_only = $12
			WHERE slug = $1`, boardValues(b)...))
		if err != nil {
			return err
		}
		if b.StaffOnly {
			if _, err := tx.Exec(ctx, `DELETE FROM telegram_bridges WHERE board = $1`, b.Slug); err != nil {
				return err
			}
		}
		return logAction(ctx, tx, by, "Настройка доски", &b.Slug, nil, "")
	})
}

func boardValues(b board.Board) []any {
	return []any{
		b.Slug, b.Title, b.Description, b.Category, b.Position, b.Accent,
		b.BumpLimit, b.ThreadLimit, b.MaxFiles, b.NSFW, b.ReadOnly, b.StaffOnly,
	}
}
