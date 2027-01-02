package kpopmaxxing

import (
	"fmt"
	"strings"
	"testing"
)

func TestClassic2026Layout(t *testing.T) {
	schema := Build2026Schema()
	loc := ResolveLocale(schema, "en")
	plan, err := BuildLayout(loc, LayoutOptions{})
	if err != nil {
		t.Fatalf("BuildLayout: %v", err)
	}
	if plan.Strategy != LayoutStrategyClassic2026 {
		t.Fatalf("strategy = %q, want classic_2026", plan.Strategy)
	}
	if plan.Canvas.Width != 6000 || plan.Canvas.Height != 3000 {
		t.Fatalf("canvas = %+v, want 6000x3000", plan.Canvas)
	}
	assertLayoutInvariants(t, plan)
}

func FuzzLayoutInvariants(f *testing.F) {
	f.Add(uint8(12), uint8(39), uint8(9), uint8(3), uint8(5), uint8(0))
	f.Add(uint8(4), uint8(16), uint8(9), uint8(129), uint8(2), uint8(0))
	f.Add(uint8(4), uint8(16), uint8(1), uint8(129), uint8(2), uint8(3))
	layoutKinds := []LayoutKind{LayoutCard, LayoutCovers, LayoutTracks, LayoutHero, LayoutWide, LayoutGroup}
	answerTypes := []AnswerType{AnswerTypeArtist, AnswerTypeRelease, AnswerTypeIdol, AnswerTypeAgency, AnswerTypeText}
	f.Fuzz(func(t *testing.T, nCats, nNoms, nSlots, kindSeed, typeSeed, size uint8) {
		cats := int(nCats%12) + 1
		totalNoms := int(nNoms%40) + 1
		if totalNoms < cats {
			cats = totalNoms
		}
		slots := int(nSlots%10) + 1

		schema := SeasonSchema{
			SeasonID: "fuzz",
			Slug:     "fuzz",
			Title:    LocalizedText{En: "Fuzz Poster"},
			Layout:   LayoutConfig{Strategy: LayoutStrategyGridFlow, Width: 6000 / (int(size%5) + 1), Height: 3000 / (int(size/5%3) + 1)},
		}
		if kindSeed >= 128 {
			schema.Layout.Strategy = LayoutStrategyClassic2026
		}
		remaining := totalNoms
		nomIdx := 0
		for c := range cats {
			take := remaining / (cats - c)
			if take < 1 {
				take = 1
			}
			remaining -= take
			cat := Category{
				Slug: fmt.Sprintf("cat-%d", c),
				Name: LocalizedText{En: fmt.Sprintf("Category %d", c)},
			}
			for range take {
				kind := layoutKinds[(int(kindSeed)+nomIdx)%len(layoutKinds)]
				atype := answerTypes[(int(typeSeed)+nomIdx)%len(answerTypes)]
				cat.Nominations = append(cat.Nominations, Nomination{
					Slug:       fmt.Sprintf("item-%d", nomIdx),
					Title:      LocalizedText{En: fmt.Sprintf("Item %d", nomIdx)},
					AnswerType: atype,
					LayoutKind: kind,
					SlotsCount: slots,
					Enabled:    true,
				})
				nomIdx++
			}
			schema.Categories = append(schema.Categories, cat)
		}
		loc := ResolveLocale(schema, "en")
		plan, err := BuildLayout(loc, LayoutOptions{})
		if err != nil {
			t.Fatalf("BuildLayout: %v", err)
		}
		assertLayoutInvariants(t, plan)
		drawn := make(map[string]bool)
		for _, e := range plan.Elements {
			drawn[e.ID] = true
		}
		for _, fields := range FillItems(schema) {
			for _, field := range fields {
				if !drawn[field] {
					t.Fatalf("%s poster has no place for %q", plan.Strategy, field)
				}
			}
		}
	})
}

func elementSlotKey(id string) string {
	for _, s := range []string{"-nb", "-nbox", "-note", "-box", "-cap", "-artist", "-name", "-img", "-bg", "-pos", "-line", "-title", "-cat", "-n"} {
		if trimmed, ok := strings.CutSuffix(id, s); ok {
			return trimmed
		}
	}
	return id
}

func assertLayoutInvariants(t *testing.T, plan LayoutPlan) {
	t.Helper()
	seen := make(map[string]bool, len(plan.Elements))
	const eps = 1e-6
	for _, e := range plan.Elements {
		if seen[e.ID] {
			t.Fatalf("duplicate element id %q", e.ID)
		}
		seen[e.ID] = true
		x, y, w, h := e.Rect[0], e.Rect[1], e.Rect[2], e.Rect[3]
		if x < -eps || y < -eps || w < -eps || h < -eps || x+w > plan.Canvas.Width+eps || y+h > plan.Canvas.Height+eps {
			t.Fatalf("element %q overflows canvas %+v: rect=%v", e.ID, plan.Canvas, e.Rect)
		}
	}
	for i := range plan.Elements {
		ea := plan.Elements[i]
		ka := elementSlotKey(ea.ID)
		a := ea.Rect
		for j := i + 1; j < len(plan.Elements); j++ {
			eb := plan.Elements[j]
			if ka == elementSlotKey(eb.ID) {
				continue
			}
			if ea.Kind == "line" || eb.Kind == "line" {
				continue
			}
			b := eb.Rect
			overlapX := a[0] < b[0]+b[2]-eps && b[0] < a[0]+a[2]-eps
			overlapY := a[1] < b[1]+b[3]-eps && b[1] < a[1]+a[3]-eps
			if overlapX && overlapY {
				t.Fatalf("elements %q (%v) and %q (%v) overlap", ea.ID, a, eb.ID, b)
			}
		}
	}
}
