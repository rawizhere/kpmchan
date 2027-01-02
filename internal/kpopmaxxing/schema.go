package kpopmaxxing

import (
	"cmp"
	"crypto/sha256"
	"encoding/hex"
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

type LayoutKind string

const (
	LayoutCovers LayoutKind = "covers"
	LayoutTracks LayoutKind = "tracks"
	LayoutHero   LayoutKind = "hero"
	LayoutWide   LayoutKind = "wide"
	LayoutGroup  LayoutKind = "group"
	LayoutCard   LayoutKind = "card"
)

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
	AuthorHead LocalizedText  `json:"author_head,omitempty"`
}

// validate keeps the poster within what a browser can draw. Zero means the default.
func (l LayoutConfig) validate() error {
	side := func(v int) bool { return v == 0 || v >= 200 && v <= 12000 }
	if !side(l.Width) || !side(l.Height) {
		return errors.New("layout width and height must be between 200 and 12000")
	}
	if l.RightCols < 0 || l.RightCols > 40 || l.RightRows < 0 || l.RightRows > 40 {
		return errors.New("layout right_cols and right_rows must be between 0 and 40")
	}
	w, h := cmp.Or(l.Width, 6000), cmp.Or(l.Height, 3000)
	for _, v := range []int{l.Padding, l.Gap, l.Radius} {
		if v < 0 || v > min(w, h)/4 {
			return errors.New("layout padding, gap and radius must be at most a quarter of the shorter side")
		}
	}
	if min(l.LeftWidth, l.SideWidth, l.CoverSize, l.HeaderTop) < 0 || max(l.LeftWidth, l.SideWidth) > w || max(l.CoverSize, l.HeaderTop) > h {
		return errors.New("layout left_width, side_width, cover_size and header_top must fit the poster")
	}
	return nil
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
	TopLimit    int    `json:"top_limit,omitempty"`
	AudioFileID int64  `json:"audio_file_id,omitempty"`
	AudioURL    string `json:"audio_url,omitempty"`
}

// OutfitPick names the idol behind a free-text outfit answer and the line shown under it.
type OutfitPick struct {
	Idol    string `json:"idol,omitempty"`
	Caption string `json:"caption,omitempty"`
}

// CurationConfig adds staff notes to free-text answers. Outfits are keyed by the answer as the voter wrote it.
type CurationConfig struct {
	Outfits map[string]OutfitPick `json:"outfits,omitempty"`
	Events  []string              `json:"events,omitempty"`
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
	Music       MusicConfig   `json:"music,omitempty"`
}

// LocalizedNomination is a nomination with its texts in one language.
type LocalizedNomination struct {
	Nomination
	Title, ShortTitle, Placeholder string
}

type LocalizedCategory struct {
	Slug        string
	Name        string
	LayoutKind  string
	Nominations []LocalizedNomination
}

type LocalizedSchema struct {
	Lang       string
	Title      string
	Themes     []Theme
	Categories []LocalizedCategory
	Layout     LayoutConfig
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
	if err := s.Layout.validate(); err != nil {
		return err
	}
	catSlugs := make(map[string]bool, len(s.Categories))
	nomSlugs := make(map[string]bool)
	keys := map[string]bool{"avatar": true, "avatar-cap": true, "theme": true}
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
				for _, k := range append(acceptedFields(nom, key), key, key+"-img") {
					if keys[k] {
						return fmt.Errorf("nomination %q and another one would both store their answers as %q", nom.Slug, k)
					}
					keys[k] = true
				}
			}
			if nom.Weight < 0 || nom.Weight > 1000 {
				return fmt.Errorf("nomination %q weight must be between 0 and 1000, got %d", nom.Slug, nom.Weight)
			}
			switch nom.Sentiment {
			case SentimentPositive, SentimentNeutral, SentimentNegative, "":
			default:
				return fmt.Errorf("nomination %q has invalid sentiment %q", nom.Slug, nom.Sentiment)
			}
			switch nom.ScoreRole {
			case ScoreRoleNone, ScoreRoleFeaturedOut, ScoreRoleTimeline:
			case ScoreRoleAlbumChart, ScoreRoleTitleChart, ScoreRoleMVChart, ScoreRoleTrackChart:
				if nom.AnswerType != AnswerTypeRelease {
					return fmt.Errorf("nomination %q is a chart, so its answers must be releases", nom.Slug)
				}
			default:
				return fmt.Errorf("nomination %q has invalid score_role %q", nom.Slug, nom.ScoreRole)
			}
		}
	}
	slides := make(map[string]bool)
	for _, sp := range defaultSlideSpecs(s) {
		if slides[sp.ID] {
			return fmt.Errorf("nomination slug %q is the name of a built-in slide", sp.ID)
		}
		slides[sp.ID] = true
	}
	return nil
}

