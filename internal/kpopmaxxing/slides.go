package kpopmaxxing

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
)

const (
	PresetGrid6       = "grid6"
	PresetVinyl       = "vinyl"
	PresetSideHero    = "sideHero"
	PresetHeroBars    = "heroBars"
	PresetPodium      = "podium"
	PresetRings       = "rings"
	PresetBoard       = "board"
	PresetBias        = "bias"
	PresetHeroIdol    = "heroIdol"
	PresetAgencies    = "agencies"
	PresetGenerations = "generations"
	PresetVersus      = "versus"
	PresetNumbers     = "numbers"
	PresetFans        = "fans"
	PresetCarry       = "carry"
	PresetMainstream  = "mainstream"
	PresetTaste       = "taste"
	PresetMatches     = "matches"
	PresetSummary     = "summary"
)

// PresetSpec declares a built-in preset; Payload names the fields it gets when no nomination is set.
type PresetSpec struct {
	Name       string
	Mood       string
	DurationMS int
	Payload    []string
}

var presets = []PresetSpec{
	{PresetGrid6, MoodHype, 8000, nil},
	{PresetVinyl, MoodHype, 8000, nil},
	{PresetSideHero, MoodHype, 8000, nil},
	{PresetHeroBars, MoodHype, 8000, nil},
	{PresetPodium, MoodHype, 6500, nil},
	{PresetRings, MoodHype, 7500, nil},
	{PresetBoard, MoodHype, 7500, nil},
	{PresetBias, MoodWarm, 6500, nil},
	{PresetHeroIdol, MoodClimax, 10000, []string{"winner"}},
	{PresetAgencies, MoodHype, 6500, []string{"items"}},
	{PresetGenerations, MoodHype, 6500, []string{"items"}},
	{PresetVersus, MoodHype, 6500, nil},
	{PresetNumbers, MoodWarm, 8000, []string{"forms", "artists", "songs"}},
	{PresetFans, MoodWarm, 6500, []string{"items"}},
	{PresetCarry, MoodWarm, 6500, []string{"items"}},
	{PresetMainstream, MoodWarm, 6500, []string{"items"}},
	{PresetTaste, MoodWarm, 6500, []string{"items"}},
	{PresetMatches, MoodWarm, 7500, []string{"items"}},
	{PresetSummary, MoodClimax, 10000, []string{"artist_winner", "song_winner"}},
}

func Presets() []PresetSpec {
	return slices.Clone(presets)
}

func PresetNames() []string {
	names := make([]string, len(presets))
	for i, p := range presets {
		names[i] = p.Name
	}
	return names
}

// NominationPresets are the ones that can show the answers of a nomination.
func NominationPresets() []string {
	return slices.DeleteFunc(PresetNames(), func(name string) bool {
		return name == PresetNumbers || name == PresetSummary || name == PresetMatches
	})
}

// SeasonPresets are the ones that can show the whole season, without a nomination.
func SeasonPresets() []string {
	return slices.DeleteFunc(PresetNames(), func(name string) bool {
		p, _ := presetSpec(name)
		return p.Payload == nil
	})
}

func presetSpec(name string) (PresetSpec, bool) {
	i := slices.IndexFunc(presets, func(p PresetSpec) bool { return p.Name == name })
	if i < 0 {
		return PresetSpec{Mood: MoodHype, DurationMS: 6500}, false
	}
	return presets[i], true
}

type Slide struct {
	ID          string         `json:"id"`
	Preset      string         `json:"preset"`
	Adapter     string         `json:"adapter,omitempty"`
	Title       string         `json:"title"`
	Kicker      string         `json:"kicker,omitempty"`
	Mood        string         `json:"mood"`
	DurationMS  int            `json:"duration_ms"`
	SubCuesMS   []int          `json:"sub_cues_ms,omitempty"`
	SpoilerKeys []string       `json:"spoiler_keys,omitempty"`
	Payload     map[string]any `json:"payload,omitempty"`
}

