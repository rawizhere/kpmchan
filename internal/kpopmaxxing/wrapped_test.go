package kpopmaxxing

import (
	"fmt"
	"testing"
)

func TestWrappedParity(t *testing.T) {
	if got := PlacePoints(0, 1); got != 100 {
		t.Fatalf("PlacePoints(0,1) = %d, want 100", got)
	}
	if got := PlacePoints(0, 5); got != 100 {
		t.Fatalf("PlacePoints(0,5) = %d, want 100", got)
	}
	if got := PlacePoints(4, 5); got != 30 {
		t.Fatalf("PlacePoints(4,5) = %d, want 30", got)
	}
	if got := PlacePoints(1, 5); got != 83 {
		t.Fatalf("PlacePoints(1,5) = %d, want 83", got)
	}
	if got := PlacePoints(11, 12); got != 30 {
		t.Fatalf("PlacePoints(11,12) = %d, want 30", got)
	}

	if got := RoundToEvenInt(12.5); got != 12 {
		t.Fatalf("RoundToEvenInt(12.5) = %d, want 12", got)
	}
	if got := RoundToEvenInt(13.5); got != 14 {
		t.Fatalf("RoundToEvenInt(13.5) = %d, want 14", got)
	}

	nfd := "가"
	nfc := "가"
	if Squash(nfd) != Squash(nfc) {
		t.Fatalf("NFC squash mismatch: %q != %q", Squash(nfd), Squash(nfc))
	}
	if NormalizeText("Straße") != "strasse" {
		t.Fatalf("casefold mismatch: got %q, want %q", NormalizeText("Straße"), "strasse")
	}

	schema := Build2026Schema()
	cat := &StaticCatalog{
		Groups: map[string]ArtistInfo{
			"aespa":       {Key: "aespa", Name: "aespa", Agency: "SM Entertainment", Gen: 4},
			"ive":         {Key: "ive", Name: "IVE", Agency: "Starship Entertainment", Gen: 4},
			"nmixx":       {Key: "nmixx", Name: "NMIXX", Agency: "JYP Entertainment", Gen: 4},
			"lesserafim":  {Key: "lesserafim", Name: "LE SSERAFIM", Agency: "Source Music", Gen: 4},
			"babymonster": {Key: "babymonster", Name: "BABYMONSTER", Agency: "YG Entertainment", Gen: 5},
		},
		Stages:   map[string]string{"karina": "aespa", "wonyoung": "IVE"},
		Solos:    map[string]string{"iu": "IU"},
		Agencies: map[string]string{"sm": "SM Entertainment", "smentertainment": "SM Entertainment"},
		Holdings: map[string]string{"Source Music": "HYBE"},
		Pop:      map[string]int{"aespa": 90, "IVE": 85, "NMIXX": 70, "LE SSERAFIM": 88, "BABYMONSTER": 75},
		Albums: map[string][]AlbumTrack{
			"aespa|whiplash": {{Artist: "aespa", Name: "Kill It"}},
		},
	}

	ballots := []Ballot{
		{
			ID: "b1",
			State: BallotState{
				Theme: "neon",
				Texts: map[string]string{
					"avatar-cap":      "@Alice",
					"albums-1-artist": "aespa", "albums-1-name": "Whiplash",
					"tracks-1-artist": "aespa", "tracks-1-name": "Supernova",
					"tracks-2-artist": "aespa", "tracks-2-name": "Supernova (Remix)",
					"tracks-3-artist": "IVE", "tracks-3-name": "HEYA",
					"tracks-4-artist": "NMIXX", "tracks-4-name": "See that",
					"tracks-5-artist": "LE SSERAFIM", "tracks-5-name": "CRAZY",
					"tracks-6-artist": "BABYMONSTER", "tracks-6-name": "DRIP",
					"tracks-7-artist": "aespa", "tracks-7-name": "Armageddon",
					"tracks-8-artist": "IVE", "tracks-8-name": "Accendio",
					"tracks-9-artist": "NMIXX", "tracks-9-name": "DASH",
					"group-cap": "aespa",
					"solo-cap":  "Karina (aespa)",
					"idol-cap":  "Karina",
					"flop-cap":  "BABYMONSTER",
					"loss-cap":  "NMIXX",
				},
			},
			Images: map[string]string{"avatar-img": "/img/alice.webp"},
		},
		{
			ID: "b2",
			State: BallotState{
				Theme: "gold",
				Texts: map[string]string{
					"avatar-cap":      "Bob",
					"albums-1-artist": "aespa", "albums-1-name": "Whiplash",
					"tracks-1-artist": "aespa", "tracks-1-name": "Supernova",
					"group-cap": "IVE",
					"debut-cap": "NMIXX",
					"idol-cap":  "Wonyoung", "idol-group": "IVE",
					"flop-cap":       "BABYMONSTER",
					"shame-year-cap": "BABYMONSTER",
				},
			},
		},
		{
			ID: "b3",
			State: BallotState{
				Texts: map[string]string{
					"avatar-cap": "Charlie",
					"group-cap":  "BABYMONSTER",
					"flop-cap":   "BABYMONSTER",
				},
			},
		},
	}

	res, err := ComputeWrapped(schema, ballots, cat, CurationConfig{})
	if err != nil {
		t.Fatalf("ComputeWrapped: %v", err)
	}
	if res.Forms != 3 {
		t.Fatalf("Forms = %d, want 3", res.Forms)
	}

	if got := res.People["Alice"].Image; got != "/img/alice.webp" {
		t.Fatalf("Alice avatar = %q, want /img/alice.webp", got)
	}

	foundGroup := false
	for _, nm := range res.Nominations {
		if nm.Slug == "solo" && len(nm.Top) == 1 {
			foundGroup = len(nm.Top[0].Credit) == 1 && nm.Top[0].Credit[0] == "aespa"
		}
	}
	if !foundGroup {
		t.Fatalf("expected solo answer Karina (aespa) to credit aespa")
	}

	for _, a := range res.Artists {
		if a.Name == "BABYMONSTER" {
			if a.Points != 107 {
				t.Fatalf("BABYMONSTER points = %d, want 107 (negative noms excluded)", a.Points)
			}
		}
	}

	if res.People["Alice"].Pop == nil {
		t.Fatalf("expected Alice to have pop score with >=10 known-artist answers")
	}
	if res.People["Bob"].Pop != nil {
		t.Fatalf("expected Bob NOT to have pop score with <10 answers, got %d", *res.People["Bob"].Pop)
	}

	foundAlbumTrack := false
	for _, s := range res.Songs {
		if s.Name == "Kill It" {
			foundAlbumTrack = s.Points == 100 && s.Votes == 2
		}
	}
	if !foundAlbumTrack {
		t.Fatalf("expected album track Kill It with 100 pts / 2 votes")
	}

	if len(res.Matches) != 2 || res.Matches[0].Pair != [2]string{"Alice", "Bob"} || res.Matches[1].Pair != [2]string{"Alice", "Charlie"} {
		t.Fatalf("unexpected matches: %+v", res.Matches)
	}
	details := BuildDetails(schema, res)
	for _, p := range details.People {
		if p.Nick == "Alice" && p.ClosestPeer != "Bob" {
			t.Fatalf("Alice closest peer = %q, want Bob", p.ClosestPeer)
		}
		if p.Nick == "Bob" && p.ClosestPeer != "Alice" {
			t.Fatalf("Bob closest peer = %q, want Alice", p.ClosestPeer)
		}
		if p.Nick == "Charlie" && p.ClosestPeer != "Alice" {
			t.Fatalf("Charlie closest peer = %q, want Alice", p.ClosestPeer)
		}
	}
}

