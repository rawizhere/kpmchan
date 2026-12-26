package store

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/rawizhere/kpmchan/internal/board"
)

const fileColumns = `f.id, f.sha256, f.kind, f.ext, f.size, f.width, f.height, f.thumb_ext, f.thumb_width, f.thumb_height,
	f.duration_ms`

// SaveFile records a file and calls keep to put it on disk. The row lock makes it safe next to DropUnusedFiles.
func (s *Store) SaveFile(ctx context.Context, f board.File, keep func() error) (int64, error) {
	var id int64
	err := s.runTx(ctx, func(tx pgx.Tx) error {
		var err error
		id, err = recordFile(ctx, tx, f)
		if err != nil {
			return err
		}
		if err := checkFileBan(ctx, tx, []int64{id}, f.OriginalSHA, s.Settings().SimilarBans); err != nil {
			return err
		}
		return keep()
	})
	return id, err
}

func recordFile(ctx context.Context, tx pgx.Tx, f board.File) (int64, error) {
	return value[int64](ctx, tx, `INSERT INTO files
			(sha256, kind, ext, size, width, height, thumb_ext, thumb_width, thumb_height, duration_ms, fingerprint)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11)
			ON CONFLICT (sha256) DO UPDATE SET touched_at = now(), fingerprint=excluded.fingerprint, clean_after=NULL RETURNING id`,
		f.SHA256, f.Kind, f.Ext, f.Size, f.Width, f.Height, f.ThumbExt, f.ThumbWidth, f.ThumbHeight, f.DurationMS, f.Fingerprint)
}

// DropUnusedFiles removes files that no post has used for an hour, one transaction per file.
func (s *Store) DropUnusedFiles(ctx context.Context, remove func(board.File) error) error {
	const unused = ` f.touched_at < now() - interval '1 hour'
		AND NOT EXISTS (SELECT FROM post_files pf WHERE pf.file_id = f.id)`
	ids, err := column[int64](ctx, s.pool, `SELECT f.id FROM files f WHERE`+unused+` LIMIT 1000`)
	if err != nil {
		return err
	}
	for _, id := range ids {
		err := s.runTx(ctx, func(tx pgx.Tx) error {
			files, err := list[board.File](ctx, tx, `DELETE FROM files f WHERE f.id = $1 AND`+unused+`
				RETURNING `+fileColumns+`, '' AS name, false AS spoiler`, id)
			if err != nil || len(files) == 0 {
				return err
			}
			return remove(files[0])
		})
		if err != nil {
			return err
		}
	}
	return nil
}

func checkFileBan(ctx context.Context, tx pgx.Tx, ids []int64, original string, similar bool) error {
	banned, err := value[bool](ctx, tx, `SELECT EXISTS (
		SELECT FROM banned_files WHERE sha256=$2 OR sha256 IN (SELECT sha256 FROM files WHERE id=ANY($1))
	) OR ($3 AND EXISTS (
		SELECT FROM files f JOIN banned_files b ON bit_count((f.fingerprint # b.fingerprint)::bit(64)) <= 8
		WHERE f.id=ANY($1) AND f.fingerprint<>0 AND b.fingerprint<>0
	))`, ids, original, similar)
	if err != nil {
		return err
	}
	if banned {
		return board.Invalid("Этот файл запрещён.")
	}
	return nil
}
