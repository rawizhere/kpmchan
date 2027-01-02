package kpop

import (
	"fmt"
	"testing"
)

func buildRealisticSnapshot() Snapshot {
	snap := Snapshot{
		Artists:  make([]Artist, 0, 520),
		Idols:    make([]Idol, 0, 1600),
		Agencies: make([]Agency, 0, 120),
		MVs:      make([]MV, 0, 1100),
		Tracks:   make([]Track, 0, 500),
	}
	for i := range 120 {
		snap.Agencies = append(snap.Agencies, Agency{
			ID:      int64(i + 1),
			Slug:    fmt.Sprintf("agency-%d", i),
			Name:    fmt.Sprintf("Agency %d Entertainment", i),
			Aliases: []string{fmt.Sprintf("AG%d", i)},
		})
	}
	for i := range 520 {
		a := Artist{
			ID:         int64(i + 1),
			Slug:       fmt.Sprintf("artist-%d", i),
			Name:       fmt.Sprintf("Group%d", i),
			NameKO:     fmt.Sprintf("그룹%d", i),
			Aliases:    []string{fmt.Sprintf("GRP %d", i)},
			AgencyID:   int64(i%120 + 1),
			AgencyName: fmt.Sprintf("Agency %d Entertainment", i%120),
			DebutDate:  fmt.Sprintf("%d-01-01", 2010+i%16),
		}
		if i%2 == 0 {
			a.DisbandedDate = ""
		} else if i%10 == 1 {
			a.DisbandedDate = "2022-05-01"
		}
		snap.Artists = append(snap.Artists, a)
	}
	snap.Artists = append(snap.Artists,
		Artist{ID: 9001, Slug: "aespa", Name: "aespa", NameKO: "에스파", AgencyName: "SM Entertainment", DebutDate: "2020-11-17"},
		Artist{ID: 9002, Slug: "le-sserafim", Name: "LE SSERAFIM", NameKO: "르세라핌", AgencyName: "Source Music", DebutDate: "2022-05-02"},
		Artist{ID: 9003, Slug: "ive", Name: "IVE", NameKO: "아이브", AgencyName: "Starship Entertainment", DebutDate: "2021-12-01"},
		Artist{ID: 9004, Slug: "nct-dream", Name: "NCT DREAM", ParentArtistID: 9005, DebutDate: "2016-08-25"},
		Artist{ID: 9005, Slug: "nct", Name: "NCT", DebutDate: "2016-04-09"},
	)
	for i := range 1600 {
		snap.Idols = append(snap.Idols, Idol{
			ID:         int64(i + 1),
			Slug:       fmt.Sprintf("idol-%d", i),
			StageName:  fmt.Sprintf("Stage%d", i),
			RealName:   fmt.Sprintf("Kim Member %d", i),
			ArtistID:   int64(i%520 + 1),
			ArtistName: fmt.Sprintf("Group%d", i%520),
		})
	}
	snap.Idols = append(snap.Idols,
		Idol{ID: 8001, Slug: "aespa_karina", StageName: "Karina", RealName: "Yu Jimin", ArtistID: 9001, ArtistName: "aespa"},
		Idol{ID: 8002, Slug: "blackpink_rose", StageName: "ROSÉ", RealName: "Park Chaeyoung", ArtistID: 9003, ArtistName: "IVE"},
	)
	for i := range 1100 {
		snap.MVs = append(snap.MVs, MV{
			ID:        int64(i + 1),
			YouTubeID: fmt.Sprintf("yt%09d", i),
			ArtistID:  int64(i%520 + 1),
			Artist:    fmt.Sprintf("Group%d", i%520),
			Title:     fmt.Sprintf("Title Track %d", i),
			Aliases:   []string{fmt.Sprintf("Alt Title %d", i)},
		})
	}
	return snap
}

func TestNormalizeAndMatch(t *testing.T) {
	if got := Normalize("LE SSERAFIM"); got != "lesserafim" {
		t.Fatalf("Normalize(LE SSERAFIM) = %q, want lesserafim", got)
	}
	if got := Normalize("ROSÉ"); got != "rosé" {
		t.Fatalf("Normalize(ROSÉ) = %q, want rosé", got)
	}
	if got := Normalize("Ha & Ha"); got != "haha" {
		t.Fatalf("Normalize(Ha & Ha) = %q, want haha", got)
	}

	cat := NewCatalog(buildRealisticSnapshot())

	if a, ok := cat.ResolveArtist("le-sserafim!"); !ok || a.Name != "LE SSERAFIM" {
		t.Fatalf("ResolveArtist failed: %+v, %v", a, ok)
	}
	if groups := ResolveGroupsIn(cat, "NCT DREAM"); len(groups) != 1 || groups[0].ID != 9005 {
		t.Fatalf("expected subunit NCT DREAM to credit parent NCT (9005), got %+v", groups)
	}
	if groups := ResolveGroupsIn(cat, "Karina (aespa)"); len(groups) != 1 || groups[0].Name != "aespa" {
		t.Fatalf("expected Karina (aespa) -> aespa, got %+v", groups)
	}
	if groups := ResolveGroupsIn(cat, "IVE (JP)"); len(groups) != 1 || groups[0].Name != "IVE" {
		t.Fatalf("expected IVE (JP) -> IVE, got %+v", groups)
	}
	if ag, ok := cat.ResolveAgency("Agency 1"); !ok || ag.Name != "Agency 1 Entertainment" {
		t.Fatalf("ResolveAgency failed: %+v, %v", ag, ok)
	}
	artist, title := StripFeaturing("LE SSERAFIM, Aliyah's Interlude", "Saki (feat. Aliyah's Interlude)")
	if artist != "LE SSERAFIM" || title != "Saki" {
		t.Fatalf("StripFeaturing got (%q, %q)", artist, title)
	}
	if got := TrackKey(cat, "LE SSERAFIM, Aliyah's Interlude", "Saki (feat. Aliyah's Interlude)"); got != "lesserafim|saki" {
		t.Fatalf("TrackKey = %q, want lesserafim|saki", got)
	}
	if hits := cat.SearchArtists("aes", 5); len(hits) == 0 || hits[0].Name != "aespa" {
		t.Fatalf("SearchArtists(aes) = %+v", hits)
	}
	if hits := cat.SearchIdols("kari", 5); len(hits) == 0 || hits[0].Name != "Karina" {
		t.Fatalf("SearchIdols(kari) = %+v", hits)
	}
}

func BenchmarkCatalogSearch(b *testing.B) {
	cat := NewCatalog(buildRealisticSnapshot())
	b.Run("ArtistsPrefix", func(b *testing.B) {
		b.ReportAllocs()
		for range b.N {
			_ = cat.SearchArtists("group25", 10)
		}
	})
	b.Run("IdolsPrefix", func(b *testing.B) {
		b.ReportAllocs()
		for range b.N {
			_ = cat.SearchIdols("stage12", 10)
		}
	})
	b.Run("MVsSubstring", func(b *testing.B) {
		b.ReportAllocs()
		for range b.N {
			_ = cat.SearchMVs("track 42", 10)
		}
	})
	b.Run("AgenciesPrefix", func(b *testing.B) {
		b.ReportAllocs()
		for range b.N {
			_ = cat.SearchAgencies("agency 1", 10)
		}
	})
}
