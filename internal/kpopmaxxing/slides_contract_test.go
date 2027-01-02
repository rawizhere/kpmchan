package kpopmaxxing

import (
	"bytes"
	"encoding/json"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestSlidePresetContract(t *testing.T) {
	pop := 64
	w := WrappedResult{
		Forms:       31,
		Artists:     []ArtistResult{{Name: "ArtistWin"}},
		Songs:       []SongResult{{Artist: "SongArtist", Name: "SongWin"}},
		Idols:       []IdolResult{{Name: "IdolWin", Group: "IdolGroup", Height: 170}},
		Agencies:    []AgencyResult{{Name: "AgencyWin", Points: 111}},
		Generations: []GenerationResult{{Gen: 4, Points: 222}},
		People:      map[string]PersonResult{"NickOne": {Answers: 3, Fav: "FavOne", FavN: 7, Own: []OwnPick{{Label: "OwnOne"}}, Pop: &pop, Hi: []PopEntry{{Name: "HitOne"}}, Lo: []PopEntry{{Name: "RareOne"}}}},
		Matches:     []MatchResult{{Pair: [2]string{"Ann", "Bob"}, Shared: 5, Score: 88}},
		Nominations: []NominationResult{{Slug: "albums", Top: []RankedEntry{{Name: "TopName", Points: 9}}}},
	}
	shown := map[string][]string{
		PresetHeroIdol:    {"IdolWin", "IdolGroup", "170 cm"},
		PresetAgencies:    {"AgencyWin", "111"},
		PresetGenerations: {"4G", "222"},
		PresetNumbers:     {"31", "Ballots"},
		PresetFans:        {"NickOne", "FavOne", "7"},
		PresetCarry:       {"NickOne", "OwnOne", "1"},
		PresetMainstream:  {"NickOne", "HitOne", "64"},
		PresetTaste:       {"NickOne", "RareOne", "36"},
		PresetMatches:     {"Ann × Bob", "Shared: 5", "88"},
		PresetSummary:     {"ArtistWin", "SongArtist — SongWin"},
	}

	var cfg SlidesConfig
	for _, p := range Presets() {
		cfg.Order = append(cfg.Order,
			SlideSpec{ID: p.Name, Preset: p.Name, Enabled: true},
			SlideSpec{ID: p.Name + "-nom", Preset: p.Name, NomSlug: "albums", Enabled: true})
	}
	deck, err := BuildDeck(Build2026Schema(), w, cfg, "en")
	if err != nil {
		t.Fatalf("BuildDeck: %v", err)
	}
	for i, p := range Presets() {
		plain, nom := deck.Slides[2*i], deck.Slides[2*i+1]
		if got, want := slices.Sorted(maps.Keys(plain.Payload)), slices.Sorted(slices.Values(p.Payload)); !slices.Equal(got, want) {
			t.Errorf("%s payload fields = %v, want %v", p.Name, got, want)
		}
		if got := slices.Sorted(maps.Keys(nom.Payload)); !slices.Equal(got, []string{"nomination", "top", "total_points"}) {
			t.Errorf("%s nomination payload fields = %v", p.Name, got)
		}
	}

	node, err := exec.LookPath("node")
	if err != nil {
		if os.Getenv("CI") != "" {
			t.Fatal("node is required to check the player presets")
		}
		t.Skip("node not found")
	}
	player, err := filepath.Abs("../web/static/kpopmaxxing/slides/presets/index.js")
	if err != nil {
		t.Fatal(err)
	}
	in, err := json.Marshal(deck.Slides)
	if err != nil {
		t.Fatal(err)
	}
	var stderr bytes.Buffer
	cmd := exec.Command(node, "testdata/render_presets.mjs", "file://"+player)
	cmd.Stdin, cmd.Stderr = bytes.NewReader(in), &stderr
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("node: %v: %s", err, stderr.String())
	}
	var got struct {
		Names    []string `json:"names"`
		Rendered []string `json:"rendered"`
	}
	if err := json.Unmarshal(out, &got); err != nil {
		t.Fatalf("node output: %v", err)
	}
	if want := PresetNames(); !slices.Equal(slices.Sorted(slices.Values(got.Names)), slices.Sorted(slices.Values(want))) {
		t.Fatalf("player presets = %v, Go presets = %v", got.Names, want)
	}
	for i, p := range Presets() {
		for _, want := range shown[p.Name] {
			if !strings.Contains(got.Rendered[2*i], want) {
				t.Errorf("%s shows %q, want %q", p.Name, got.Rendered[2*i], want)
			}
		}
		if p.Name != PresetNumbers && p.Name != PresetSummary && !strings.Contains(got.Rendered[2*i+1], "TopName") {
			t.Errorf("%s nomination shows %q, want TopName", p.Name, got.Rendered[2*i+1])
		}
	}
}
