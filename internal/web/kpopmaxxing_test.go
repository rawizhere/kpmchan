package web

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/rawizhere/pabochan/internal/kpopmaxxing"
	"github.com/rawizhere/pabochan/internal/web/view"
)

func TestKpopmaxxingSnapshotArtifactAndETag(t *testing.T) {
	sc := kpopmaxxing.Build2026Schema()
	ballots, cat := kpopmaxxing.GenerateSyntheticBallots(sc, 10, 42)
	wrapped, err := kpopmaxxing.ComputeWrapped(sc, ballots, cat, kpopmaxxing.CurationConfig{})
	if err != nil {
		t.Fatal(err)
	}
	details := kpopmaxxing.BuildDetails(sc, wrapped)
	layout, err := kpopmaxxing.BuildLayout(kpopmaxxing.ResolveLocale(sc, "en"), kpopmaxxing.LayoutOptions{Strategy: sc.Layout.Strategy})
	if err != nil {
		t.Fatal(err)
	}
	deck, err := kpopmaxxing.BuildDeck(sc, wrapped, kpopmaxxing.SlidesConfig{}, "en")
	if err != nil {
		t.Fatal(err)
	}
	cues := kpopmaxxing.BuildCues(deck)
	snap, err := kpopmaxxing.BuildFrozenSnapshot(sc, layout, wrapped, details, deck, cues)
	if err != nil {
		t.Fatal(err)
	}

	s := &Server{kpopCache: newKpopSnapshots()}
	s.kpopCache.set("2026", "en", snap)

	req := httptest.NewRequest(http.MethodGet, "/kpopmaxxing/2026/wrapped.json?v=1&lang=en", nil)
	req.Header.Set("Accept-Encoding", "gzip")
	req.SetPathValue("season", "2026")
	rec := httptest.NewRecorder()
	if err := s.kpopArtifact("wrapped")(rec, req, &visitor{lang: "en"}); err != nil {
		t.Fatal(err)
	}
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	if got := rec.Header().Get("Content-Encoding"); got != "gzip" {
		t.Fatalf("Content-Encoding = %q, want gzip", got)
	}
	if got := rec.Header().Get("Cache-Control"); !strings.Contains(got, "immutable") {
		t.Fatalf("Cache-Control = %q, want immutable", got)
	}
	etag := rec.Header().Get("ETag")
	if etag == "" {
		t.Fatal("missing ETag")
	}

	reqUnversioned := httptest.NewRequest(http.MethodGet, "/kpopmaxxing/2026/wrapped.json", nil)
	reqUnversioned.SetPathValue("season", "2026")
	recUnversioned := httptest.NewRecorder()
	if err := s.kpopArtifact("wrapped")(recUnversioned, reqUnversioned, &visitor{lang: "en"}); err != nil {
		t.Fatal(err)
	}
	if got := recUnversioned.Header().Get("Cache-Control"); strings.Contains(got, "immutable") {
		t.Fatalf("unversioned Cache-Control = %q, must not be immutable", got)
	}

	req304 := httptest.NewRequest(http.MethodGet, "/kpopmaxxing/2026/wrapped.json?v=1&lang=en", nil)
	req304.Header.Set("If-None-Match", etag)
	req304.SetPathValue("season", "2026")
	rec304 := httptest.NewRecorder()
	if err := s.kpopArtifact("wrapped")(rec304, req304, &visitor{lang: "en"}); err != nil {
		t.Fatal(err)
	}
	if rec304.Code != http.StatusNotModified {
		t.Fatalf("status = %d, want 304", rec304.Code)
	}
}

func TestKpopmaxxingFilterDetails(t *testing.T) {
	sc := kpopmaxxing.Build2026Schema()
	ballots, cat := kpopmaxxing.GenerateSyntheticBallots(sc, 6, 7)
	wrapped, err := kpopmaxxing.ComputeWrapped(sc, ballots, cat, kpopmaxxing.CurationConfig{})
	if err != nil {
		t.Fatal(err)
	}
	details := kpopmaxxing.BuildDetails(sc, wrapped)
	filtered := filterDetails(details, view.KpopDetailsFilter{Artist: "no-such-artist-xyz"})
	for _, g := range filtered.Groups {
		for _, nm := range g.Nominations {
			if len(nm.Top) != 0 {
				t.Fatalf("expected 0 entries for impossible artist filter, got %d", len(nm.Top))
			}
		}
	}
}

func BenchmarkServePublishedWrapped(b *testing.B) {
	sc := kpopmaxxing.Build2026Schema()
	ballots, cat := kpopmaxxing.GenerateSyntheticBallots(sc, 30, 99)
	wrapped, err := kpopmaxxing.ComputeWrapped(sc, ballots, cat, kpopmaxxing.CurationConfig{})
	if err != nil {
		b.Fatal(err)
	}
	details := kpopmaxxing.BuildDetails(sc, wrapped)
	layout, err := kpopmaxxing.BuildLayout(kpopmaxxing.ResolveLocale(sc, "en"), kpopmaxxing.LayoutOptions{Strategy: sc.Layout.Strategy})
	if err != nil {
		b.Fatal(err)
	}
	deck, err := kpopmaxxing.BuildDeck(sc, wrapped, kpopmaxxing.SlidesConfig{}, "en")
	if err != nil {
		b.Fatal(err)
	}
	cues := kpopmaxxing.BuildCues(deck)
	snap, err := kpopmaxxing.BuildFrozenSnapshot(sc, layout, wrapped, details, deck, cues)
	if err != nil {
		b.Fatal(err)
	}

	s := &Server{kpopCache: newKpopSnapshots()}
	s.kpopCache.set("2026", "en", snap)
	v := &visitor{lang: "en"}
	handler := s.kpopArtifact("wrapped")

	req := httptest.NewRequest(http.MethodGet, "/kpopmaxxing/2026/wrapped.json", nil)
	req.Header.Set("Accept-Encoding", "gzip")
	req.SetPathValue("season", "2026")

	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		rec := httptest.NewRecorder()
		if err := handler(rec, req, v); err != nil {
			b.Fatal(err)
		}
		if rec.Code != http.StatusOK {
			b.Fatalf("status = %d", rec.Code)
		}
	}
}
