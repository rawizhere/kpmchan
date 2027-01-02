package web_test

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rawizhere/pabochan/internal/board"
	"github.com/rawizhere/pabochan/internal/kpopmaxxing"
	"github.com/rawizhere/pabochan/internal/store"
)

func TestWrappedPages(t *testing.T) {
	settings := board.DefaultSettings()
	settings.Kpopmaxxing = true
	s := newSite(t, settings)
	ctx := context.Background()
	schema, _ := json.Marshal(kpopmaxxing.Build2026Schema())
	for _, slug := range []string{"2026", "2027"} {
		id, err := s.store.CreateSeason(ctx, store.KpopSeason{Slug: slug, Title: json.RawMessage(`{"en":"S"}`), Status: "closed", Schema: schema, MinFill: 85})
		if err != nil {
			t.Fatal(err)
		}
		draft := store.KpopBallot{SeasonID: id, PublicID: "draft" + slug, AuthorNick: "drafter", State: json.RawMessage(`{}`), EditSecretHash: []byte("x")}
		if _, err := s.store.CreateBallot(ctx, draft, func(store.KpopSeason) error { return nil }); err != nil {
			t.Fatal(err)
		}
	}
	const password = "correct horse"
	if err := s.store.CreateAccount(ctx, nil, "root", password, true); err != nil {
		t.Fatal(err)
	}
	visitor, admin := s.browser(), s.browser()
	admin.form("/staff/login", "name", "root", "password", password)

	story := admin.get("/kpopmaxxing/2026/wrapped").body
	for _, want := range []string{"/seasons/2026/story.js", "/seasons/2026/story.css", `data-deck="/kpopmaxxing/2026/deck.json`} {
		if !strings.Contains(story, want) {
			t.Errorf("the 2026 story has no %s", want)
		}
	}
	if body := admin.get("/kpopmaxxing/2027/wrapped").body; strings.Contains(body, "story.js") || !strings.Contains(body, "/kpopmaxxing/wrapped.js") {
		t.Error("a season without a story does not play the shared slides")
	}
	if got := visitor.get("/kpopmaxxing/2026/wrapped").status; got != 404 {
		t.Errorf("an unpublished story answers %d", got)
	}
	if strings.Contains(visitor.get("/kpopmaxxing/2026").body, "drafter") {
		t.Error("a visitor sees a draft")
	}
	season := admin.get("/kpopmaxxing/2026").body
	grid, others, _ := strings.Cut(season, "<details><summary>")
	if strings.Contains(grid, "drafter") || !strings.Contains(others, "drafter") {
		t.Error("a draft is not under the ballots that do not count")
	}
}

// Names and nicks come from the ballots, so the story must not mix them up with each other or with built-in properties.
func TestStoryNames(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		if os.Getenv("CI") != "" {
			t.Fatal("node is required to check the story")
		}
		t.Skip("node not found")
	}
	const script = `
globalThis.document = { documentElement: { lang: 'en' }, createElement: () => ({}), body: { dataset: {} } };
const { adapt, shortenNicks } = await import('file://' + process.argv[1]);
const voters = [{ nick: 'Ann, Bob, Eve', place: 1 }];
const w = shortenNicks(adapt({
  people: { 'Ann, Bob, Eve': { answers: 1 }, Kim: { answers: 1 } },
  artists: [{ name: 'IVE', by: { 'Ann, Bob, Eve': { points: 3 } }, voters: ['Ann, Bob, Eve'] }],
  matches: [{ pair: ['Ann, Bob, Eve', 'Kim'] }],
  nominations: [{ id: 'event', top: [{ name: 'Ann, Bob, Eve', voters }] }],
}));
const top = w.nominations[0].top[0];
console.log(JSON.stringify([Object.keys(w.people), w.artists[0].by.Ann[0], w.artists[0].voters, w.matches[0].pair, top.voters, top.name, w.artists[0].by.constructor ?? null]));`
	model, err := filepath.Abs("static/kpopmaxxing/slides/seasons/2026/model.js")
	if err != nil {
		t.Fatal(err)
	}
	out, err := exec.Command(node, "--input-type=module", "-e", script, model).CombinedOutput()
	if err != nil {
		t.Fatalf("node: %v: %s", err, out)
	}
	const want = `[["Ann","Kim"],3,["Ann"],["Ann","Kim"],[["Ann",1]],"Ann, Bob, Eve",null]`
	if got := strings.TrimSpace(string(out)); got != want {
		t.Errorf("story names = %s, want %s", got, want)
	}
}
