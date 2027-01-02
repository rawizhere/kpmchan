package kpopmaxxing

import (
	"errors"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"
)

// LocalizedText holds EN (required), RU, and KO strings for a schema field.
type LocalizedText struct {
	En string `json:"en"`
	Ru string `json:"ru,omitempty"`
	Ko string `json:"ko,omitempty"`
}

// Resolve returns the text for lang, falling back to English then any non-empty value.
func (t LocalizedText) Resolve(lang string) string {
	switch strings.ToLower(strings.TrimSpace(lang)) {
	case "ru":
		if strings.TrimSpace(t.Ru) != "" {
			return t.Ru
		}
	case "ko":
		if strings.TrimSpace(t.Ko) != "" {
			return t.Ko
		}
	case "en":
		if strings.TrimSpace(t.En) != "" {
			return t.En
		}
	}
	if strings.TrimSpace(t.En) != "" {
		return t.En
	}
	if strings.TrimSpace(t.Ru) != "" {
		return t.Ru
	}
	return t.Ko
}

// AnswerType defines how a nomination answer is parsed and credited.
type AnswerType string

const (
	AnswerTypeRelease AnswerType = "release"
	AnswerTypeArtist  AnswerType = "artist"
	AnswerTypeIdol    AnswerType = "idol"
	AnswerTypeAgency  AnswerType = "agency"
	AnswerTypeText    AnswerType = "text"
)

// Sentiment controls whether a nomination counts toward positive artist totals and matches.
type Sentiment string

const (
	SentimentPositive Sentiment = "positive"
	SentimentNeutral  Sentiment = "neutral"
	SentimentNegative Sentiment = "negative"
)

// LayoutKind defines how a nomination renders on the poster canvas.
type LayoutKind string

const (
	LayoutCovers LayoutKind = "covers"
	LayoutTracks LayoutKind = "tracks"
	LayoutHero   LayoutKind = "hero"
	LayoutWide   LayoutKind = "wide"
	LayoutGroup  LayoutKind = "group"
	LayoutCard   LayoutKind = "card"
)

// ScoreRole marks special scoring behavior without naming season-specific slugs.
type ScoreRole string

const (
	ScoreRoleNone        ScoreRole = ""
	ScoreRoleAlbumChart  ScoreRole = "album_chart"
	ScoreRoleTitleChart  ScoreRole = "title_chart"
	ScoreRoleMVChart     ScoreRole = "mv_chart"
	ScoreRoleTrackChart  ScoreRole = "track_chart"
	ScoreRoleFeaturedOut ScoreRole = "featured_pick"
	ScoreRoleTimeline    ScoreRole = "timeline_pick"
)

type SeasonStatus string

const (
	StatusDraft     SeasonStatus = "draft"
	StatusOpen      SeasonStatus = "open"
	StatusClosed    SeasonStatus = "closed"
	StatusPublished SeasonStatus = "published"
	StatusArchived  SeasonStatus = "archived"
)

type LayoutStrategy string

const (
	LayoutStrategyGridFlow    LayoutStrategy = "grid_flow"
	LayoutStrategyClassic2026 LayoutStrategy = "classic_2026"
)

type Theme struct {
	Slug   string        `json:"slug"`
	Name   LocalizedText `json:"name"`
	BG     string        `json:"bg"`
	BG2    string        `json:"bg2"`
	Card   string        `json:"card"`
	Card2  string        `json:"card2"`
	FG     string        `json:"fg"`
	Muted  string        `json:"muted"`
	Acc    string        `json:"acc"`
	Acc2   string        `json:"acc2"`
	Border string        `json:"border"`
	Shade  string        `json:"shade"`
	Light  bool          `json:"light,omitempty"`
}

type Nomination struct {
	Slug         string         `json:"slug"`
	Title        LocalizedText  `json:"title"`
	ShortTitle   LocalizedText  `json:"short_title,omitempty"`
	Placeholder  LocalizedText  `json:"placeholder,omitempty"`
	AnswerType   AnswerType     `json:"answer_type"`
	LayoutKind   LayoutKind     `json:"layout_kind"`
	SlotsCount   int            `json:"slots_count"`
	Narrow       bool           `json:"narrow,omitempty"`
	HasNote      bool           `json:"has_note,omitempty"`
	Weight       int            `json:"weight"`
	Sentiment    Sentiment      `json:"sentiment"`
	ScoreRole    ScoreRole      `json:"score_role,omitempty"`
	IsChart      bool           `json:"is_chart,omitempty"`
	DetailsGroup string         `json:"details_group,omitempty"`
	SlidePreset  string         `json:"slide_preset,omitempty"`
	SlideOptions map[string]any `json:"slide_options,omitempty"`
	Enabled      bool           `json:"enabled"`
}

