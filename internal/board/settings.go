package board

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
)

// TelegramMode switches the whole integration.
type TelegramMode string

const (
	TelegramOn    TelegramMode = "on"
	TelegramPause TelegramMode = "pause"
	TelegramOff   TelegramMode = "off"
)

// Settings are the site-wide switches an admin changes without a restart.
type Settings struct {
	TelegramPreviews  bool         `json:"telegram_previews"`
	Players           bool         `json:"players"`
	Search            bool         `json:"search"`
	ChatFeed          bool         `json:"chat_feed"`
	Reactions         bool         `json:"reactions"`
	ChatReactions     bool         `json:"chat_reactions"`
	Posting           bool         `json:"posting"`
	MaskMentions      bool         `json:"mask_mentions"`
	Names             bool         `json:"names"`
	Icons             bool         `json:"icons"`
	Stickers          bool         `json:"stickers"`
	StickerPack       string       `json:"sticker_pack"`
	Captcha           bool         `json:"captcha"`
	PassCredits       int          `json:"pass_credits"`
	ThreadInterval    int          `json:"thread_interval"`
	ReplyInterval     int          `json:"reply_interval"`
	Uploads           bool         `json:"uploads"`
	AudioVideo        bool         `json:"audio_video"`
	MaxFileMB         int          `json:"max_file_mb"`
	TelegramMaxFileMB int          `json:"telegram_max_file_mb"`
	SimilarBans       bool         `json:"similar_bans"`
	CompressImages    bool         `json:"compress_images"`
	MaxImageSide      int          `json:"max_image_side"`
	ImageQuality      int          `json:"image_quality"`
	CompressVideo     bool         `json:"compress_video"`
	MaxVideoSide      int          `json:"max_video_side"`
	Live              bool         `json:"live"`
	ThreadTail        int          `json:"thread_tail"`
	Rooms             bool         `json:"rooms"`
	RoomHours         int          `json:"room_hours"`
	Telegram          TelegramMode `json:"telegram"`
	ReleaseSettings
}

type ReleaseSettings struct {
	Releases          bool `json:"releases"`
	ReleasesHome      bool `json:"releases_home"`
	ReleaseCovers     bool `json:"release_covers"`
	ReleaseNewArtists bool `json:"release_new_artists"`
	ReleaseHours      int  `json:"release_hours"`
}

func DefaultSettings() Settings {
	return Settings{
		TelegramPreviews: true, Players: true, Search: true, ChatFeed: true, Reactions: true, ChatReactions: true, Posting: true, Names: true, MaskMentions: true, Icons: true, Stickers: true, StickerPack: "pawsoff", Captcha: true, PassCredits: 20, ThreadInterval: 60, ReplyInterval: 5,
		Uploads: true, AudioVideo: true, MaxFileMB: 40, TelegramMaxFileMB: 300,
		MaxImageSide: 2560, ImageQuality: 85, MaxVideoSide: 1280,
		Live: true, ThreadTail: 100, RoomHours: 24, Telegram: TelegramOn,
		ReleaseSettings: ReleaseSettings{ReleasesHome: true, ReleaseCovers: true, ReleaseNewArtists: true, ReleaseHours: 6},
	}
}

func (s Settings) Validate() error {
	for _, rule := range []struct {
		name             string
		value, low, high int
	}{
		{"Ответов на одну капчу", s.PassCredits, 10, 1000},
		{"Пауза между тредами", s.ThreadInterval, 0, 3600},
		{"Пауза между ответами", s.ReplyInterval, 0, 3600},
		{"Ответов на странице треда", s.ThreadTail, 10, 1000},
		{"Часов до удаления пустой комнаты", s.RoomHours, 1, 720},
		{"Размер файла", s.MaxFileMB, 1, 90},
		{"Размер файла из Telegram", s.TelegramMaxFileMB, 1, 2000},
		{"Сторона картинки", s.MaxImageSide, 640, 8000},
		{"Качество JPEG", s.ImageQuality, 50, 95},
		{"Сторона видео", s.MaxVideoSide, 480, 3840},
		{"Часов между проверками релизов", s.ReleaseHours, 1, 168},
	} {
		if rule.value < rule.low || rule.value > rule.high {
			return Invalid(fmt.Sprintf("%s: от %d до %d.", rule.name, rule.low, rule.high))
		}
	}
	if !slices.Contains([]TelegramMode{TelegramOn, TelegramPause, TelegramOff}, s.Telegram) {
		return Invalid("Нет такого режима Telegram.")
	}
	if s.StickerPack != "" && !ValidStickerPack(s.StickerPack) {
		return Invalid("Имя стикерпака: только латинские буквы, цифры и _.")
	}
	return nil
}

// Changes lists what differs from old, for the moderation log.
func (s Settings) Changes(old Settings) string {
	before, after := old.fields(), s.fields()
	var out []string
	for name, value := range after {
		if before[name] != value {
			out = append(out, fmt.Sprintf("%s: %v → %v", name, before[name], value))
		}
	}
	slices.Sort(out)
	return strings.Join(out, ", ")
}

func (s Settings) fields() map[string]any {
	raw, _ := json.Marshal(s)
	out := map[string]any{}
	_ = json.Unmarshal(raw, &out)
	return out
}
