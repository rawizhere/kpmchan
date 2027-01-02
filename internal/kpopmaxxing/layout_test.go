package kpopmaxxing

import (
	"fmt"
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
	f.Add(uint8(1), uint8(1), uint8(1))
	f.Add(uint8(4), uint8(16), uint8(5))
	f.Add(uint8(12), uint8(40), uint8(10))
	f.Fuzz(func(t *testing.T, nCats, nNoms, nSlots uint8) {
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
			Layout:   LayoutConfig{Strategy: LayoutStrategyGridFlow, Width: 6000, Height: 3000},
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
				cat.Nominations = append(cat.Nominations, Nomination{
					Slug:       fmt.Sprintf("item-%d", nomIdx),
					Title:      LocalizedText{En: fmt.Sprintf("Item %d", nomIdx)},
					AnswerType: AnswerTypeArtist,
					LayoutKind: LayoutCard,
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
	})
}

func assertLayoutInvariants(t *testing.T, plan LayoutPlan) {
	t.Helper()
	seen := make(map[string]bool, len(plan.Elements))
	var imgs []Element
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
		if e.Kind == "img" {
			imgs = append(imgs, e)
		}
	}
	for i := range imgs {
		a := imgs[i].Rect
		for j := i + 1; j < len(imgs); j++ {
			b := imgs[j].Rect
			overlapX := a[0] < b[0]+b[2]-eps && b[0] < a[0]+a[2]-eps
			overlapY := a[1] < b[1]+b[3]-eps && b[1] < a[1]+a[3]-eps
			if overlapX && overlapY {
				t.Fatalf("image elements %q (%v) and %q (%v) overlap", imgs[i].ID, a, imgs[j].ID, b)
			}
		}
	}
}
