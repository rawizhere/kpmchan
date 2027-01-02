package kpopmaxxing

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

// Legacy2026 is season.json as scripts/export-kpop-2026.py writes it. Pictures are file names in the files folder.
type Legacy2026 struct {
	MinFill  int                   `json:"min_fill"`
	Deadline *time.Time            `json:"deadline"`
	Timezone string                `json:"timezone"`
	Outfits  map[string]OutfitPick `json:"outfits"`
	Events   []string              `json:"events"`
	Forms    []LegacyForm          `json:"forms"`
	Agencies []LegacyAgency        `json:"agencies"`
	Artists  []LegacyArtist        `json:"artists"`
	Idols    []LegacyIdol          `json:"idols"`
	MVs      []LegacyMV            `json:"mvs"`
	Songs    []LegacySong          `json:"songs"`
	Albums   []LegacyAlbum         `json:"albums"`
}

type LegacyForm struct {
	ID       string            `json:"id"`
	State    string            `json:"state"`
	Created  float64           `json:"created"`
	Updated  float64           `json:"updated"`
	Excluded bool              `json:"excluded"`
	Images   map[string]string `json:"images"`
	Poster   string            `json:"poster"`
}

type LegacyAgency struct {
	Name    string `json:"name"`
	Holding string `json:"holding"`
	Logo    string `json:"logo"`
}

type LegacyArtist struct {
	Slug       string `json:"slug"`
	Name       string `json:"name"`
	NameKO     string `json:"name_ko"`
	Fandom     string `json:"fandom"`
	Debut      string `json:"debut"`
	Disbanded  string `json:"disbanded"`
	Parent     string `json:"parent"`
	Agency     string `json:"agency"`
	Popularity *int   `json:"popularity"`
	Photo      string `json:"photo"`
}

type LegacyIdol struct {
	Slug     string   `json:"slug"`
	Stage    string   `json:"stage"`
	Artist   string   `json:"artist"`
	Groups   []string `json:"groups"`
	Real     string   `json:"real"`
	RealKO   string   `json:"real_ko"`
	Birth    string   `json:"birth"`
	HeightCM float64  `json:"height_cm"`
	MBTI     string   `json:"mbti"`
	Debut    string   `json:"debut"`
	Country  string   `json:"country"`
	City     string   `json:"city"`
	Photo    string   `json:"photo"`
}

type LegacyMV struct {
	YouTube string   `json:"youtube"`
	Artist  string   `json:"artist"`
	Title   string   `json:"title"`
	Aliases []string `json:"aliases"`
	Cover   string   `json:"cover"`
}

type LegacySong struct {
	Key         string `json:"key"`
	Artist      string `json:"artist"`
	Name        string `json:"name"`
	URI         string `json:"uri"`
	How         string `json:"how"`
	TrackID     string `json:"track_id"`
	Plays       *int64 `json:"plays"`
	PlaysSource string `json:"plays_source"`
	PlaysDate   string `json:"plays_date"`
}

type LegacyAlbum struct {
	Key    string          `json:"key"`
	URI    string          `json:"uri"`
	How    string          `json:"how"`
	Tracks json.RawMessage `json:"tracks"`
}

// Ballot converts a form. The public ID depends only on the form, so a second import finds the same ballot.
func (lf LegacyForm) Ballot(seasonSlug string) (Ballot, error) {
	if strings.TrimSpace(lf.ID) == "" {
		return Ballot{}, errors.New("legacy form missing id")
	}
	var legacy struct {
		Theme string            `json:"theme"`
		Texts map[string]string `json:"texts"`
		Slots map[string]struct {
			SlotMeta
			Auto any `json:"auto"` // 1 in the old data
		} `json:"slots"`
	}
	if err := json.Unmarshal([]byte(lf.State), &legacy); err != nil {
		return Ballot{}, fmt.Errorf("legacy form %s invalid state JSON: %w", lf.ID, err)
	}
	state := BallotState{Theme: legacy.Theme, Texts: legacy.Texts, Slots: make(map[string]SlotMeta, len(legacy.Slots))}
	if state.Texts == nil {
		state.Texts = make(map[string]string)
	}
	for slot, m := range legacy.Slots {
		m.SlotMeta.Auto = m.Auto == true || m.Auto == 1.0
		state.Slots[slot] = m.SlotMeta
	}
	for _, c := range Build2026Schema().Categories {
		for _, n := range c.Nominations {
			if n.AnswerType != AnswerTypeArtist {
				continue
			}
			for _, key := range AnswerKeys(n) { // the old form took an idol in an artist chart, with the group in a field of its own
				if who, group := state.Texts[key+"-cap"], state.Texts[key+"-group"]; who != "" && group != "" {
					state.Texts[key+"-cap"] = fmt.Sprintf("%s (%s)", strings.TrimSpace(who), strings.TrimSpace(group))
				}
				delete(state.Texts, key+"-group")
			}
		}
	}
	sum := sha256.Sum256([]byte(seasonSlug + ":" + lf.ID))
	return Ballot{ID: hex.EncodeToString(sum[:8]), State: state, Images: lf.Images, Excluded: lf.Excluded}, nil
}

