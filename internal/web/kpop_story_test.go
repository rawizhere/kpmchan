package web_test

import (
	"context"
	"encoding/json"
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