// Category groups related nominations on the poster and ballot form.
type Category struct {
	Slug        string        `json:"slug"`
	Name        LocalizedText `json:"name"`
	LayoutKind  string        `json:"layout_kind,omitempty"`
	Nominations []Nomination  `json:"nominations"`
}

type LayoutConfig struct {
	Strategy   LayoutStrategy `json:"strategy"`
	Width      int            `json:"width,omitempty"`
	Height     int            `json:"height,omitempty"`
	Padding    int            `json:"padding,omitempty"`
	Gap        int            `json:"gap,omitempty"`
	RightCols  int            `json:"right_cols,omitempty"`
	RightRows  int            `json:"right_rows,omitempty"`
	LeftWidth  int            `json:"left_width,omitempty"`
	HeaderTop  int            `json:"header_top,omitempty"`
	Radius     int            `json:"radius,omitempty"`
	SideWidth  int            `json:"side_width,omitempty"`
	CoverSize  int            `json:"cover_size,omitempty"`
	SlotLabel  LocalizedText  `json:"slot_label,omitempty"`
	AuthorHead LocalizedText  `json:"author_head,omitempty"`
	NoteLabel  LocalizedText  `json:"note_label,omitempty"`
	ArtistPH   LocalizedText  `json:"artist_ph,omitempty"`
	TitlePH    LocalizedText  `json:"title_ph,omitempty"`
	TrackPH    LocalizedText  `json:"track_ph,omitempty"`
	AuthorPH   LocalizedText  `json:"author_ph,omitempty"`
}

type SlideSpec struct {
	ID         string         `json:"id"`
	Preset     string         `json:"preset"`
	NomSlug    string         `json:"nom_slug,omitempty"`
	Adapter    string         `json:"adapter,omitempty"`
	Title      LocalizedText  `json:"title"`
	Kicker     LocalizedText  `json:"kicker,omitempty"`
	Mood       string         `json:"mood,omitempty"`
	DurationMS int            `json:"duration_ms,omitempty"`
	Enabled    bool           `json:"enabled"`
	Options    map[string]any `json:"options,omitempty"`
}

type SlidesConfig struct {
	Order   []SlideSpec     `json:"order,omitempty"`
	Enabled map[string]bool `json:"enabled,omitempty"`
	TailSec float64         `json:"tail_sec,omitempty"`
}

type MusicConfig struct {
	Enabled         bool     `json:"enabled"`
	TopLimit        int      `json:"top_limit,omitempty"`
	PlaylistName    string   `json:"playlist_name,omitempty"`
	ExcludeStatuses []string `json:"exclude_statuses,omitempty"`
	AudioFileID     int64    `json:"audio_file_id,omitempty"`
	AudioURL        string   `json:"audio_url,omitempty"`
}

// CurationConfig holds optional editorial overrides supplied at Wrapped compute time.
type CurationConfig struct {
	Outfits map[string]map[string]any `json:"outfits,omitempty"`
	Events  []string                  `json:"events,omitempty"`
}

type SeasonSchema struct {
	SeasonID    string        `json:"season_id"`
	Slug        string        `json:"slug"`
	Rev         int           `json:"rev"`
	Title       LocalizedText `json:"title"`
	MinFill     int           `json:"min_fill"`
	DefaultLang string        `json:"default_lang,omitempty"`
	Themes      []Theme       `json:"themes,omitempty"`
	Categories  []Category    `json:"categories"`
	Layout      LayoutConfig  `json:"layout"`
	Slides      SlidesConfig  `json:"slides,omitempty"`
	Music       MusicConfig   `json:"music,omitempty"`
}

type LocalizedTheme struct {
	Slug   string `json:"slug"`
	Name   string `json:"name"`
	BG     string `json:"bg"`
	BG2    string `json:"bg2"`
	Card   string `json:"card"`
	Card2  string `json:"card2"`
	FG     string `json:"fg"`
	Muted  string `json:"muted"`
	Acc    string `json:"acc"`
	Acc2   string `json:"acc2"`
	Border string `json:"border"`
	Shade  string `json:"shade"`
	Light  bool   `json:"light,omitempty"`
}

