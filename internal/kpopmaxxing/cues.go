package kpopmaxxing

import "math"

// Supported mood tags for the audio cue sheet.
const (
	MoodHype   = "hype"
	MoodWarm   = "warm"
	MoodSomber = "somber"
	MoodClimax = "climax"
)

// CueEntry stores exact timing and mood metadata for one slide.
type CueEntry struct {
	ID       string    `json:"id"`
	Preset   string    `json:"preset"`
	Mood     string    `json:"mood"`
	StartSec float64   `json:"start_sec"`
	EndSec   float64   `json:"end_sec"`
	SubCues  []float64 `json:"sub_cues,omitempty"`
}

// SpoilerBan prevents revealing a winner key before or on the banned slide index.
type SpoilerBan struct {
	Key              string `json:"key"`
	RevealSlideID    string `json:"reveal_slide_id"`
	RevealSlideIndex int    `json:"reveal_slide_index"`
	BannedThrough    int    `json:"banned_through"`
}

// CueSheet is the timed soundtrack & spoiler contract for a Wrapped SlideDeck.
type CueSheet struct {
	SeasonSlug  string       `json:"season_slug"`
	TotalSec    float64      `json:"total_sec"`
	TailSec     float64      `json:"tail_sec"`
	Cues        []CueEntry   `json:"cues"`
	SpoilerBans []SpoilerBan `json:"spoiler_bans"`
}

// BuildCues emits monotonic start/end timestamps, a final tail, and spoiler bans.
func BuildCues(deck SlideDeck) CueSheet {
	tail := deck.TailSec
	if tail <= 0 {
		tail = 3.0
	}
	cues := make([]CueEntry, 0, len(deck.Slides))
	bans := make([]SpoilerBan, 0)
	seenBan := make(map[string]bool)

	cursor := 0.0
	for i, sl := range deck.Slides {
		durSec := float64(max(sl.DurationMS, 500)) / 1000.0
		start := roundMillis(cursor)
		end := roundMillis(cursor + durSec)
		var subCues []float64
		for _, ms := range sl.SubCuesMS {
			sc := roundMillis(cursor + float64(max(ms, 0))/1000.0)
			if sc > start && sc < end {
				subCues = append(subCues, sc)
			}
		}
		cues = append(cues, CueEntry{
			ID:       sl.ID,
			Preset:   sl.Preset,
			Mood:     sl.Mood,
			StartSec: start,
			EndSec:   end,
			SubCues:  subCues,
		})
		for _, key := range sl.SpoilerKeys {
			if key == "" || seenBan[key] {
				continue
			}
			seenBan[key] = true
			// Ban the winner on every slide through (including) its reveal slide.
			bans = append(bans, SpoilerBan{
				Key:              key,
				RevealSlideID:    sl.ID,
				RevealSlideIndex: i,
				BannedThrough:    i,
			})
		}
		cursor = end
	}

	return CueSheet{
		SeasonSlug:  deck.SeasonSlug,
		TotalSec:    roundMillis(cursor + tail),
		TailSec:     tail,
		Cues:        cues,
		SpoilerBans: bans,
	}
}

func roundMillis(sec float64) float64 {
	return math.Round(sec*1000) / 1000
}
