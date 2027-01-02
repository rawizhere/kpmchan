package store

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"

	"github.com/rawizhere/pabochan/internal/board"
)

const fileColumns = `f.id, f.sha256, f.kind, f.ext, f.size, f.width, f.height, f.thumb_ext, f.thumb_width, f.thumb_height,
	f.duration_ms, f.codec, f.has_audio`

func (s *Store) SaveFile(ctx context.Context, f board.File, keep func() error) (int64, error) {
	ticket, err := s.queueUpload(ctx, f)
	if err != nil {
		return 0, err
	}
	var saved fileRecord
	err = s.pagesTx(ctx, func(tx *pageTx) (err error) {
		tx.threads()
		saved, err = recordFile(ctx, tx, ticket, f)
		if err != nil {
			return err
		}
		if err := checkFileBan(ctx, tx, []int64{saved.ID}, f.OriginalSHA, s.Settings().SimilarBans); err != nil {
			return err
		}
		if saved.Changed {
			if err := nameThreadsWithFiles(ctx, tx, []int64{saved.ID}); err != nil {
				return err
			}
		}
		return keep()
	})
	return saved.ID, err
}

func (s *Store) queueUpload(ctx context.Context, f board.File) (int64, error) {
	return value[int64](ctx, s.pool, `INSERT INTO media_cleanup_queue (sha256,ext,thumb_ext,ready_at)
		VALUES ($1,$2,$3,now()+interval '1 hour') RETURNING id`, f.SHA256, f.Ext, f.ThumbExt)
}

func claimMedia(ctx context.Context, tx pgx.Tx, ticket int64) error {
	return mustAffect(tx.Exec(ctx, `DELETE FROM media_cleanup_queue WHERE id=$1
		RETURNING pg_advisory_xact_lock(hashtextextended(sha256,1))`, ticket))
}

type fileRecord struct {
	ID      int64
	Changed bool
}

// nameThreadsWithFiles needs the files locked, or a new post could slip past it.
func nameThreadsWithFiles(ctx context.Context, tx *pageTx, ids []int64) error {
	threads, err := column[int64](ctx, tx, `SELECT DISTINCT p.thread_id FROM post_files pf JOIN posts p ON p.id = pf.post_id WHERE pf.file_id = ANY($1)`, ids)
	tx.threads(threads...)
	return err
}

func recordFile(ctx context.Context, tx pgx.Tx, ticket int64, f board.File) (fileRecord, error) {
	if err := claimMedia(ctx, tx, ticket); err != nil {
		return fileRecord{}, err
	}
	return one[fileRecord](ctx, tx, `INSERT INTO files
		(sha256, kind, ext, size, width, height, thumb_ext, thumb_width, thumb_height, duration_ms, fingerprint, codec, has_audio)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13)
		ON CONFLICT (sha256) DO UPDATE SET touched_at = now(), fingerprint=excluded.fingerprint, clean_after=NULL,
			codec=excluded.codec, has_audio=excluded.has_audio, width=excluded.width, height=excluded.height,
			duration_ms=excluded.duration_ms, thumb_ext=excluded.thumb_ext,
			thumb_width=excluded.thumb_width, thumb_height=excluded.thumb_height
		RETURNING id, (old.id IS NOT NULL AND
			(old.width,old.height,old.thumb_ext,old.thumb_width,old.thumb_height,old.duration_ms,old.codec,old.has_audio)
			IS DISTINCT FROM
			(new.width,new.height,new.thumb_ext,new.thumb_width,new.thumb_height,new.duration_ms,new.codec,new.has_audio)) AS changed`,
		f.SHA256, f.Kind, f.Ext, f.Size, f.Width, f.Height, f.ThumbExt, f.ThumbWidth, f.ThumbHeight, f.DurationMS, f.Fingerprint, f.Codec, f.HasAudio)
}

func (s *Store) queueUnusedFiles(ctx context.Context) error {
	const unused = ` f.touched_at < now() - interval '1 hour'
		AND NOT EXISTS (SELECT FROM post_files pf WHERE pf.file_id = f.id)
		AND NOT EXISTS (SELECT FROM kpop_ballot_files bf WHERE bf.file_id = f.id)
		AND NOT EXISTS (SELECT FROM kpop_ballots b WHERE b.poster_file_id = f.id)
		AND NOT EXISTS (SELECT FROM release_artists a WHERE a.photo_file_id = f.id)
		AND NOT EXISTS (SELECT FROM releases r WHERE r.mv_cover_file_id = f.id)
		AND NOT EXISTS (SELECT FROM kpop_agencies ag WHERE ag.logo_file_id = f.id)
		AND NOT EXISTS (SELECT FROM kpop_idols i WHERE i.photo_file_id = f.id)
		AND NOT EXISTS (SELECT FROM kpop_tracks t WHERE t.img_file_id = f.id)
		AND NOT EXISTS (SELECT FROM kpop_season_snapshots ss WHERE f.id = ANY(ss.file_ids))
		AND NOT EXISTS (SELECT 1 FROM kpop_seasons ks WHERE jsonb_path_exists(ks.music_config, '$.audio_file_id ? (@ == $id)', jsonb_build_object('id', f.id)) OR jsonb_path_exists(ks.music_config, '$.file_id ? (@ == $id)', jsonb_build_object('id', f.id)))`
	return s.runTx(ctx, func(tx pgx.Tx) error {
		ids, err := column[int64](ctx, tx, `SELECT f.id FROM files f WHERE`+unused+` LIMIT 1000 FOR UPDATE SKIP LOCKED`)
		if err != nil || len(ids) == 0 {
			return err
		}
		_, err = tx.Exec(ctx, `WITH gone AS (DELETE FROM files f WHERE f.id=ANY($1) AND`+unused+`
			RETURNING id,sha256,ext,thumb_ext)
			INSERT INTO media_cleanup_queue (file_id,sha256,ext,thumb_ext)
			SELECT id,sha256,ext,thumb_ext FROM gone`, ids)
		return err
	})
}

func (s *Store) DropUnusedFiles(ctx context.Context, remove func(board.File) error) error {
	if err := s.queueUnusedFiles(ctx); err != nil {
		return err
	}
	pending, err := list[struct {
		Ticket        int64
		ID            int64
		SHA256        string `db:"sha256"`
		Ext, ThumbExt string
	}](ctx, s.pool, `SELECT id AS ticket,file_id AS id,sha256,ext,thumb_ext FROM media_cleanup_queue
		WHERE ready_at<=now() ORDER BY ready_at,id LIMIT 1000`)
	if err != nil {
		return err
	}
	var failures []error
	for _, item := range pending {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		err := s.runTx(ctx, func(tx pgx.Tx) error {
			if err := claimMedia(ctx, tx, item.Ticket); err != nil {
				if errors.Is(err, board.ErrNotFound) {
					return nil
				}
				return err
			}
			used, err := value[bool](ctx, tx, `SELECT EXISTS (SELECT FROM files WHERE sha256=$1)`, item.SHA256)
			if err != nil || used {
				return err
			}
			return remove(board.File{ID: item.ID, SHA256: item.SHA256, Ext: item.Ext, ThumbExt: item.ThumbExt})
		})
		if err != nil {
			failures = append(failures, err)
		}
	}
	return errors.Join(failures...)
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
		return board.Invalid("This file is banned.")
	}
	return nil
}
