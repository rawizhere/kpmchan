package store

import (
	"context"
	"errors"
	"fmt"
	"os"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/rawizhere/pabochan/internal/board"
	"github.com/rawizhere/pabochan/internal/media"
)

// MediaAlias resolves a cached URL after the original has been collected.
func (s *Store) MediaAlias(ctx context.Context, name string, thumb bool) (string, error) {
	column, ext := "original", "ext"
	if thumb {
		column, ext = "thumbnail", "thumb_ext"
	}
	return value[string](ctx, s.pool, `SELECT f.sha256 || '.' || f.`+ext+`
		FROM media_aliases a JOIN files f ON f.id = a.file_id WHERE a.`+column+` = $1`, name)
}

// CleanMedia upgrades a few legacy files per upkeep without holding locks during decoding.
func (s *Store) CleanMedia(ctx context.Context, lib *media.Library) error {
	files, err := list[board.File](ctx, s.pool, `SELECT `+fileColumns+`, '' AS name, false AS spoiler FROM files f
		WHERE clean_after <= now() ORDER BY clean_after, id LIMIT 8`)
	if err != nil {
		return err
	}
	var failures []error
	for _, old := range files {
		if err := s.cleanFile(ctx, lib, old); err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			if errors.Is(err, media.ErrBusy) {
				break
			}
			// One missing or malformed original must not block later files.
			_, delayErr := s.pool.Exec(ctx, `UPDATE files SET clean_after = now() + interval '1 day' WHERE id = $1 AND clean_after IS NOT NULL`, old.ID)
			failures = append(failures, fmt.Errorf("clean file %d: %w", old.ID, err), delayErr)
		}
	}
	return errors.Join(failures...)
}

func (s *Store) cleanFile(ctx context.Context, lib *media.Library, old board.File) error {
	path, err := lib.Source(old.SourceName())
	if err != nil {
		return err
	}
	src, err := os.Open(path)
	if err != nil {
		return err
	}
	defer func() { _ = src.Close() }()
	settings := board.DefaultSettings()
	settings.MaxFileMB = 2000
	ctx, cancel := context.WithTimeout(ctx, 6*time.Minute)
	defer cancel()
	staged, err := lib.Stage(ctx, src, old.SourceName(), settings)
	if err != nil {
		return err
	}
	defer staged.Discard()
	if staged.File.OriginalSHA != old.SHA256 {
		return errors.New("stored content does not match its name")
	}
	ticket, err := s.queueUpload(ctx, staged.File)
	if err != nil {
		return err
	}
	return s.txIfChanged(ctx, func(tx pgx.Tx) (changed bool, threadIDs []int64, err error) {
		tag, err := tx.Exec(ctx, `SELECT FROM files WHERE id=$1 AND clean_after IS NOT NULL FOR UPDATE`, old.ID)
		if err != nil || tag.RowsAffected() == 0 {
			return false, nil, err
		}
		f := staged.File
		saved, err := recordFile(ctx, tx, ticket, f)
		if err != nil {
			return false, nil, err
		}
		id := saved.ID
		if threadIDs, err = threadsWithLockedFiles(ctx, tx, []int64{old.ID, id}); err != nil {
			return false, nil, err
		}
		if id != old.ID {
			if _, err = tx.Exec(ctx, `UPDATE post_files SET file_id=$1 WHERE file_id=$2`, id, old.ID); err != nil {
				return false, nil, err
			}
			if _, err = tx.Exec(ctx, `UPDATE media_aliases SET file_id=$1 WHERE file_id=$2`, id, old.ID); err != nil {
				return false, nil, err
			}
			if _, err = tx.Exec(ctx, `INSERT INTO media_aliases(original,thumbnail,file_id) VALUES ($1,nullif($2,''),$3)
				ON CONFLICT (original) DO UPDATE SET file_id=excluded.file_id, thumbnail=excluded.thumbnail`, old.SourceName(), old.ThumbName(), id); err != nil {
				return false, nil, err
			}
			// Only the next collector can see the retired row after this transaction commits.
			if _, err = tx.Exec(ctx, `UPDATE files SET clean_after=NULL,touched_at='-infinity' WHERE id=$1`, old.ID); err != nil {
				return false, nil, err
			}
		}
		banned, err := tx.Exec(ctx, `INSERT INTO banned_files (sha256, created_by, fingerprint)
			SELECT $1, created_by, $3 FROM banned_files WHERE sha256 IN ($1, $2) LIMIT 1
			ON CONFLICT (sha256) DO UPDATE SET fingerprint = excluded.fingerprint`, f.SHA256, old.SHA256, f.Fingerprint)
		if err != nil {
			return false, nil, err
		}
		if banned.RowsAffected() > 0 {
			if _, err = detachFiles(ctx, tx, []int64{id}); err != nil {
				return false, nil, err
			}
			_, err = tx.Exec(ctx, `UPDATE files SET touched_at='-infinity' WHERE id=$1`, id)
			return len(threadIDs) > 0, threadIDs, err
		}
		return len(threadIDs) > 0, threadIDs, staged.Keep()
	})
}
