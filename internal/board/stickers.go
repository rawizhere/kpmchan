package board

import "regexp"

var (
	stickerIDPattern   = regexp.MustCompile(`^[A-Za-z0-9_-]{4,64}$`)
	stickerPackPattern = regexp.MustCompile(`^[A-Za-z0-9_]{1,64}$`)
)

// Sticker is one static WebP sticker synced from a Telegram sticker set.
type Sticker struct {
	ID             string `json:"id"`
	Pack           string `json:"pack"`
	Position       int    `json:"-"`
	Emoji          string `json:"emoji"`
	TelegramFileID string `db:"telegram_file_id" json:"-"`
	Width          int    `json:"width"`
	Height         int    `json:"height"`
}

func ValidStickerID(id string) bool { return stickerIDPattern.MatchString(id) }

func ValidStickerPack(pack string) bool { return stickerPackPattern.MatchString(pack) }
