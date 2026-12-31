// Package store keeps everything in PostgreSQL. Rules that need consistent data live in its transactions.
package store

import (
	"context"
	"embed"
	"errors"
	"fmt"
	"io/fs"
	"sync"
	"sync/atomic"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"

	"github.com/rawizhere/pabochan/internal/board"
)

//go:embed migrations/*.sql
var migrations embed.FS

const (
	uniqueViolation  = "23505"
	deadlockDetected = "40P01"
	maxTxAttempts    = 3
)

const changeHistorySize = 64

type pageChange struct {
	allPages  bool
	threadIDs []int64
	boards    []string
}

type PageChanges struct {
	AllPages bool
	Threads  map[int64]bool
	Boards   map[string]bool
}

type Store struct {
	pool     *pgxpool.Pool
	settings atomic.Pointer[board.Settings]
	boards   atomic.Pointer[[]board.Board]
	saving   sync.Mutex
	changes  atomic.Uint64
	changeMu sync.Mutex
	history  [changeHistorySize]pageChange
}

// Open connects, applies pending migrations and loads settings and boards.
func Open(ctx context.Context, url string, tune ...func(*pgxpool.Config)) (*Store, error) {
	cfg, err := pgxpool.ParseConfig(url)
	if err != nil {
		return nil, fmt.Errorf("database: %w", err)
	}
	for _, fn := range tune {
		fn(cfg)
	}
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		return nil, fmt.Errorf("database: %w", err)
	}
	if err := migrate(ctx, pool); err != nil {
		pool.Close()
		return nil, fmt.Errorf("migrate: %w", err)
	}
	s := &Store{pool: pool}
	if err := s.loadSettings(ctx); err != nil {
		pool.Close()
		return nil, err
	}
	boards, err := readBoards(ctx, pool)
	if err != nil {
		pool.Close()
		return nil, err
	}
	s.boards.Store(&boards)
	return s, nil
}

func migrate(ctx context.Context, pool *pgxpool.Pool) error {
	files, err := fs.Sub(migrations, "migrations")
	if err != nil {
		return err
	}
	db := stdlib.OpenDBFromPool(pool)
	defer func() { _ = db.Close() }()
	provider, err := goose.NewProvider(goose.DialectPostgres, db, files)
	if err != nil {
		return err
	}
	_, err = provider.Up(ctx)
	return err
}

func (s *Store) Close() { s.pool.Close() }

func (s *Store) Ping(ctx context.Context) error { return s.pool.Ping(ctx) }

// Changes grows after every write that can alter a page. Caches of pages compare it.
func (s *Store) Changes() uint64 { return s.changes.Load() }

func (s *Store) publishTx(ctx context.Context, fn func(pgx.Tx) (pageChange, error), publishBeforeInvalidation func()) error {
	var change pageChange
	err := s.runTx(ctx, func(tx pgx.Tx) (err error) {
		change, err = fn(tx)
		return err
	})
	if err != nil {
		return err
	}
	publishBeforeInvalidation()
	s.invalidate(change)
	return nil
}

func (s *Store) threadsTx(ctx context.Context, fn func(pgx.Tx) (threadIDs []int64, err error)) error {
	return s.txIfChanged(ctx, func(tx pgx.Tx) (bool, []int64, error) {
		threadIDs, err := fn(tx)
		return true, threadIDs, err
	})
}

func (s *Store) txIfChanged(ctx context.Context, fn func(pgx.Tx) (changed bool, threadIDs []int64, err error)) error {
	var changed bool
	var threadIDs []int64
	err := s.runTx(ctx, func(tx pgx.Tx) (err error) {
		changed, threadIDs, err = fn(tx)
		return err
	})
	if err == nil && changed {
		s.invalidate(pageChange{threadIDs: threadIDs})
	}
	return err
}

func (s *Store) invalidate(change pageChange) {
	s.changeMu.Lock()
	defer s.changeMu.Unlock()
	next := s.Changes() + 1
	s.history[next%changeHistorySize] = change
	s.changes.Store(next)
}

func (s *Store) PageChanges(since, through uint64) PageChanges {
	s.changeMu.Lock()
	defer s.changeMu.Unlock()
	if s.Changes()-since > changeHistorySize || through > s.Changes() {
		return PageChanges{AllPages: true}
	}
	changed := PageChanges{Threads: map[int64]bool{}, Boards: map[string]bool{}}
	for v := since + 1; v <= through; v++ {
		change := s.history[v%changeHistorySize]
		if change.allPages {
			return PageChanges{AllPages: true}
		}
		for _, id := range change.threadIDs {
			changed.Threads[id] = true
		}
		for _, slug := range change.boards {
			changed.Boards[slug] = true
		}
	}
	return changed
}

// runTx retries deadlocks. Use it directly only for writes invisible to cached pages.
func (s *Store) runTx(ctx context.Context, fn func(pgx.Tx) error) error {
	for attempt := 1; ; attempt++ {
		err := pgx.BeginFunc(ctx, s.pool, fn)
		pg, ok := errors.AsType[*pgconn.PgError](err)
		if !ok || pg.Code != deadlockDetected || attempt == maxTxAttempts {
			return err
		}
	}
}

type querier interface {
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
	Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error)
}

func list[T any](ctx context.Context, q querier, sql string, args ...any) ([]T, error) {
	rows, err := q.Query(ctx, sql, args...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByName[T])
}

func one[T any](ctx context.Context, q querier, sql string, args ...any) (T, error) {
	rows, err := q.Query(ctx, sql, args...)
	if err != nil {
		var zero T
		return zero, err
	}
	v, err := pgx.CollectExactlyOneRow(rows, pgx.RowToStructByName[T])
	return v, notFound(err)
}

func column[T any](ctx context.Context, q querier, sql string, args ...any) ([]T, error) {
	rows, err := q.Query(ctx, sql, args...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[T])
}

func value[T any](ctx context.Context, q querier, sql string, args ...any) (T, error) {
	rows, err := q.Query(ctx, sql, args...)
	if err != nil {
		var zero T
		return zero, err
	}
	v, err := pgx.CollectExactlyOneRow(rows, pgx.RowTo[T])
	return v, notFound(err)
}

func notFound(err error) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return board.ErrNotFound
	}
	return err
}

// mustAffect turns "no such row" into ErrNotFound.
func mustAffect(tag pgconn.CommandTag, err error) error {
	if err == nil && tag.RowsAffected() == 0 {
		return board.ErrNotFound
	}
	return err
}

func isUnique(err error) bool {
	pg, ok := errors.AsType[*pgconn.PgError](err)
	return ok && pg.Code == uniqueViolation
}
