package kpopmaxxing

import (
	"bytes"
	"compress/gzip"
	"io"
	"slices"
	"testing"
)

func TestSlideDeckAndCues(t *testing.T) {
	schema := Build2026Schema()
	ballots, cat := GenerateSyntheticBallots(schema, 12, 7)
	w, err := ComputeWrapped(schema, ballots, cat, CurationConfig{})
	if err != nil {
		t.Fatalf("ComputeWrapped: %v", err)
	}
	cfg := SlidesConfig{
		TailSec: 3.0,
		Order: []SlideSpec{
			{ID: "intro", Preset: PresetNumbers, Title: LocalizedText{En: "Numbers"}, Enabled: true},
			{ID: "albums", Preset: PresetHeroBars, NomSlug: "albums", Title: LocalizedText{En: "Albums"}, Enabled: true},
			{ID: "custom", Preset: "seasonSpecial", Title: LocalizedText{En: "Special"}, Enabled: true},
			{ID: "idol", Preset: PresetHeroIdol, NomSlug: "idol", Title: LocalizedText{En: "Idol"}, Enabled: true},
			{ID: "summary", Preset: PresetSummary, Title: LocalizedText{En: "Summary"}, Enabled: true},
		},
	}
	deck, err := BuildDeck(schema, w, cfg, "en")
	if err != nil {
		t.Fatalf("BuildDeck: %v", err)
	}
	if deck.Slides[2].Adapter != "seasons/2026/custom.js" {
		t.Fatalf("custom adapter = %q, want seasons/2026/custom.js", deck.Slides[2].Adapter)
	}
	cues := BuildCues(deck)
	if cues.TailSec != 3.0 {
		t.Fatalf("tail_sec = %v, want 3.0", cues.TailSec)
	}
	if len(cues.Cues) != len(deck.Slides) {
		t.Fatalf("cues count = %d, want %d", len(cues.Cues), len(deck.Slides))
	}
	prevEnd := 0.0
	for i, c := range cues.Cues {
		if c.StartSec < prevEnd {
			t.Fatalf("cue %d start %v < prev end %v", i, c.StartSec, prevEnd)
		}
		if c.EndSec <= c.StartSec {
			t.Fatalf("cue %d end %v <= start %v", i, c.EndSec, c.StartSec)
		}
		switch c.Mood {
		case MoodHype, MoodWarm, MoodSomber, MoodClimax:
		default:
			t.Fatalf("cue %d invalid mood %q", i, c.Mood)
		}
		prevEnd = c.EndSec
	}
	if want := prevEnd + 3.0; cues.TotalSec < want-1e-3 || cues.TotalSec > want+1e-3 {
		t.Fatalf("total_sec = %v, want %v", cues.TotalSec, want)
	}
	if len(cues.SpoilerBans) == 0 {
		t.Fatalf("expected spoiler_bans to be populated for winner slides")
	}
	for _, ban := range cues.SpoilerBans {
		if ban.BannedThrough != ban.RevealSlideIndex {
			t.Fatalf("spoiler ban %q banned_through=%d != reveal_slide_index=%d", ban.Key, ban.BannedThrough, ban.RevealSlideIndex)
		}
	}
}

func TestBallotAndSnapshot(t *testing.T) {
	raw, hash, err := GenerateEditSecret()
	if err != nil {
		t.Fatalf("GenerateEditSecret: %v", err)
	}
	if !VerifyEditSecret(raw, hash) {
		t.Fatalf("VerifyEditSecret rejected valid secret")
	}
	if VerifyEditSecret("wrong", hash) {
		t.Fatalf("VerifyEditSecret accepted wrong secret")
	}

	s1 := BallotState{Theme: "neon", Texts: map[string]string{"a": "1", "b": "2"}}
	s2 := BallotState{Theme: "neon", Texts: map[string]string{"b": "2", "a": "1"}}
	if !bytes.Equal(StateHash(s1), StateHash(s2)) {
		t.Fatalf("StateHash must be independent of map iteration order")
	}

	if _, _, err := ValidatePosterWebP([]byte("not-a-webp")); err == nil {
		t.Fatalf("expected ValidatePosterWebP to reject non-WebP data")
	}

	schema := Build2026Schema()
	ballots, cat := GenerateSyntheticBallots(schema, 5, 11)
	w, err := ComputeWrapped(schema, ballots, cat, CurationConfig{})
	if err != nil {
		t.Fatalf("ComputeWrapped: %v", err)
	}
	extracted := ExtractSongs(schema, ballots, cat)
	if len(extracted) == 0 {
		t.Fatalf("expected extracted songs")
	}
	first := extracted[0]
	found := []ExtractedSong{{Artist: "Someone", Name: "Else"}, {Artist: first.Artist, Name: first.Name + " (Inst.)"}, {Artist: first.Artist, Name: first.Name}}
	if i := PickTrack(first, found, cat); i != 2 {
		t.Fatalf("PickTrack = %d, want the exact title", i)
	}
	uris := map[string]string{w.Songs[0].Key: "one", w.Songs[1].Key: "one", w.Songs[2].Key: "two"}
	if got := BuildPlaylist(uris, w.Songs); !slices.Equal(got, []string{"one", "two"}) {
		t.Fatalf("playlist = %v", got)
	}

	layout, err := BuildLayout(ResolveLocale(schema, "en"), LayoutOptions{})
	if err != nil {
		t.Fatalf("BuildLayout: %v", err)
	}
	details := BuildDetails(schema, w)
	deck, err := BuildDeck(schema, w, SlidesConfig{}, "en")
	if err != nil {
		t.Fatalf("BuildDeck: %v", err)
	}
	cues := BuildCues(deck)
	snap, err := BuildFrozenSnapshot(schema, layout, w, details, deck, cues)
	if err != nil {
		t.Fatalf("BuildFrozenSnapshot: %v", err)
	}
	got := snap
	if got.Wrapped.ETag == "" || len(got.Wrapped.Gzip) == 0 {
		t.Fatalf("invalid frozen snapshot")
	}
	gr, err := gzip.NewReader(bytes.NewReader(got.Wrapped.Gzip))
	if err != nil {
		t.Fatalf("gzip reader: %v", err)
	}
	defer func() { _ = gr.Close() }()
	unzipped, err := io.ReadAll(gr)
	if err != nil {
		t.Fatalf("gzip read: %v", err)
	}
	if !bytes.Equal(unzipped, got.Wrapped.Raw) {
		t.Fatalf("gzip payload did not round-trip to Raw JSON")
	}
}
