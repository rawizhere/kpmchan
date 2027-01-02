package web

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/rawizhere/pabochan/internal/awards"
	"github.com/rawizhere/pabochan/internal/kpop"
	"github.com/rawizhere/pabochan/internal/kpopmaxxing"
	"github.com/rawizhere/pabochan/internal/store"
	"github.com/rawizhere/pabochan/internal/store/storetest"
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

	s := &Server{Store: &store.Store{}, kpopCache: newKpopSnapshots()}
	s.kpopCache.set("2026", "en", snap, 0)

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

	s := &Server{Store: &store.Store{}, kpopCache: newKpopSnapshots()}
	s.kpopCache.set("2026", "en", snap, 0)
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

type failedCatalog struct{ kpop.Store }

func (failedCatalog) LoadCatalog(context.Context) (kpop.Snapshot, error) {
	return kpop.Snapshot{}, context.DeadlineExceeded
}

func TestSeasonPublication(t *testing.T) {
	ctx := t.Context()
	db := storetest.New(t, storetest.Relaxed())
	cat := kpop.NewService(kpop.NewStoreAdapter(db), nil, kpop.ServiceOptions{})
	if err := cat.Reload(ctx); err != nil {
		t.Fatal(err)
	}
	sc := kpopmaxxing.Build2026Schema()
	sc.Categories[0].Nominations[0].Title.Ru = "Проверка схемы"
	sc.MinFill = 100
	raw, err := json.Marshal(sc)
	if err != nil {
		t.Fatal(err)
	}
	id, err := db.CreateSeason(ctx, store.KpopSeason{Slug: "test", Status: "closed", Schema: raw, SchemaRev: 7, MinFill: 0})
	if err != nil {
		t.Fatal(err)
	}
	se, err := db.SeasonByID(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{"archived", "published"} {
		if err := db.SetSeasonStatus(ctx, id, bad); err == nil {
			t.Fatalf("direct transition to %s", bad)
		}
	}
	bad := kpop.NewService(failedCatalog{}, nil, kpop.ServiceOptions{})
	if _, err := awards.Save(ctx, db, bad, se, true); err == nil {
		t.Fatal("failed catalog reload ignored")
	}
	if _, err := awards.Save(ctx, db, nil, se, true); err == nil {
		t.Fatal("missing catalog ignored")
	}
	rows, _ := kpopmaxxing.GenerateSyntheticBallots(sc, 3, 7)
	for _, b := range rows {
		data, err := json.Marshal(b.State)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := db.CreateBallot(ctx, store.KpopBallot{SeasonID: id, PublicID: b.ID, State: data, EditSecretHash: []byte("test")}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := awards.Save(ctx, db, cat, se, true); err != nil {
		t.Fatal(err)
	}
	epoch := db.SeasonEpoch()
	if _, err := awards.Save(ctx, db, cat, se, true); err == nil {
		t.Fatal("published stale build")
	}
	if err := db.DeleteSeasonSnapshot(ctx, id); err == nil {
		t.Fatal("removed public snapshot")
	}
	if epoch != db.SeasonEpoch() {
		t.Fatal("rollback invalidated cache")
	}
	se, err = db.SeasonByID(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	s := Server{Deps: Deps{Store: db}, kpopCache: newKpopSnapshots()}
	for _, lang := range []string{"en", "ru", "ko"} {
		live, err := awards.Build(ctx, db, cat, se, lang)
		if err != nil {
			t.Fatal(err)
		}
		cold, err := s.seasonResults(ctx, se, lang, epoch)
		if err != nil {
			t.Fatal(err)
		}
		if cold.Rev != 8 || !bytes.Contains(cold.Schema.Raw, []byte("Проверка схемы")) {
			t.Fatal("stored schema ignored")
		}
		for _, kind := range []string{"layout", "deck", "details", "wrapped", "cues"} {
			if !bytes.Equal(pickArtifact(live, kind).Raw, pickArtifact(cold, kind).Raw) {
				t.Errorf("%s %s changed after snapshot round trip", lang, kind)
			}
		}
		if s.kpopCache.get(se.Slug, lang, epoch) != cold {
			t.Fatal("cache miss")
		}
	}
	if err := db.SetSeasonStatus(ctx, id, "archived"); err != nil {
		t.Fatal(err)
	}
	if err := db.SetSeasonStatus(ctx, id, "closed"); err == nil {
		t.Fatal("reopened archive")
	}
	if s.kpopCache.get(se.Slug, "ru", db.SeasonEpoch()) != nil {
		t.Fatal("served stale revision")
	}
	fresh := &kpopmaxxing.FrozenSnapshot{Rev: 9}
	s.kpopCache.set(se.Slug, "ru", fresh, db.SeasonEpoch())
	s.kpopCache.set(se.Slug, "ru", &kpopmaxxing.FrozenSnapshot{Rev: 8}, epoch)
	if s.kpopCache.get(se.Slug, "ru", db.SeasonEpoch()) != fresh {
		t.Fatal("late reader displaced current snapshot")
	}
}
