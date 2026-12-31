package store

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"

	"github.com/rawizhere/pabochan/internal/board"
)

const boardColumns = `slug, title, description, position, accent, bump_limit, thread_limit, max_files,
	nsfw, read_only, staff_only`

func (s *Store) Boards() []board.Board { return *s.boards.Load() }

func readBoards(ctx context.Context, q querier) ([]board.Board, error) {
	return list[board.Board](ctx, q, `SELECT `+boardColumns+` FROM boards WHERE slug <> '`+board.RoomsSlug+`'
 ORDER BY position, slug`)
}

// Serialize changes so an older snapshot cannot replace a newer board list.
func (s *Store) changeBoards(ctx context.Context, change func(pgx.Tx) (pageChange, error)) error {
	s.saving.Lock()
	defer s.saving.Unlock()
	var boards []board.Board
	return s.publishTx(ctx, func(tx pgx.Tx) (pageChange, error) {
		changed, err := change(tx)
		if err != nil {
			return changed, err
		}
		boards, err = readBoards(ctx, tx)
		return changed, err
	}, func() { s.boards.Store(&boards) })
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
	return s.changeBoards(ctx, func(tx pgx.Tx) (pageChange, error) {
		_, err := tx.Exec(ctx, `INSERT INTO boards (`+boardColumns+`)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11)`, boardValues(b)...)
		if isUnique(err) {
			return pageChange{}, board.Invalid("A board with this address already exists.")
		}
		if err != nil {
			return pageChange{}, err
		}
		return pageChange{}, logAction(ctx, tx, by, "Board created", &b.Slug, nil, b.Title)
	})
}

func (s *Store) UpdateBoard(ctx context.Context, by *board.Staff, b board.Board) error {
	if err := b.Validate(); err != nil {
		return err
	}
	return s.changeBoards(ctx, func(tx pgx.Tx) (pageChange, error) {
		wasStaffOnly, err := value[bool](ctx, tx, `UPDATE boards b SET title = $2, description = $3, position = $4,
			accent = $5, bump_limit = $6, thread_limit = $7, max_files = $8, nsfw = $9, read_only = $10, staff_only = $11
			FROM (SELECT slug, staff_only FROM boards WHERE slug = $1 FOR UPDATE) old
			WHERE b.slug = old.slug RETURNING old.staff_only`, boardValues(b)...)
		if err != nil {
			return pageChange{}, err
		}
		if b.StaffOnly {
			if _, err := unlink(ctx, tx, b.Slug); err != nil && !errors.Is(err, board.ErrNotFound) {
				return pageChange{}, err
			}
		}
		return pageChange{allPages: b.StaffOnly != wasStaffOnly}, logAction(ctx, tx, by, "Board settings", &b.Slug, nil, "")
	})
}

func boardValues(b board.Board) []any {
	return []any{
		b.Slug, b.Title, b.Description, b.Position, b.Accent,
		b.BumpLimit, b.ThreadLimit, b.MaxFiles, b.NSFW, b.ReadOnly, b.StaffOnly,
	}
}