func Build2026Schema() SeasonSchema {
	return SeasonSchema{
		SeasonID:    "2026",
		Slug:        "2026",
		Rev:         1,
		Title:       LocalizedText{En: "kpopmaxxing 2026", Ru: "kpopmaxxing 2026", Ko: "kpopmaxxing 2026"},
		MinFill:     0,
		DefaultLang: "en",
		Layout: LayoutConfig{
			Strategy:   LayoutStrategyClassic2026,
			Width:      6000,
			Height:     3000,
			Padding:    120,
			Radius:     33,
			LeftWidth:  1867,
			HeaderTop:  494,
			SideWidth:  500,
			CoverSize:  350,
			RightCols:  9,
			RightRows:  4,
			AuthorHead: LocalizedText{En: "BALLOT AUTHOR", Ru: "АВТОР АНКЕТЫ", Ko: "작성자"},
		},
		Themes: []Theme{
			{Slug: "neon", Name: LocalizedText{En: "Neon", Ru: "Неон", Ko: "네온"}, BG: "#0E0B14", BG2: "#190C2E", Card: "#1A1424", Card2: "#2A2138", FG: "#FFFFFF", Muted: "#C9BFD8", Acc: "#FF5CA8", Acc2: "#00F0FF", Border: "rgba(255,92,168,.65)", Shade: "rgba(8,5,12,.72)"},
			{Slug: "bubblegum", Name: LocalizedText{En: "Bubblegum", Ru: "Бабблгам", Ko: "버블검"}, BG: "#FFD3EA", BG2: "#FFE7F4", Card: "#FFFFFF", Card2: "#FFE1F0", FG: "#3D0F2E", Muted: "#8A4A72", Acc: "#FF3D9A", Acc2: "#8A4DFF", Border: "#FFFFFF", Shade: "rgba(61,15,46,.7)", Light: true},
			{Slug: "gold", Name: LocalizedText{En: "Black Gold", Ru: "Чёрное золото", Ko: "블랙 골드"}, BG: "#0B0B0A", BG2: "#16130D", Card: "#17150F", Card2: "#25211A", FG: "#F5E9CC", Muted: "#BFAE88", Acc: "#D4AF37", Acc2: "#F7E7A1", Border: "rgba(212,175,55,.7)", Shade: "rgba(5,4,2,.75)"},
		},
		Music: MusicConfig{TopLimit: 100},
		Categories: []Category{
			{
				Slug: "releases",
				Name: LocalizedText{En: "Releases", Ru: "Релизы", Ko: "발매"},
				Nominations: []Nomination{
					{Slug: "albums", Title: LocalizedText{En: "Albums of the Year", Ru: "Альбомы года", Ko: "올해의 앨범"}, Placeholder: LocalizedText{En: "album", Ru: "альбом", Ko: "앨범"}, AnswerType: AnswerTypeRelease, LayoutKind: LayoutCovers, SlotsCount: 5, Weight: 100, Sentiment: SentimentPositive, ScoreRole: ScoreRoleAlbumChart, IsChart: true, DetailsGroup: "music", SlidePreset: PresetHeroBars, Enabled: true},
					{Slug: "titles", Title: LocalizedText{En: "Title Tracks of the Year", Ru: "Заглавки года", Ko: "올해의 타이틀곡"}, Placeholder: LocalizedText{En: "track", Ru: "трек", Ko: "트랙"}, AnswerType: AnswerTypeRelease, LayoutKind: LayoutCovers, SlotsCount: 5, Weight: 50, Sentiment: SentimentPositive, ScoreRole: ScoreRoleTitleChart, IsChart: true, DetailsGroup: "music", SlidePreset: PresetVinyl, Enabled: true},
					{Slug: "mvs", Title: LocalizedText{En: "Music Videos of the Year", Ru: "Клипы года", Ko: "올해의 뮤직비디오"}, Placeholder: LocalizedText{En: "track", Ru: "трек", Ko: "트랙"}, AnswerType: AnswerTypeRelease, LayoutKind: LayoutCovers, SlotsCount: 5, Weight: 50, Sentiment: SentimentPositive, ScoreRole: ScoreRoleMVChart, IsChart: true, DetailsGroup: "music", SlidePreset: PresetGrid6, Enabled: true},
					{Slug: "tracks", Title: LocalizedText{En: "Best Tracks", Ru: "Лучшие треки", Ko: "베스트 트랙"}, Placeholder: LocalizedText{En: "track", Ru: "трек", Ko: "트랙"}, AnswerType: AnswerTypeRelease, LayoutKind: LayoutTracks, SlotsCount: 12, Weight: 10, Sentiment: SentimentPositive, ScoreRole: ScoreRoleTrackChart, IsChart: true, DetailsGroup: "music", SlidePreset: PresetSideHero, Enabled: true},
					{Slug: "choreo", Title: LocalizedText{En: "Choreography of the Year", Ru: "Хореография года", Ko: "올해의 안무"}, Placeholder: LocalizedText{En: "track", Ru: "трек", Ko: "트랙"}, AnswerType: AnswerTypeRelease, LayoutKind: LayoutCard, SlotsCount: 1, Weight: 25, Sentiment: SentimentPositive, DetailsGroup: "music", SlidePreset: PresetPodium, Enabled: true},
					{Slug: "outfit", Title: LocalizedText{En: "Outfit of the Year", Ru: "Аутфит года", Ko: "올해의 착장"}, Placeholder: LocalizedText{En: "who / where", Ru: "чей / где", Ko: "누구 / 어디"}, AnswerType: AnswerTypeText, LayoutKind: LayoutCard, SlotsCount: 1, Narrow: true, Weight: 0, Sentiment: SentimentNeutral, ScoreRole: ScoreRoleFeaturedOut, DetailsGroup: "community", SlidePreset: PresetBoard, Enabled: true},
				},
			},
			{
				Slug: "artists",
				Name: LocalizedText{En: "Artists", Ru: "Артисты", Ko: "아티스트"},
				Nominations: []Nomination{
					{Slug: "idol", Title: LocalizedText{En: "Idol of the Year", Ru: "Айдолка года", Ko: "올해의 아이돌"}, Placeholder: LocalizedText{En: "name", Ru: "имя", Ko: "이름"}, AnswerType: AnswerTypeIdol, LayoutKind: LayoutHero, SlotsCount: 1, Weight: 100, Sentiment: SentimentPositive, DetailsGroup: "people", SlidePreset: PresetHeroIdol, Enabled: true},
					{Slug: "group", Title: LocalizedText{En: "Group of the Year", Ru: "Группа года", Ko: "올해의 그룹"}, Placeholder: LocalizedText{En: "artist", Ru: "исполнитель", Ko: "아티스트"}, AnswerType: AnswerTypeArtist, LayoutKind: LayoutWide, SlotsCount: 1, Weight: 100, Sentiment: SentimentPositive, DetailsGroup: "artists", SlidePreset: PresetPodium, Enabled: true},
					{Slug: "solo", Title: LocalizedText{En: "Solo of the Year", Ru: "Соло года", Ko: "올해의 솔로"}, Placeholder: LocalizedText{En: "artist", Ru: "исполнитель", Ko: "아티스트"}, AnswerType: AnswerTypeArtist, LayoutKind: LayoutCard, SlotsCount: 1, Weight: 100, Sentiment: SentimentPositive, DetailsGroup: "artists", Enabled: true},
					{Slug: "debut", Title: LocalizedText{En: "Debut of the Year", Ru: "Дебют года", Ko: "올해의 데뷔"}, Placeholder: LocalizedText{En: "artist", Ru: "исполнитель", Ko: "아티스트"}, AnswerType: AnswerTypeArtist, LayoutKind: LayoutCard, SlotsCount: 1, Weight: 50, Sentiment: SentimentPositive, DetailsGroup: "artists", Enabled: true},
					{Slug: "rookie", Title: LocalizedText{En: "Rookie of the Year", Ru: "Открытие года", Ko: "올해의 신인"}, Placeholder: LocalizedText{En: "artist", Ru: "исполнитель", Ko: "아티스트"}, AnswerType: AnswerTypeArtist, LayoutKind: LayoutCard, SlotsCount: 1, Weight: 50, Sentiment: SentimentPositive, DetailsGroup: "artists", Enabled: true},
					{Slug: "nugu", Title: LocalizedText{En: "Nugu of the Year", Ru: "Нугу года", Ko: "올해의 숨은 보석"}, Placeholder: LocalizedText{En: "artist", Ru: "исполнитель", Ko: "아티스트"}, AnswerType: AnswerTypeArtist, LayoutKind: LayoutCard, SlotsCount: 1, Weight: 10, Sentiment: SentimentPositive, DetailsGroup: "artists", Enabled: true},
				},
			},
			{
				Slug: "girls",
				Name: LocalizedText{En: "Superlatives", Ru: "Самая-самая", Ko: "최고의"},
				Nominations: []Nomination{
					{Slug: "prettiest", Title: LocalizedText{En: "Prettiest", Ru: "Самая красиви", Ko: "가장 예쁜"}, Placeholder: LocalizedText{En: "name", Ru: "имя", Ko: "이름"}, AnswerType: AnswerTypeIdol, LayoutKind: LayoutCard, SlotsCount: 1, Weight: 25, Sentiment: SentimentPositive, DetailsGroup: "people", Enabled: true},
					{Slug: "cutest", Title: LocalizedText{En: "Cutest", Ru: "Самая мили", Ko: "가장 귀여운"}, Placeholder: LocalizedText{En: "name", Ru: "имя", Ko: "이름"}, AnswerType: AnswerTypeIdol, LayoutKind: LayoutCard, SlotsCount: 1, Weight: 25, Sentiment: SentimentPositive, DetailsGroup: "people", Enabled: true},
					{Slug: "horniest", Title: LocalizedText{En: "Horniest", Ru: "Самая хорни", Ko: "가장 섹시한"}, Placeholder: LocalizedText{En: "name", Ru: "имя", Ko: "이름"}, AnswerType: AnswerTypeIdol, LayoutKind: LayoutCard, SlotsCount: 1, Weight: 25, Sentiment: SentimentPositive, DetailsGroup: "people", Enabled: true},
					{Slug: "sluttiest", Title: LocalizedText{En: "Boldest", Ru: "Самая бляди", Ko: "가장 과감한"}, Placeholder: LocalizedText{En: "name", Ru: "имя", Ko: "이름"}, AnswerType: AnswerTypeIdol, LayoutKind: LayoutCard, SlotsCount: 1, Weight: 25, Sentiment: SentimentPositive, DetailsGroup: "people", Enabled: true},
				},
			},
			{
				Slug: "personal",
				Name: LocalizedText{En: "My Girls", Ru: "Мои девочки", Ko: "내 최애"},
				Nominations: []Nomination{
					{Slug: "biases", Title: LocalizedText{En: "Favorite Biases", Ru: "Любимые биаски", Ko: "최애 멤버"}, Placeholder: LocalizedText{En: "name", Ru: "имя", Ko: "이름"}, AnswerType: AnswerTypeIdol, LayoutKind: LayoutGroup, SlotsCount: 3, Weight: 50, Sentiment: SentimentPositive, DetailsGroup: "people", SlidePreset: PresetBias, Enabled: true},
					{Slug: "maknae", Title: LocalizedText{En: "Maknae of the Year", Ru: "Макнэ года", Ko: "올해의 막내"}, Placeholder: LocalizedText{En: "name", Ru: "имя", Ko: "이름"}, AnswerType: AnswerTypeIdol, LayoutKind: LayoutCard, SlotsCount: 1, Weight: 25, Sentiment: SentimentPositive, DetailsGroup: "people", Enabled: true},
				},
			},
			{
				Slug: "titles-cat",
				Name: LocalizedText{En: "Titles", Ru: "Звания", Ko: "타이틀"},
				Nominations: []Nomination{
					{Slug: "stage-queen", Title: LocalizedText{En: "Stage Queen", Ru: "Queen сцены", Ko: "무대 퀸"}, Placeholder: LocalizedText{En: "name", Ru: "имя", Ko: "이름"}, AnswerType: AnswerTypeIdol, LayoutKind: LayoutCard, SlotsCount: 1, Weight: 25, Sentiment: SentimentPositive, DetailsGroup: "people", Enabled: true},
					{Slug: "tiktok-queen", Title: LocalizedText{En: "TikTok Queen", Ru: "Queen тиктока", Ko: "틱톡 퀸"}, Placeholder: LocalizedText{En: "name", Ru: "имя", Ko: "이름"}, AnswerType: AnswerTypeIdol, LayoutKind: LayoutCard, SlotsCount: 1, Weight: 25, Sentiment: SentimentPositive, DetailsGroup: "people", Enabled: true},
					{Slug: "bully", Title: LocalizedText{En: "Bully of the Year", Ru: "Булли года", Ko: "올해의 불리"}, Placeholder: LocalizedText{En: "name", Ru: "имя", Ko: "이름"}, AnswerType: AnswerTypeIdol, LayoutKind: LayoutCard, SlotsCount: 1, Weight: 25, Sentiment: SentimentPositive, DetailsGroup: "people", Enabled: true},
					{Slug: "chat-wife", Title: LocalizedText{En: "Chat Wife", Ru: "Жена чата", Ko: "채팅방 아내"}, Placeholder: LocalizedText{En: "name", Ru: "имя", Ko: "이름"}, AnswerType: AnswerTypeIdol, LayoutKind: LayoutCard, SlotsCount: 1, Weight: 25, Sentiment: SentimentPositive, DetailsGroup: "people", Enabled: true},
				},
			},
			{
				Slug: "skills",
				Name: LocalizedText{En: "Skills", Ru: "Скиллы", Ko: "실력"},
				Nominations: []Nomination{
					{Slug: "visual", Title: LocalizedText{En: "Best Visual", Ru: "Лучший визуал", Ko: "베스트 비주얼"}, Placeholder: LocalizedText{En: "name", Ru: "имя", Ko: "이름"}, AnswerType: AnswerTypeIdol, LayoutKind: LayoutCard, SlotsCount: 1, Weight: 25, Sentiment: SentimentPositive, DetailsGroup: "people", Enabled: true},
					{Slug: "vocal", Title: LocalizedText{En: "Best Vocal", Ru: "Лучший вокал", Ko: "베스트 보컬"}, Placeholder: LocalizedText{En: "name", Ru: "имя", Ko: "이름"}, AnswerType: AnswerTypeIdol, LayoutKind: LayoutCard, SlotsCount: 1, Weight: 25, Sentiment: SentimentPositive, DetailsGroup: "people", Enabled: true},
					{Slug: "dance", Title: LocalizedText{En: "Best Dance", Ru: "Лучшие танцы", Ko: "베스트 댄스"}, Placeholder: LocalizedText{En: "name", Ru: "имя", Ko: "이름"}, AnswerType: AnswerTypeIdol, LayoutKind: LayoutCard, SlotsCount: 1, Weight: 25, Sentiment: SentimentPositive, DetailsGroup: "people", Enabled: true},
				},
			},
			{
				Slug: "industry",
				Name: LocalizedText{En: "Industry", Ru: "Индустрия", Ko: "업계"},
				Nominations: []Nomination{
					{Slug: "agency-best", Title: LocalizedText{En: "Best Agency", Ru: "Лучшее агентство", Ko: "최고의 소속사"}, Placeholder: LocalizedText{En: "agency", Ru: "агентство", Ko: "소속사"}, AnswerType: AnswerTypeAgency, LayoutKind: LayoutCard, SlotsCount: 1, Weight: 0, Sentiment: SentimentNeutral, DetailsGroup: "industry", Enabled: true},
					{Slug: "agency-worst", Title: LocalizedText{En: "Worst Agency", Ru: "Худшее агентство", Ko: "최악의 소속사"}, Placeholder: LocalizedText{En: "agency", Ru: "агентство", Ko: "소속사"}, AnswerType: AnswerTypeAgency, LayoutKind: LayoutCard, SlotsCount: 1, Weight: 0, Sentiment: SentimentNeutral, DetailsGroup: "industry", Enabled: true},
					{Slug: "fandom", Title: LocalizedText{En: "Fandom of the Year", Ru: "Фандом года", Ko: "올해의 팬덤"}, Placeholder: LocalizedText{En: "free text", Ru: "произвольный текст", Ko: "자유 입력"}, AnswerType: AnswerTypeText, LayoutKind: LayoutCard, SlotsCount: 1, Weight: 0, Sentiment: SentimentNeutral, DetailsGroup: "community", Enabled: true},
				},
			},
			{
				Slug: "results",
				Name: LocalizedText{En: "Year Results", Ru: "Итоги года", Ko: "올해의 결산"},
				Nominations: []Nomination{
					{Slug: "event", Title: LocalizedText{En: "Event of the Year", Ru: "Событие года", Ko: "올해의 사건"}, Placeholder: LocalizedText{En: "what", Ru: "что", Ko: "무엇"}, AnswerType: AnswerTypeText, LayoutKind: LayoutWide, SlotsCount: 1, Weight: 0, Sentiment: SentimentNeutral, ScoreRole: ScoreRoleTimeline, DetailsGroup: "community", Enabled: true},
					{Slug: "loss", Title: LocalizedText{En: "Loss of the Year", Ru: "Потеря года", Ko: "올해의 손실"}, Placeholder: LocalizedText{En: "artist", Ru: "исполнитель", Ko: "아티스트"}, AnswerType: AnswerTypeArtist, LayoutKind: LayoutCard, SlotsCount: 1, HasNote: true, Weight: 0, Sentiment: SentimentNegative, DetailsGroup: "lowlights", Enabled: true},
					{Slug: "shame-year", Title: LocalizedText{En: "Shame of the Year", Ru: "Позор года", Ko: "올해의 망신"}, Placeholder: LocalizedText{En: "artist", Ru: "исполнитель", Ko: "아티스트"}, AnswerType: AnswerTypeArtist, LayoutKind: LayoutCard, SlotsCount: 1, HasNote: true, Weight: 0, Sentiment: SentimentNegative, DetailsGroup: "lowlights", Enabled: true},
					{Slug: "flop", Title: LocalizedText{En: "Flop of the Year", Ru: "Флоп года", Ko: "올해의 플롭"}, Placeholder: LocalizedText{En: "artist", Ru: "исполнитель", Ko: "아티스트"}, AnswerType: AnswerTypeArtist, LayoutKind: LayoutCard, SlotsCount: 1, HasNote: true, Weight: 0, Sentiment: SentimentNegative, DetailsGroup: "lowlights", Enabled: true},
				},
			},
			{
				Slug: "confess",
				Name: LocalizedText{En: "Confessions", Ru: "Признания", Ko: "고백"},
				Nominations: []Nomination{
					{Slug: "shame", Title: LocalizedText{En: "Guilty Pleasure", Ru: "Стыдно, но слушаю", Ko: "부끄럽지만 듣는"}, Placeholder: LocalizedText{En: "artist", Ru: "исполнитель", Ko: "아티스트"}, AnswerType: AnswerTypeArtist, LayoutKind: LayoutCard, SlotsCount: 1, Weight: 10, Sentiment: SentimentPositive, DetailsGroup: "confess", Enabled: true},
					{Slug: "no-shame", Title: LocalizedText{En: "Proudly Listening", Ru: "Не стыдно и слушаю", Ko: "당당하게 듣는"}, Placeholder: LocalizedText{En: "artist", Ru: "исполнитель", Ko: "아티스트"}, AnswerType: AnswerTypeArtist, LayoutKind: LayoutCard, SlotsCount: 1, Weight: 10, Sentiment: SentimentPositive, DetailsGroup: "confess", Enabled: true},
					{Slug: "hate-love", Title: LocalizedText{En: "Hated Then Loved", Ru: "Раньше хейтил, но полюбил", Ko: "싫어했지만 좋아진"}, Placeholder: LocalizedText{En: "artist", Ru: "исполнитель", Ko: "아티스트"}, AnswerType: AnswerTypeArtist, LayoutKind: LayoutCard, SlotsCount: 1, Weight: 10, Sentiment: SentimentPositive, DetailsGroup: "confess", Enabled: true},
				},
			},
		},
	}
}