// Locked is an edit refused because of answers that people already gave.
type Locked string

func (e Locked) Error() string { return string(e) }

// CanMutate rejects a schema in which answered keys, both text fields and picture slots, would be lost or mean something else.
func CanMutate(prev, next SeasonSchema, status SeasonStatus, answered []string) error {
	if status == StatusPublished || status == StatusArchived {
		return Locked("The results are public, so the nominations cannot change.")
	}
	if err := ValidateSchema(next); err != nil {
		return err
	}
	before, after := keyHolders(prev), keyHolders(next)
	for _, key := range answered {
		old, ok := before[key]
		if !ok {
			continue
		}
		if now := after[key]; now.Slug != old.Slug || now.AnswerType != old.AnswerType {
			return Locked(fmt.Sprintf("Nomination %q has answers, so its slug, answer type and answered slots cannot change.", old.Slug))
		}
	}
	return nil
}

// keyHolders maps every key that a ballot can hold to its nomination.
func keyHolders(s SeasonSchema) map[string]Nomination {
	out := make(map[string]Nomination)
	for _, cat := range s.Categories {
		for _, nom := range cat.Nominations {
			for _, key := range AnswerKeys(nom) {
				out[key] = nom
				for _, field := range acceptedFields(nom, key) {
					out[field] = nom
				}
			}
		}
	}
	return out
}

// ResolveLocale resolves all localized fields in s for lang with fallback to English.
func ResolveLocale(s SeasonSchema, lang string) LocalizedSchema {
	cats := make([]LocalizedCategory, len(s.Categories))
	for i, c := range s.Categories {
		noms := make([]LocalizedNomination, len(c.Nominations))
		for j, n := range c.Nominations {
			title := n.Title.Resolve(lang)
			noms[j] = LocalizedNomination{Nomination: n, Title: title, ShortTitle: cmp.Or(n.ShortTitle.Resolve(lang), title), Placeholder: n.Placeholder.Resolve(lang)}
		}
		cats[i] = LocalizedCategory{Slug: c.Slug, Name: c.Name.Resolve(lang), LayoutKind: c.LayoutKind, Nominations: noms}
	}
	return LocalizedSchema{Lang: lang, Title: s.Title.Resolve(lang), Themes: s.Themes, Categories: cats, Layout: s.Layout}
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

func acceptedFields(n Nomination, key string) []string {
	fields := RequiredFields(n.AnswerType, key)
	if n.AnswerType == AnswerTypeIdol {
		fields = append(fields, key+"-group")
	}
	if n.HasNote {
		fields = append(fields, key+"-note")
	}
	return fields
}

// Shape names the questions of a season. An edit made for other questions would mean something else now. Dates and titles leave the shape as it is.
func Shape(s SeasonSchema) string {
	h := sha256.New()
	for _, cat := range s.Categories {
		for _, n := range cat.Nominations {
			if n.Enabled {
				_, _ = fmt.Fprintln(h, n.Slug, n.AnswerType, n.SlotsCount, n.HasNote)
			}
		}
	}
	return hex.EncodeToString(h.Sum(nil)[:8])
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

func CategoryItems(cat LocalizedCategory) [][]string {
	var items [][]string
	for _, n := range cat.Nominations {
		if !n.Enabled {
			continue
		}
		for _, key := range AnswerKeys(n.Nomination) {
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