type LocalizedNomination struct {
	Slug         string         `json:"slug"`
	Title        string         `json:"title"`
	ShortTitle   string         `json:"short_title"`
	Placeholder  string         `json:"placeholder"`
	AnswerType   AnswerType     `json:"answer_type"`
	LayoutKind   LayoutKind     `json:"layout_kind"`
	SlotsCount   int            `json:"slots_count"`
	Narrow       bool           `json:"narrow,omitempty"`
	HasNote      bool           `json:"has_note,omitempty"`
	Weight       int            `json:"weight"`
	Sentiment    Sentiment      `json:"sentiment"`
	ScoreRole    ScoreRole      `json:"score_role,omitempty"`
	IsChart      bool           `json:"is_chart,omitempty"`
	DetailsGroup string         `json:"details_group,omitempty"`
	SlidePreset  string         `json:"slide_preset,omitempty"`
	SlideOptions map[string]any `json:"slide_options,omitempty"`
	Enabled      bool           `json:"enabled"`
}

type LocalizedCategory struct {
	Slug        string                `json:"slug"`
	Name        string                `json:"name"`
	LayoutKind  string                `json:"layout_kind,omitempty"`
	Nominations []LocalizedNomination `json:"nominations"`
}

type LocalizedSchema struct {
	SeasonID   string              `json:"season_id"`
	Slug       string              `json:"slug"`
	Rev        int                 `json:"rev"`
	Lang       string              `json:"lang"`
	Title      string              `json:"title"`
	MinFill    int                 `json:"min_fill"`
	Themes     []LocalizedTheme    `json:"themes,omitempty"`
	Categories []LocalizedCategory `json:"categories"`
	Layout     LayoutConfig        `json:"layout"`
	Slides     SlidesConfig        `json:"slides,omitempty"`
	Music      MusicConfig         `json:"music,omitempty"`
}

