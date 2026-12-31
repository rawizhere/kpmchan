package storetest

import (
	"context"
	"strconv"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/rawizhere/pabochan/internal/board"
)

type Rows struct{ pool *pgxpool.Pool }

type Set string

const (
	Threads         Set = `SELECT id FROM threads`
	BoardThreads    Set = `SELECT id FROM threads WHERE board<>'rooms'`
	OpenThreads     Set = `SELECT id FROM threads WHERE archived_at IS NULL AND NOT locked AND board<>'rooms'`
	UnpinnedThreads Set = `SELECT id FROM threads WHERE archived_at IS NULL AND NOT sticky AND board='kpop'`
	ArchivedThreads Set = `SELECT id FROM threads WHERE archived_at IS NOT NULL AND board<>'rooms'`
	Posts           Set = `SELECT id FROM posts`
	OpenPosts       Set = `SELECT p.id FROM posts p JOIN threads t ON t.id=p.thread_id WHERE t.archived_at IS NULL AND NOT t.locked`
	OpenPolls       Set = OpenPosts + ` AND EXISTS(SELECT FROM polls WHERE post_id=p.id)`
	SignedPosts     Set = `SELECT id FROM posts WHERE actor IS NOT NULL`
	FilePosts       Set = `SELECT post_id FROM post_files`
	Replies         Set = `SELECT id FROM posts WHERE id<>thread_id`
	LinkedReplies   Set = Replies + ` AND EXISTS(SELECT FROM post_links WHERE source=id OR target=id)`
)

// Connect opens a second connection pool to a database from Open.
func Connect(tb testing.TB, dsn string) Rows {
	tb.Helper()
	pool, err := pgxpool.New(tb.Context(), dsn)
	if err != nil {
		tb.Fatal(err)
	}
	tb.Cleanup(pool.Close)
	return Rows{pool}
}

func (r Rows) All(ctx context.Context, from Set) ([]int64, error) { return r.ids(ctx, string(from)) }

// Pick returns up to n ids in an order that depends only on the seed, or ErrNotFound.
func (r Rows) Pick(ctx context.Context, from Set, seed, n int) ([]int64, error) {
	ids, err := r.ids(ctx, `SELECT id FROM (`+string(from)+`) AS found(id) ORDER BY md5(id::text || $1) LIMIT $2`, strconv.Itoa(seed), n)
	if err == nil && len(ids) == 0 {
		err = board.ErrNotFound
	}
	return ids, err
}

func (r Rows) BoardOf(ctx context.Context, thread int64) (slug string, err error) {
	err = r.pool.QueryRow(ctx, `SELECT board FROM threads WHERE id=$1`, thread).Scan(&slug)
	return slug, err
}

func (r Rows) BanFile(ctx context.Context, sha256 string) error {
	return r.exec(ctx, `INSERT INTO banned_files (sha256, created_by, fingerprint) VALUES ($1,'root',0)`, sha256)
}

// CleanFileNow makes CleanMedia take the file.
func (r Rows) CleanFileNow(ctx context.Context, sha256 string) error {
	return r.exec(ctx, `UPDATE files SET clean_after=now() WHERE sha256=$1`, sha256)
}

// AgeRoom makes Expire archive the room.
func (r Rows) AgeRoom(ctx context.Context, id int64) error {
	return r.exec(ctx, `WITH old AS (UPDATE rooms SET active_at=now()-interval '90 days' WHERE id=$1)
		UPDATE threads SET bumped_at=now()-interval '90 days' WHERE id=$1`, id)
}

// AgeArchived makes Expire delete the archived threads.
func (r Rows) AgeArchived(ctx context.Context, threads []int64) error {
	return r.exec(ctx, `UPDATE threads SET archived_at=now()-interval '8 days' WHERE id=ANY($1)`, threads)
}

// AgePosts makes Expire forget the authors.
func (r Rows) AgePosts(ctx context.Context, posts []int64) error {
	return r.exec(ctx, `UPDATE posts SET created_at=now()-interval '8 days' WHERE id=ANY($1)`, posts)
}

func (r Rows) ids(ctx context.Context, sql string, args ...any) ([]int64, error) {
	rows, err := r.pool.Query(ctx, sql, args...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[int64])
}

func (r Rows) exec(ctx context.Context, sql string, args ...any) error {
	_, err := r.pool.Exec(ctx, sql, args...)
	return err
}