func TestAnswersLockNominations(t *testing.T) {
	sc := Build2026Schema()
	n := &sc.Categories[0].Nominations[0]
	n.Slug, n.SlotsCount, n.AnswerType, n.ScoreRole = "test", 3, AnswerTypeIdol, ScoreRoleNone
	edit := func(change func(*Nomination)) SeasonSchema {
		next := CloneSchema(sc, sc.Slug)
		change(&next.Categories[0].Nominations[0])
		return next
	}
	for name, c := range map[string]struct {
		next     SeasonSchema
		answered []string
		ok       bool
	}{
		"title":                 {edit(func(n *Nomination) { n.Title.En = "New" }), []string{"test-3-cap"}, true},
		"more slots":            {edit(func(n *Nomination) { n.SlotsCount = 4 }), []string{"test-3-cap"}, true},
		"drop an empty slot":    {edit(func(n *Nomination) { n.SlotsCount = 2 }), []string{"test-1-cap"}, true},
		"drop an answered slot": {edit(func(n *Nomination) { n.SlotsCount = 2 }), []string{"test-3-cap"}, false},
		"drop a picture":        {edit(func(n *Nomination) { n.SlotsCount = 2 }), []string{"test-3"}, false},
		"one slot":              {edit(func(n *Nomination) { n.SlotsCount = 1 }), []string{"test-1-cap"}, false},
		"answer type":           {edit(func(n *Nomination) { n.AnswerType = AnswerTypeArtist }), []string{"test-1-cap"}, false},
		"slug":                  {edit(func(n *Nomination) { n.Slug = "other" }), []string{"test-1-cap"}, false},
		"slug without answers":  {edit(func(n *Nomination) { n.Slug = "other" }), nil, true},
	} {
		for _, status := range []SeasonStatus{StatusDraft, StatusOpen, StatusClosed} {
			if err := CanMutate(sc, c.next, status, c.answered); (err == nil) != c.ok {
				t.Errorf("%s, %s: %v", status, name, err)
			}
		}
	}
	if err := CanMutate(sc, sc, StatusPublished, nil); err == nil {
		t.Error("public results changed")
	}
}

