package kpop_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/rawizhere/pabochan/internal/board"
	"github.com/rawizhere/pabochan/internal/kpop"
	"github.com/rawizhere/pabochan/internal/store"
	"github.com/rawizhere/pabochan/internal/store/storetest"
)

type chart struct {
	rows []kpop.ArtistPlay
	err  error
}

func (chart) Name() string { return "chart" }

func (c chart) FetchChart(context.Context) ([]kpop.ArtistPlay, error) { return c.rows, c.err }

func TestStoreAdapterKeepsCatalogFacts(t *testing.T) {
	db, _ := storetest.Open(t, board.DefaultSettings())
	ctx := t.Context()
	parent, err := db.UpsertKpopArtist(ctx, store.KpopArtist{Name: "NCT", CompanyRaw: "SM Entertainment", Kind: "unit", Source: "manual"})
	if err != nil {
		t.Fatal(err)
	}
	unit, err := db.UpsertKpopArtist(ctx, store.KpopArtist{Name: "NCT DREAM", ParentArtistID: &parent})
	if err != nil {
		t.Fatal(err)
	}
	adapter := kpop.NewStoreAdapter(db, nil)
	if err := adapter.SaveEnrichResults(ctx, []kpop.EnrichResult{{
		ArtistID: parent, NameKO: "엔시티", DebutDate: "2016-04-09", DisbandedDate: "2099-01-01",
		Fandom: "NCTzen", SpotifyID: "sp", YouTubeID: "yt",
	}}); err != nil {
		t.Fatal(err)
	}
	if _, err := db.UpsertKpopArtist(ctx, store.KpopArtist{ID: parent, Name: "NCT"}); err != nil {
		t.Fatal(err)
	}
	rows, err := db.ListKpopArtists(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range rows {
		if r.ID == parent && (r.Kind != "unit" || r.Source != "manual" || r.CompanyRaw != "SM Entertainment") {
			t.Fatalf("sparse upsert erased facts: %+v", r)
		}
	}
	if _, err := db.UpsertKpopAgency(ctx, store.KpopAgency{Slug: "sm", Name: "SM Entertainment"}); err != nil {
		t.Fatal(err)
	}
	if _, err := db.UpsertKpopMV(ctx, store.KpopMV{Day: time.Now(), Artist: "NCT DREAM", ArtistID: &unit, Kind: "mv", Title: "Candy", YouTube: "v1"}); err != nil {
		t.Fatal(err)
	}
	if err := db.UpsertKpopTrack(ctx, store.KpopTrack{SongKey: "raw", Artist: "NCT DREAM", Name: "Candy", TrackID: "live"}); err != nil {
		t.Fatal(err)
	}
	plays := int64(42)
	if err := db.UpdateTrackPlays(ctx, store.TrackPlaysUpdate{SongKey: "raw", Plays: &plays, Source: "staff", Date: "2026-12-01"}); err != nil {
		t.Fatal(err)
	}

	if err := adapter.SaveIdols(ctx, []kpop.Idol{{Slug: "idol", StageName: "Stage", ArtistID: unit, Source: kpop.SourceKastden, IdolProfile: kpop.IdolProfile{RealName: "Test Name", RealNameKO: "테스트", HeightCM: 170, Country: "KR", MBTI: "ENTP", BirthDate: "2000-05-04"}}}); err != nil {
		t.Fatal(err)
	}
	svc := kpop.NewService(adapter, kpop.ServiceOptions{Plays: []kpop.PlaysProvider{
		chart{rows: []kpop.ArtistPlay{{ArtistName: "nct", MonthlyPlays: 900}, {ArtistName: "NCT Dream", MonthlyPlays: 100}, {ArtistName: "Stranger", MonthlyPlays: 5}}},
	}})
	if n, err := svc.RefreshPlays(ctx); err != nil || n != 2 {
		t.Fatalf("RefreshPlays = %d, %v", n, err)
	}
	cat := svc.Catalog()
	a, ok := cat.ResolveArtist("엔시티")
	if !ok || a.DebutDate != "2016-04-09" || a.DisbandedDate != "2099-01-01" || a.Fandom != "NCTzen" || a.SpotifyID != "sp" || a.YouTubeID != "yt" || a.Popularity != 100 {
		t.Fatalf("stored artist facts = %+v", a)
	}
	look := kpop.NewCatalogAdapter(cat)
	if got, ok := look.IdolFacts("테스트", "NCT DREAM"); !ok || got.MBTI != "ENTP" || got.Born != "2000-05-04" || got.Country != "KR" || got.Height != 170 {
		t.Fatalf("idol facts = %+v", got)
	}
	if hits := cat.SearchIdols("Test Name", 5); len(hits) != 1 || hits[0].Name != "Stage" {
		t.Fatalf("real name search = %+v", hits)
	}
	if got := look.GroupsIn("NCT DREAM & Stranger (KR)"); len(got) != 1 || got[0].Name != "NCT" {
		t.Fatalf("GroupsIn = %+v", got)
	}
	if name, ok := look.AgencyCanonical("sm"); !ok || name != "SM Entertainment" {
		t.Fatalf("AgencyCanonical = %q, %v", name, ok)
	}
	key := kpop.TrackKey(cat, "NCT DREAM", "Candy")
	if info, ok := look.SongPlays(key); !ok || info.Plays != 42 || info.Source != "staff" || info.Date != "2026-12-01" {
		t.Fatalf("SongPlays(%q) = %+v, %v", key, info, ok)
	}
	if err := db.UpsertKpopTrack(ctx, store.KpopTrack{SongKey: "raw", Artist: "NCT DREAM", Name: "Candy", TrackID: "studio"}); err != nil {
		t.Fatal(err)
	}
	if tracks, err := db.ListKpopTracks(ctx); err != nil || len(tracks) != 1 || tracks[0].Plays != nil {
		t.Fatalf("another recording kept the plays of the old one: %+v, %v", tracks, err)
	}
	if _, ok := kpop.MatchSong(cat, "NCT", "candy"); !ok {
		t.Fatal("subunit MV not found under its parent")
	}

	for _, bad := range []chart{{err: errors.New("down")}, {rows: []kpop.ArtistPlay{{ArtistName: "unknown", TotalPlays: 2}}}, {}} {
		failing := kpop.NewService(adapter, kpop.ServiceOptions{Plays: []kpop.PlaysProvider{bad}})
		if _, err := failing.RefreshPlays(ctx); err == nil {
			t.Fatalf("chart %+v: want error", bad)
		}
	}
	if got, err := db.KpopArtistPopularity(ctx); err != nil || got[parent] != 100 {
		t.Fatalf("a failed refresh must keep stored charts: %v, %v", got, err)
	}
}