var slugRE = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,48}$`)

func ValidateSchema(s SeasonSchema) error {
	if !slugRE.MatchString(s.Slug) {
		return fmt.Errorf("invalid season slug %q", s.Slug)
	}
	if strings.TrimSpace(s.Title.En) == "" {
		return errors.New("season title.en is required")
	}
	if s.MinFill < 0 || s.MinFill > 100 {
		return fmt.Errorf("min_fill must be between 0 and 100, got %d", s.MinFill)
	}
	if len(s.Categories) == 0 {
		return errors.New("season must contain at least one category")
	}
	if s.Layout.Strategy != "" && s.Layout.Strategy != LayoutStrategyGridFlow && s.Layout.Strategy != LayoutStrategyClassic2026 {
		return fmt.Errorf("unknown layout strategy %q", s.Layout.Strategy)
	}
	catSlugs := make(map[string]bool, len(s.Categories))
	nomSlugs := make(map[string]bool)
	slots := map[string]bool{"avatar": true}
	for ci, cat := range s.Categories {
		if !slugRE.MatchString(cat.Slug) {
			return fmt.Errorf("category %d has invalid slug %q", ci, cat.Slug)
		}
		if catSlugs[cat.Slug] {
			return fmt.Errorf("duplicate category slug %q", cat.Slug)
		}
		catSlugs[cat.Slug] = true
		if strings.TrimSpace(cat.Name.En) == "" {
			return fmt.Errorf("category %q requires name.en", cat.Slug)
		}
		if len(cat.Nominations) == 0 {
			return fmt.Errorf("category %q must contain at least one nomination", cat.Slug)
		}
		for _, nom := range cat.Nominations {
			if !slugRE.MatchString(nom.Slug) {
				return fmt.Errorf("nomination in category %q has invalid slug %q", cat.Slug, nom.Slug)
			}
			if nomSlugs[nom.Slug] {
				return fmt.Errorf("duplicate nomination slug %q", nom.Slug)
			}
			nomSlugs[nom.Slug] = true
			if strings.TrimSpace(nom.Title.En) == "" {
				return fmt.Errorf("nomination %q requires title.en", nom.Slug)
			}
			switch nom.AnswerType {
			case AnswerTypeRelease, AnswerTypeArtist, AnswerTypeIdol, AnswerTypeAgency, AnswerTypeText:
			default:
				return fmt.Errorf("nomination %q has invalid answer_type %q", nom.Slug, nom.AnswerType)
			}
			switch nom.LayoutKind {
			case LayoutCovers, LayoutTracks, LayoutHero, LayoutWide, LayoutGroup, LayoutCard:
			default:
				return fmt.Errorf("nomination %q has invalid layout_kind %q", nom.Slug, nom.LayoutKind)
			}
			if nom.SlotsCount < 1 || nom.SlotsCount > 40 {
				return fmt.Errorf("nomination %q slots_count must be between 1 and 40, got %d", nom.Slug, nom.SlotsCount)
			}
			for _, key := range AnswerKeys(nom) {
				if slots[key] {
					return fmt.Errorf("duplicate ballot slot %q", key)
				}
				slots[key] = true
			}
			if nom.Weight < 0 || nom.Weight > 1000 {
				return fmt.Errorf("nomination %q weight must be between 0 and 1000, got %d", nom.Slug, nom.Weight)
			}
			switch nom.Sentiment {
			case SentimentPositive, SentimentNeutral, SentimentNegative, "":
			default:
				return fmt.Errorf("nomination %q has invalid sentiment %q", nom.Slug, nom.Sentiment)
			}
		}
	}
	return nil
}

// CanMutate enforces state-gated schema evolution rules from issue #47.
func CanMutate(prev, next SeasonSchema, status SeasonStatus, answeredSlugs map[string]bool) error {
	switch status {
	case StatusDraft:
		return ValidateSchema(next)
	case StatusPublished, StatusArchived:
		return fmt.Errorf("season in status %q is read-only", status)
	case StatusOpen, StatusClosed:
		if err := ValidateSchema(next); err != nil {
			return err
		}
		prevNoms := indexNominations(prev)
		nextNoms := indexNominations(next)
		for slug, answered := range answeredSlugs {
			if !answered {
				continue
			}
			oldNom, existed := prevNoms[slug]
			if !existed {
				continue
			}
			newNom, stillExists := nextNoms[slug]
			if !stillExists {
				return fmt.Errorf("nomination %q has answers and cannot be removed or renamed in status %q", slug, status)
			}
			if newNom.AnswerType != oldNom.AnswerType {
				return fmt.Errorf("nomination %q has answers and answer_type cannot change from %q to %q in status %q", slug, oldNom.AnswerType, newNom.AnswerType, status)
			}
		}
		return nil
	default:
		return fmt.Errorf("unknown season status %q", status)
	}
}

func indexNominations(s SeasonSchema) map[string]Nomination {
	out := make(map[string]Nomination)
	for _, cat := range s.Categories {
		for _, nom := range cat.Nominations {
			out[nom.Slug] = nom
		}
	}
	return out
}

// ResolveLocale resolves all localized fields in s for lang with fallback to English.
func ResolveLocale(s SeasonSchema, lang string) LocalizedSchema {
	themes := make([]LocalizedTheme, len(s.Themes))
	for i, t := range s.Themes {
		themes[i] = LocalizedTheme{
			Slug: t.Slug, Name: t.Name.Resolve(lang),
			BG: t.BG, BG2: t.BG2, Card: t.Card, Card2: t.Card2,
			FG: t.FG, Muted: t.Muted, Acc: t.Acc, Acc2: t.Acc2,
			Border: t.Border, Shade: t.Shade, Light: t.Light,
		}
	}
	cats := make([]LocalizedCategory, len(s.Categories))
	for i, c := range s.Categories {
		noms := make([]LocalizedNomination, len(c.Nominations))
		for j, n := range c.Nominations {
			short := n.ShortTitle.Resolve(lang)
			if short == "" {
				short = n.Title.Resolve(lang)
			}
			noms[j] = LocalizedNomination{
				Slug:         n.Slug,
				Title:        n.Title.Resolve(lang),
				ShortTitle:   short,
				Placeholder:  n.Placeholder.Resolve(lang),
				AnswerType:   n.AnswerType,
				LayoutKind:   n.LayoutKind,
				SlotsCount:   max(n.SlotsCount, 1),
				Narrow:       n.Narrow,
				HasNote:      n.HasNote,
				Weight:       n.Weight,
				Sentiment:    n.Sentiment,
				ScoreRole:    n.ScoreRole,
				IsChart:      n.IsChart,
				DetailsGroup: n.DetailsGroup,
				SlidePreset:  n.SlidePreset,
				SlideOptions: maps.Clone(n.SlideOptions),
				Enabled:      n.Enabled,
			}
		}
		cats[i] = LocalizedCategory{
			Slug: c.Slug, Name: c.Name.Resolve(lang),
			LayoutKind: c.LayoutKind, Nominations: noms,
		}
	}
	return LocalizedSchema{
		SeasonID: s.SeasonID, Slug: s.Slug, Rev: s.Rev, Lang: lang,
		Title: s.Title.Resolve(lang), MinFill: s.MinFill,
		Themes: themes, Categories: cats, Layout: s.Layout,
		Slides: s.Slides, Music: s.Music,
	}
}

// CloneSchema deep-copies src under a new slug at revision 1.
func CloneSchema(src SeasonSchema, newSlug string) SeasonSchema {
	cp := src
	cp.SeasonID = ""
	cp.Slug = newSlug
	cp.Rev = 1
	cp.Themes = slices.Clone(src.Themes)
	cp.Categories = make([]Category, len(src.Categories))
	for i, c := range src.Categories {
		nc := c
		nc.Nominations = make([]Nomination, len(c.Nominations))
		for j, n := range c.Nominations {
			nn := n
			nn.SlideOptions = maps.Clone(n.SlideOptions)
			nc.Nominations[j] = nn
		}
		cp.Categories[i] = nc
	}
	cp.Slides.Order = make([]SlideSpec, len(src.Slides.Order))
	for i, sl := range src.Slides.Order {
		ns := sl
		ns.Options = maps.Clone(sl.Options)
		cp.Slides.Order[i] = ns
	}
	cp.Slides.Enabled = maps.Clone(src.Slides.Enabled)
	cp.Music.ExcludeStatuses = slices.Clone(src.Music.ExcludeStatuses)
	return cp
}

// AnswerKeys returns the text-slot key prefixes for a nomination.
func AnswerKeys(n Nomination) []string {
	count := max(n.SlotsCount, 1)
	if count == 1 {
		return []string{n.Slug}
	}
	keys := make([]string, count)
	for i := range count {
		keys[i] = fmt.Sprintf("%s-%d", n.Slug, i+1)
	}
	return keys
}

// RequiredFields returns the text fields that must be filled for one answer key to count.
func RequiredFields(t AnswerType, key string) []string {
	if t == AnswerTypeRelease {
		return []string{key + "-artist", key + "-name"}
	}
	return []string{key + "-cap"}
}

// acceptedFields returns every text field of one answer key that scoring reads.
func acceptedFields(n Nomination, key string) []string {
	fields := RequiredFields(n.AnswerType, key)
	switch n.AnswerType {
	case AnswerTypeRelease:
		// Older ballots keep the title in -cap, and scoring still falls back to it.
		fields = append(fields, key+"-cap")
	case AnswerTypeArtist, AnswerTypeIdol, AnswerTypeAgency:
		fields = append(fields, key+"-group")
	}
	if n.HasNote {
		fields = append(fields, key+"-note")
	}
	return fields
}

// BallotKeys returns the text fields and image slots a ballot of this schema may write.
func BallotKeys(s SeasonSchema) (fields, slots map[string]bool) {
	fields = map[string]bool{"avatar-cap": true, "theme": true}
	slots = map[string]bool{"avatar": true}
	for _, cat := range s.Categories {
		for _, n := range cat.Nominations {
			if !n.Enabled {
				continue
			}
			for _, key := range AnswerKeys(n) {
				slots[key] = true
				for _, f := range acceptedFields(n, key) {
					fields[f] = true
				}
			}
		}
	}
	return fields, slots
}

// ResolveAnsweredSlugs maps raw ballot text keys back to nomination slugs using exact AnswerKeys.
func ResolveAnsweredSlugs(s SeasonSchema, textKeys []string) map[string]bool {
	keyToSlug := make(map[string]string)
	for _, cat := range s.Categories {
		for _, nom := range cat.Nominations {
			for _, ak := range AnswerKeys(nom) {
				keyToSlug[ak] = nom.Slug
				for _, field := range acceptedFields(nom, ak) {
					keyToSlug[field] = nom.Slug
				}
			}
		}
	}
	out := make(map[string]bool)
	for _, k := range textKeys {
		if slug, ok := keyToSlug[k]; ok {
			out[slug] = true
		}
	}
	return out
}

// FillItems returns all required text-field groups used for ballot fill percentage.
func FillItems(s SeasonSchema) [][]string {
	items := [][]string{{"avatar-cap"}}
	for _, cat := range s.Categories {
		for _, n := range cat.Nominations {
			if !n.Enabled {
				continue
			}
			for _, key := range AnswerKeys(n) {
				items = append(items, RequiredFields(n.AnswerType, key))
			}
		}
	}
	return items
}

// CategoryItems is FillItems for one category of the localized schema.
func CategoryItems(cat LocalizedCategory) [][]string {
	var items [][]string
	for _, n := range cat.Nominations {
		if !n.Enabled {
			continue
		}
		for _, key := range localizedAnswerKeys(n) {
			items = append(items, RequiredFields(n.AnswerType, key))
		}
	}
	return items
}

// CountFilled returns how many items have every field filled.
func CountFilled(items [][]string, texts map[string]string) int {
	done := 0
	for _, item := range items {
		if !slices.ContainsFunc(item, func(f string) bool { return strings.TrimSpace(texts[f]) == "" }) {
			done++
		}
	}
	return done
}
