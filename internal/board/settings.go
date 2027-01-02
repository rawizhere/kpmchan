package board

import (
	"encoding/json"
	"fmt"
	"maps"
	"reflect"
	"slices"
	"strconv"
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
	Polls             bool         `json:"polls"`
	Posting           bool         `json:"posting"`
	MaskMentions      bool         `json:"mask_mentions"`
	Names             bool         `json:"names"`
	Icons             bool         `json:"icons"`
	Stickers          bool         `json:"stickers"`
	StickerPack       string       `json:"sticker_pack"`
	Captcha           bool         `json:"captcha"`
	AdaptiveCaptcha   bool         `json:"adaptive_captcha"`
	PassCredits       int          `json:"pass_credits"`
	PassHours         int          `json:"pass_hours"`
	ThreadInterval    int          `json:"thread_interval"`
	ReplyLimit        bool         `json:"reply_limit"`
	Uploads           bool         `json:"uploads"`
	URLUploads        bool         `json:"url_uploads"`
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
	RoomQueueLimit    int          `json:"room_queue_limit"`
	RoomPlaylists     bool         `json:"room_playlists"`
	YouTubeNoCookie   bool         `json:"youtube_nocookie"`
	RoomHours         int          `json:"room_hours"`
	Telegram          TelegramMode `json:"telegram"`
	ReleaseSettings
	KpopSettings
}

type ReleaseSettings struct {
	Releases          bool `json:"releases"`
	ReleasesHome      bool `json:"releases_home"`
	ReleaseCovers     bool `json:"release_covers"`
	ReleaseNewArtists bool `json:"release_new_artists"`
	ReleaseHours      int  `json:"release_hours"`
}

type KpopSettings struct {
	Kpopmaxxing     bool `json:"kpopmaxxing"`
	KpopmaxxingHome bool `json:"kpopmaxxing_home"`
	KpopSyncEnabled bool `json:"kpop_sync_enabled"`
	KpopSyncHours   int  `json:"kpop_sync_hours"`
	KpopPlaysHours  int  `json:"kpop_plays_hours"`
}

func DefaultSettings() Settings {
	return Settings{
		TelegramPreviews: true, Players: true, Search: true, ChatFeed: true, Reactions: true, ChatReactions: true, Posting: true, Names: true, MaskMentions: true, Icons: true, Stickers: true, StickerPack: "pawsoff", Captcha: true, AdaptiveCaptcha: true, PassCredits: 100, PassHours: 24, ThreadInterval: 60, ReplyLimit: true,
		Uploads: true, AudioVideo: true, MaxFileMB: 40, TelegramMaxFileMB: 300,
		MaxImageSide: 2560, ImageQuality: 85, MaxVideoSide: 1280,
		Live: true, ThreadTail: 100, RoomQueueLimit: 3, RoomHours: 7 * 24, Telegram: TelegramOn,
		ReleaseSettings: ReleaseSettings{ReleasesHome: true, ReleaseCovers: true, ReleaseNewArtists: true, ReleaseHours: 6},
		KpopSettings:    KpopSettings{KpopSyncHours: 24, KpopPlaysHours: 24},
	}
}

func (s Settings) Adaptive() bool { return s.Captcha && s.AdaptiveCaptcha }

// Range is the allowed span of a number. The admin form and Validate share it.
type Range struct {
	name      string
	Low, High int
}

var settingRanges = map[string]Range{
	"pass_credits":         {"Replies per captcha", 10, 1000},
	"pass_hours":           {"Captcha lifetime in hours", 1, 168},
	"thread_interval":      {"Pause between threads", 0, 3600},
	"thread_tail":          {"Replies on a thread page", 10, 1000},
	"room_queue_limit":     {"Queued videos per person in a room", 0, RoomPlaylistLimit},
	"room_hours":           {"Hours before a room is archived", 1, 720},
	"max_file_mb":          {"File size", 1, 90},
	"telegram_max_file_mb": {"Telegram file size", 1, 2000},
	"max_image_side":       {"Image side", 640, 8000},
	"image_quality":        {"JPEG quality", 50, 95},
	"max_video_side":       {"Video side", 480, 3840},
	"release_hours":        {"Hours between release checks", 1, 168},
	"kpop_sync_hours":      {"Hours between kpop catalog syncs", 1, 168},
	"kpop_plays_hours":     {"Hours between track play checks", 1, 168},
}

// SettingRange looks a number up by its JSON name.
func SettingRange(key string) Range { return settingRanges[key] }

// ReadForm fills the fields of a settings struct from inputs named like their JSON keys. Embedded groups have forms of their own.
func ReadForm(get func(string) string, into any) {
	v := reflect.ValueOf(into).Elem()
	for i := range v.NumField() {
		key, field := v.Type().Field(i).Tag.Get("json"), v.Field(i)
		if key == "" {
			continue
		}
		text := NormalizeLine(get(key))
		switch field.Kind() {
		case reflect.Bool:
			field.SetBool(text == "1")
		case reflect.Int:
			n, err := strconv.Atoi(text)
			if err != nil {
				n = -1
			}
			field.SetInt(int64(n))
		case reflect.String:
			field.SetString(text)
		}
	}
}

func (s Settings) Validate() error {
	fields := s.fields()
	for _, key := range slices.Sorted(maps.Keys(settingRanges)) {
		rule := settingRanges[key]
		if n, _ := fields[key].(float64); int(n) < rule.Low || int(n) > rule.High {
			return Invalid(fmt.Sprintf("%s: from %d to %d.", rule.name, rule.Low, rule.High))
		}
	}
	if !slices.Contains([]TelegramMode{TelegramOn, TelegramPause, TelegramOff}, s.Telegram) {
		return Invalid("Unknown Telegram mode.")
	}
	if s.StickerPack != "" && !ValidStickerPack(s.StickerPack) {
		return Invalid("The sticker pack name can have only Latin letters, digits and _.")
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