func FuzzScoringInvariants(f *testing.F) {
	f.Add(uint8(3), uint8(4), uint8(2), int64(42))
	f.Add(uint8(1), uint8(1), uint8(1), int64(7))
	f.Add(uint8(6), uint8(12), uint8(5), int64(999))
	f.Fuzz(func(t *testing.T, nCats, nForms, nSlots uint8, seed int64) {
		cats := int(nCats%4) + 1
		forms := int(nForms%12) + 1
		slots := int(nSlots%5) + 1
		schema := SeasonSchema{
			SeasonID: "fuzz",
			Slug:     "fuzz",
			Title:    LocalizedText{En: "Fuzz"},
			MinFill:  int(nForms % 50),
		}
		types := []AnswerType{AnswerTypeRelease, AnswerTypeArtist, AnswerTypeIdol, AnswerTypeAgency, AnswerTypeText}
		sents := []Sentiment{SentimentPositive, SentimentNeutral, SentimentNegative}
		for c := range cats {
			cat := Category{
				Slug: fmt.Sprintf("cat-%d", c),
				Name: LocalizedText{En: fmt.Sprintf("Cat %d", c)},
			}
			cat.Nominations = append(cat.Nominations, Nomination{
				Slug:       fmt.Sprintf("nom-%d", c),
				Title:      LocalizedText{En: fmt.Sprintf("Nom %d", c)},
				AnswerType: types[c%len(types)],
				LayoutKind: LayoutCard,
				SlotsCount: slots,
				Weight:     (c%4 + 1) * 25,
				Sentiment:  sents[c%len(sents)],
				Enabled:    true,
			})
			schema.Categories = append(schema.Categories, cat)
		}
		ballots, catLookup := GenerateSyntheticBallots(schema, forms, seed)
		for _, b := range ballots {
			pct := ComputeFillPercent(schema, b.State)
			if pct < 0 || pct > 100 {
				t.Fatalf("fill percent out of bounds: %d", pct)
			}
		}
		res, err := ComputeWrapped(schema, ballots, catLookup, CurationConfig{})
		if err != nil {
			t.Fatalf("ComputeWrapped: %v", err)
		}
		for _, nm := range res.Nominations {
			for _, entry := range nm.Top {
				if entry.Points < 0 {
					t.Fatalf("negative entry points in %s: %d", nm.Slug, entry.Points)
				}
				if entry.Votes != len(entry.Voters) {
					t.Fatalf("votes mismatch in %s: %d != %d", nm.Slug, entry.Votes, len(entry.Voters))
				}
			}
		}
		for i := 1; i < len(res.Artists); i++ {
			prev, cur := res.Artists[i-1], res.Artists[i]
			pSingle, cSingle := prev.People < 2, cur.People < 2
			if pSingle && !cSingle {
				t.Fatalf("single-voter artist ranked before multi-voter artist")
			}
			if pSingle == cSingle && prev.Points < cur.Points {
				t.Fatalf("artist points not monotonic: %d < %d", prev.Points, cur.Points)
			}
		}
	})
}

func BenchmarkComputeWrapped(b *testing.B) {
	schema := Build2026Schema()
	ballots, cat := GenerateSyntheticBallots(schema, 200, 2026)
	b.ResetTimer()
	for b.Loop() {
		res, err := ComputeWrapped(schema, ballots, cat, CurationConfig{})
		if err != nil {
			b.Fatalf("ComputeWrapped: %v", err)
		}
		if res.Forms != 200 {
			b.Fatalf("Forms = %d, want 200", res.Forms)
		}
	}
}
