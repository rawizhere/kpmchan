package telegram

import (
	"context"
	"log/slog"

	"github.com/rawizhere/kpmchan/internal/board"
)

// SyncStickers fetches a static WebP sticker set from Telegram, downloads missing files and saves metadata.
func (b *Bot) SyncStickers(ctx context.Context, pack string) (int, error) {
	if !board.ValidStickerPack(pack) {
		return 0, board.Invalid("Некорректное имя стикерпака.")
	}
	var set struct {
		Stickers []attachment `json:"stickers"`
	}
	if err := b.api.call(ctx, "getStickerSet", map[string]any{"name": pack}, &set); err != nil {
		return 0, err
	}
	var synced []board.Sticker
	for _, st := range set.Stickers {
		if st.Animated || st.Video || !board.ValidStickerID(st.UniqueID) {
			continue
		}
		if !b.Library.HasSticker(st.UniqueID) {
			rc, err := b.api.download(ctx, st.FileID)
			if err != nil {
				return len(synced), err
			}
			saveErr := b.Library.SaveSticker(st.UniqueID, rc)
			_ = rc.Close()
			if saveErr != nil {
				return len(synced), saveErr
			}
		}
		w, h := st.Width, st.Height
		if w <= 0 || h <= 0 {
			w, h = 512, 512
		}
		synced = append(synced, board.Sticker{
			ID:             st.UniqueID,
			Pack:           pack,
			Position:       len(synced),
			Emoji:          st.Emoji,
			TelegramFileID: st.FileID,
			Width:          w,
			Height:         h,
		})
	}
	if err := b.Store.ReplaceStickers(ctx, pack, synced); err != nil {
		return 0, err
	}
	slog.InfoContext(ctx, "telegram: synced stickers", "pack", pack, "count", len(synced))
	return len(synced), nil
}

// syncInitialStickers populates the configured pack once on startup if it has not been synced yet.
func (b *Bot) syncInitialStickers(ctx context.Context) {
	settings := b.Store.Settings()
	if !settings.Stickers || settings.StickerPack == "" {
		return
	}
	existing, err := b.Store.Stickers(ctx, settings.StickerPack)
	if err != nil || len(existing) > 0 {
		return
	}
	if _, err := b.SyncStickers(ctx, settings.StickerPack); err != nil && ctx.Err() == nil {
		slog.WarnContext(ctx, "telegram: initial sticker sync failed", "pack", settings.StickerPack, "err", err)
	}
}
