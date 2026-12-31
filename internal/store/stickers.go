package store

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/rawizhere/pabochan/internal/board"
)

const stickerColumns = `id, pack, position, emoji, telegram_file_id, width, height`

// Stickers returns every sticker in a synced pack in pack order.
func (s *Store) Stickers(ctx context.Context, pack string) ([]board.Sticker, error) {
	if pack == "" {
		return nil, nil
	}
	return list[board.Sticker](ctx, s.pool, `SELECT `+stickerColumns+` FROM stickers WHERE pack = $1 ORDER BY position`, pack)
}

// Sticker looks up one sticker by its Telegram file_unique_id.
func (s *Store) Sticker(ctx context.Context, id string) (board.Sticker, error) {
	if !board.ValidStickerID(id) {
		return board.Sticker{}, board.ErrNotFound
	}
	return one[board.Sticker](ctx, s.pool, `SELECT `+stickerColumns+` FROM stickers WHERE id = $1`, id)
}

// ReplaceStickers updates the stored metadata for one sticker pack atomically.
func (s *Store) ReplaceStickers(ctx context.Context, pack string, stickers []board.Sticker) error {
	return s.runTx(ctx, func(tx pgx.Tx) error {
		var batch pgx.Batch
		ids := make([]string, len(stickers))
		for i, st := range stickers {
			ids[i] = st.ID
			batch.Queue(`INSERT INTO stickers (id, pack, position, emoji, telegram_file_id, width, height)
				VALUES ($1, $2, $3, $4, $5, $6, $7)
				ON CONFLICT (id) DO UPDATE SET
					pack = excluded.pack,
					position = excluded.position,
					emoji = excluded.emoji,
					telegram_file_id = excluded.telegram_file_id,
					width = excluded.width,
					height = excluded.height`,
				st.ID, pack, i, st.Emoji, st.TelegramFileID, st.Width, st.Height)
		}
		batch.Queue(`UPDATE stickers SET pack = '' WHERE pack = $1 AND NOT (id = ANY($2))`, pack, ids)
		return tx.SendBatch(ctx, &batch).Close()
	})
}

// ActiveSticker limits new posts to the selected pack while older copies remain deliverable.
func (s *Store) ActiveSticker(ctx context.Context, id string) (board.Sticker, error) {
	settings := s.Settings()
	if !settings.Stickers || settings.StickerPack == "" {
		return board.Sticker{}, board.ErrNotFound
	}
	st, err := s.Sticker(ctx, id)
	if err == nil && st.Pack != settings.StickerPack {
		return board.Sticker{}, board.ErrNotFound
	}
	return st, err
}