type SlideDeck struct {
	SeasonSlug string      `json:"season_slug"`
	TailSec    float64     `json:"tail_sec"`
	Music      MusicConfig `json:"music,omitempty"`
	Slides     []Slide     `json:"slides"`
}

func IsBuiltinPreset(preset string) bool {
	_, ok := presetSpec(preset)
	return ok
}

func CustomAdapterPath(seasonSlug, slideID string) string {
	return fmt.Sprintf("seasons/%s/%s.js", seasonSlug, slideID)
}

func BuildDeck(s SeasonSchema, w WrappedResult, cfg SlidesConfig, lang string) (SlideDeck, error) {
	lang = strings.TrimSpace(lang)
	if lang == "" {
		lang = s.DefaultLang
	}
	if lang == "" {
		lang = "en"
	}
	tail := cfg.TailSec
	if tail <= 0 {
		tail = 3.0
	}
	nomBySlug := make(map[string]NominationResult, len(w.Nominations))
	for _, nm := range w.Nominations {
		nomBySlug[nm.Slug] = nm
	}

	specs := SlideSpecs(s, cfg)
	slides := make([]Slide, 0, len(specs))
	for _, spec := range specs {
		if _, ok := nomBySlug[spec.NomSlug]; !spec.Enabled || spec.NomSlug != "" && !ok {
			continue
		}
		preset := spec.Preset
		if preset == "" {
			preset = PresetPodium
		}
		adapter := spec.Adapter
		if adapter == "" && !IsBuiltinPreset(preset) {
			adapter = CustomAdapterPath(s.Slug, spec.ID)
		}
		defaults, _ := presetSpec(preset)
		mood := normalizeMood(spec.Mood, defaults.Mood)
		dur := spec.DurationMS
		if dur <= 0 {
			dur = defaults.DurationMS
		}
		dur = max(dur, minSlideMS)
		subCues := defaultSubCues(dur, preset)
		payload, spoilers := slidePayloadAndSpoilers(spec, preset, w, nomBySlug)
		slides = append(slides, Slide{
			ID:          spec.ID,
			Preset:      preset,
			Adapter:     adapter,
			Title:       spec.Title.Resolve(lang),
			Kicker:      spec.Kicker.Resolve(lang),
			Mood:        mood,
			DurationMS:  dur,
			SubCuesMS:   subCues,
			SpoilerKeys: spoilers,
			Payload:     payload,
		})
	}
	return SlideDeck{
		SeasonSlug: s.Slug,
		TailSec:    tail,
		Slides:     slides,
	}, nil
}

// SlideSpecs lists every slide of a season in the staff order, and after them the ones that staff have not placed yet, switched off.
func SlideSpecs(s SeasonSchema, cfg SlidesConfig) []SlideSpec {
	all := defaultSlideSpecs(s)
	specs := slices.DeleteFunc(slices.Clone(cfg.Order), func(sp SlideSpec) bool { // its nomination is gone or switched off
		return sp.NomSlug != "" && !slices.ContainsFunc(s.Categories, func(c Category) bool {
			return slices.ContainsFunc(c.Nominations, func(n Nomination) bool { return n.Enabled && n.Slug == sp.NomSlug })
		})
	})
	if len(specs) == 0 {
		specs = all
	} else {
		for _, d := range all {
			if !slices.ContainsFunc(specs, func(sp SlideSpec) bool { return sp.ID == d.ID }) {
				d.Enabled = false
				specs = append(specs, d)
			}
		}
	}
	for i := range specs {
		sp := &specs[i]
		if on, ok := cfg.Enabled[sp.ID]; ok {
			sp.Enabled = on
		}
		if d := slices.IndexFunc(all, func(d SlideSpec) bool { return d.ID == sp.ID }); d >= 0 {
			if sp.Title == (LocalizedText{}) {
				sp.Title = all[d].Title
			}
			if sp.Kicker == (LocalizedText{}) {
				sp.Kicker = all[d].Kicker
			}
		}
	}
	return specs
}

