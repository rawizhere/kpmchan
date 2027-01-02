package kpopmaxxing

import (
	"fmt"
	"math/rand/v2"
	"reflect"
	"testing"
)

// Generated schemas and answers: what is accepted, scored and counted must agree.
func TestAnswerKeysProperty(t *testing.T) {
	types := []AnswerType{AnswerTypeRelease, AnswerTypeArtist, AnswerTypeIdol, AnswerTypeAgency, AnswerTypeText}
	suffixes := []string{"", "-artist", "-name", "-cap", "-note", "-group", "-junk"}
	r := rand.New(rand.NewPCG(1, 2))
	for i := range 10000 {
		sc := SeasonSchema{Slug: "s", Title: LocalizedText{En: "s"}, Categories: []Category{{Slug: "c", Name: LocalizedText{En: "c"}}}}
		for n := range 1 + r.IntN(3) {
			sc.Categories[0].Nominations = append(sc.Categories[0].Nominations, Nomination{
				Slug: fmt.Sprintf("n%d", n), Title: LocalizedText{En: "n"}, AnswerType: types[r.IntN(len(types))],
				LayoutKind: LayoutCard, SlotsCount: 1 + r.IntN(3), HasNote: r.IntN(2) == 0, Weight: 50, Enabled: r.IntN(5) > 0,
			})
		}
		if err := ValidateSchema(sc); err != nil {
			t.Fatal(err)
		}
		fields, slots := BallotKeys(sc)
		texts := map[string]string{"avatar-cap": "nick"}
		junk := map[string]string{}
		for _, n := range sc.Categories[0].Nominations {
			for _, key := range AnswerKeys(n) {
				if slots[key] != n.Enabled {
					t.Fatalf("case %d: slot %s accepted=%v enabled=%v", i, key, slots[key], n.Enabled)
				}
				for _, suffix := range suffixes {
					if r.IntN(2) == 0 {
						junk[key+suffix] = []string{"IVE", "Wonyoung", "x (y)", " "}[r.IntN(4)]
					}
				}
			}
		}
		for k, v := range junk {
			if fields[k] {
				texts[k] = v
			}
		}

		wrap := func(texts map[string]string) WrappedResult {
			w, err := ComputeWrapped(sc, []Ballot{{ID: "b", State: BallotState{Texts: texts}}}, nil, CurationConfig{})
			if err != nil {
				t.Fatalf("case %d: %v", i, err)
			}
			return w
		}
		all := map[string]string{"avatar-cap": "nick"}
		for k, v := range junk {
			all[k] = v
		}
		if !reflect.DeepEqual(wrap(texts), wrap(all)) {
			t.Fatalf("case %d: scoring reads a field the save refuses: %v", i, all)
		}

		items := FillItems(sc)
		local := ResolveLocale(sc, "en")
		if !reflect.DeepEqual(items, localizedFillItems(local)) {
			t.Fatalf("case %d: poster and schema count different items", i)
		}
		done := 0
		for _, item := range items {
			full := true
			for _, f := range item {
				if !fields[f] {
					t.Fatalf("case %d: required field %s is refused", i, f)
				}
				full = full && texts[f] != "" && texts[f] != " "
			}
			if full {
				done++
			}
		}
		if got := CountFilled(items, texts); got != done {
			t.Fatalf("case %d: filled %d, want %d", i, got, done)
		}
		answered := ResolveAnsweredSlugs(sc, []string{sc.Categories[0].Nominations[0].Slug + "-nope"})
		for f := range fields {
			if f != "avatar-cap" && f != "theme" && len(ResolveAnsweredSlugs(sc, []string{f})) != 1 {
				t.Fatalf("case %d: accepted field %s names no nomination", i, f)
			}
		}
		if len(answered) != 0 {
			t.Fatalf("case %d: unknown key resolved", i)
		}
	}
}

func TestReservedBallotSlots(t *testing.T) {
	for _, slug := range []string{"avatar", "albums-1"} {
		sc := Build2026Schema()
		n := sc.Categories[0].Nominations[0]
		n.Slug, n.SlotsCount = slug, 1
		sc.Categories[0].Nominations = append(sc.Categories[0].Nominations, n)
		if err := ValidateSchema(sc); err == nil {
			t.Errorf("accepted colliding slot %s", slug)
		}
	}
}