// OwnTitles drops the titles that match the nominations, so that the slides follow when those are renamed.
func OwnTitles(s SeasonSchema, specs []SlideSpec) {
	for _, d := range defaultSlideSpecs(s) {
		i := slices.IndexFunc(specs, func(sp SlideSpec) bool { return sp.ID == d.ID })
		if i < 0 {
			continue
		}
		if specs[i].Title == d.Title {
			specs[i].Title = LocalizedText{}
		}
		if specs[i].Kicker == d.Kicker {
			specs[i].Kicker = LocalizedText{}
		}
	}
}

func defaultSlideSpecs(s SeasonSchema) []SlideSpec {
	specs := []SlideSpec{
		{ID: "overview", Preset: PresetNumbers, Title: LocalizedText{En: "Year in Numbers", Ru: "Год в цифрах", Ko: "숫자로 보는 한 해"}, Mood: MoodWarm, Enabled: true},
	}
	for _, cat := range s.Categories {
		for _, n := range cat.Nominations {
			if !n.Enabled || n.SlidePreset == "" {
				continue
			}
			mood := MoodHype
			if n.Sentiment == SentimentNegative {
				mood = MoodSomber
			}
			specs = append(specs, SlideSpec{
				ID:      n.Slug,
				Preset:  n.SlidePreset,
				NomSlug: n.Slug,
				Title:   n.Title,
				Kicker:  cat.Name,
				Mood:    mood,
				Enabled: true,
				Options: n.SlideOptions,
			})
		}
	}
	specs = append(specs,
		SlideSpec{ID: "agency-board", Preset: PresetAgencies, Title: LocalizedText{En: "Agencies", Ru: "Агентства", Ko: "소속사"}, Mood: MoodHype, Enabled: true},
		SlideSpec{ID: "gen-battle", Preset: PresetGenerations, Title: LocalizedText{En: "Generations", Ru: "Поколения", Ko: "세대"}, Mood: MoodHype, Enabled: true},
		SlideSpec{ID: "top-fans", Preset: PresetFans, Title: LocalizedText{En: "Biggest Fans", Ru: "Главные фанаты", Ko: "최고의 팬"}, Mood: MoodWarm, Enabled: true},
		SlideSpec{ID: "top-carry", Preset: PresetCarry, Title: LocalizedText{En: "Solo Carry", Ru: "Соло-керри", Ko: "솔로 캐리"}, Mood: MoodWarm, Enabled: true},
		SlideSpec{ID: "taste-matches", Preset: PresetMatches, Title: LocalizedText{En: "Matches", Ru: "Совпадения", Ko: "취향 매칭"}, Mood: MoodWarm, Enabled: true},
		SlideSpec{ID: "finale", Preset: PresetSummary, Title: LocalizedText{En: "Summary", Ru: "Итоги", Ko: "요약"}, Mood: MoodClimax, Enabled: true},
	)
	return specs
}

func normalizeMood(mood, fallback string) string {
	switch mood {
	case MoodHype, MoodWarm, MoodSomber, MoodClimax:
		return mood
	}
	return fallback
}

// minSlideMS keeps a slide on screen long enough to read its title.
const minSlideMS = 1000

// defaultSubCues are the times of the reveals inside a slide. The player shows the entries at them, see cueDelay in presets/index.js.
func defaultSubCues(durMS int, preset string) []int {
	if durMS < 2000 {
		return nil
	}
	if preset == PresetSummary {
		return []int{durMS / 4, durMS / 2}
	}
	return []int{durMS / 3, (durMS * 2) / 3}
}

func slidePayloadAndSpoilers(spec SlideSpec, preset string, w WrappedResult, nomBySlug map[string]NominationResult) (map[string]any, []string) {
	payload := map[string]any{}
	if len(spec.Options) > 0 {
		for k, v := range spec.Options {
			payload[k] = v
		}
	}
	var spoilers []string
	addSpoiler := func(k string) {
		if k != "" && !slices.Contains(spoilers, k) {
			spoilers = append(spoilers, k)
		}
	}

	if spec.NomSlug != "" {
		if nm, ok := nomBySlug[spec.NomSlug]; ok {
			limit := min(6, len(nm.Top))
			total := 0
			for _, entry := range nm.Top {
				total += entry.Points
			}
			payload["nomination"], payload["total_points"] = nm.Slug, total // of every entry, for the shares
			payload["top"] = nm.Top[:limit]
			if len(nm.Top) > 0 {
				addSpoiler(nm.Top[0].Name)
				if nm.Top[0].Artist != "" {
					addSpoiler(nm.Top[0].Artist + " - " + nm.Top[0].Name)
				}
			}
			return payload, spoilers
		}
	}

	switch preset {
	case PresetNumbers:
		payload["forms"] = w.Forms
		payload["artists"] = len(w.Artists)
		payload["songs"] = len(w.Songs)
	case PresetAgencies:
		limit := min(6, len(w.Agencies))
		payload["items"] = w.Agencies[:limit]
		if len(w.Agencies) > 0 {
			addSpoiler(w.Agencies[0].Name)
		}
	case PresetGenerations:
		payload["items"] = w.Generations
	case PresetFans:
		payload["items"] = topPeople(w.People, func(p PersonResult) (int, string) { return p.FavN, p.Fav })
	case PresetCarry:
		payload["items"] = topPeople(w.People, func(p PersonResult) (int, string) {
			if len(p.Own) == 0 {
				return 0, ""
			}
			return len(p.Own), p.Own[0].Label
		})
	case PresetMainstream:
		payload["items"] = topPeople(w.People, func(p PersonResult) (int, string) {
			if p.Pop == nil || len(p.Hi) == 0 {
				return 0, ""
			}
			return *p.Pop, p.Hi[0].Name
		})
	case PresetTaste:
		payload["items"] = topPeople(w.People, func(p PersonResult) (int, string) {
			if p.Pop == nil || len(p.Lo) == 0 {
				return 0, ""
			}
			return 100 - *p.Pop, p.Lo[0].Name
		})
	case PresetMatches:
		limit := min(6, len(w.Matches))
		payload["items"] = w.Matches[:limit]
	case PresetHeroIdol:
		if len(w.Idols) > 0 {
			payload["winner"] = w.Idols[0]
			addSpoiler(w.Idols[0].Name)
		}
	case PresetSummary:
		if len(w.Artists) > 0 {
			payload["artist_winner"] = w.Artists[0]
			addSpoiler(w.Artists[0].Name)
		}
		if len(w.Songs) > 0 {
			payload["song_winner"] = w.Songs[0]
			addSpoiler(w.Songs[0].Artist + " - " + w.Songs[0].Name)
		}
	}
	return payload, spoilers
}

type personItem struct {
	Name   string `json:"name"`
	Points int    `json:"points"`
	Sub    string `json:"sub,omitempty"`
	Image  string `json:"img,omitempty"`
}

// topPeople ranks the voters by what measure gives, with a line of text. It leaves out those with nothing.
func topPeople(people map[string]PersonResult, measure func(PersonResult) (int, string)) []personItem {
	items := make([]personItem, 0, len(people))
	for nick, p := range people {
		if points, sub := measure(p); points > 0 {
			items = append(items, personItem{Name: nick, Points: points, Sub: sub, Image: p.Image})
		}
	}
	slices.SortFunc(items, func(a, b personItem) int { return cmp.Or(b.Points-a.Points, cmp.Compare(a.Name, b.Name)) })
	return items[:min(6, len(items))]
}
