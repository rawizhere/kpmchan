package kpopmaxxing

import (
	"fmt"
	"math"
	"sync"
)

// Rect is an integer-or-float rectangle [x, y, w, h] on the poster canvas.
type Rect [4]float64

type Element struct {
	ID      string     `json:"id"`
	Kind    string     `json:"k"`
	Rect    Rect       `json:"r"`
	Text    string     `json:"t,omitempty"`
	Font    string     `json:"f,omitempty"`
	Size    float64    `json:"s,omitempty"`
	Color   string     `json:"c,omitempty"`
	HAlign  string     `json:"ha,omitempty"`
	VAlign  string     `json:"va,omitempty"`
	Radius  [4]float64 `json:"rad,omitempty"`
	PH      string     `json:"ph,omitempty"`
	RO      bool       `json:"ro,omitempty"`
	Opt     bool       `json:"opt,omitempty"`
	Wrap    bool       `json:"wrap,omitempty"`
	MaxLen  int        `json:"max,omitempty"`
	AccLast bool       `json:"accLast,omitempty"`
	If      []string   `json:"if,omitempty"`
	Top     bool       `json:"top,omitempty"`
	Narrow  bool       `json:"narrow,omitempty"`
}

type Canvas struct {
	Width  float64 `json:"width"`
	Height float64 `json:"height"`
}

type LayoutOptions struct {
	Strategy LayoutStrategy
	Width    float64
	Height   float64
	ImgBase  string
}

// LayoutPlan is the complete poster geometry consumed by the client editor and renderer.
type LayoutPlan struct {
	Strategy  LayoutStrategy `json:"strategy"`
	Canvas    Canvas         `json:"canvas"`
	Themes    []Theme        `json:"themes,omitempty"`
	Elements  []Element      `json:"elements"`
	FillItems [][]string     `json:"fillItems"`
}

func planThemes(src []LocalizedTheme) []Theme {
	if len(src) == 0 {
		return nil
	}
	out := make([]Theme, len(src))
	for i, t := range src {
		out[i] = Theme{
			Slug:   t.Slug,
			Name:   LocalizedText{En: t.Name},
			BG:     t.BG,
			BG2:    t.BG2,
			Card:   t.Card,
			Card2:  t.Card2,
			FG:     t.FG,
			Muted:  t.Muted,
			Acc:    t.Acc,
			Acc2:   t.Acc2,
			Border: t.Border,
			Shade:  t.Shade,
			Light:  t.Light,
		}
	}
	return out
}

func localizedAnswerKeys(n LocalizedNomination) []string {
	count := max(n.SlotsCount, 1)
	if count == 1 {
		return []string{n.Slug}
	}
	keys := make([]string, count)
	for i := range count {
		keys[i] = fmt.Sprintf("%s-%d", n.Slug, i+1)
	}
	return keys
}

func enabledCategories(cats []LocalizedCategory) []LocalizedCategory {
	out := make([]LocalizedCategory, 0, len(cats))
	for _, cat := range cats {
		noms := make([]LocalizedNomination, 0, len(cat.Nominations))
		for _, n := range cat.Nominations {
			if n.Enabled {
				noms = append(noms, n)
			}
		}
		if len(noms) == 0 {
			continue
		}
		cp := cat
		cp.Nominations = noms
		out = append(out, cp)
	}
	return out
}

// BuildLayout computes poster geometry using either classic_2026 or grid_flow.
func BuildLayout(s LocalizedSchema, opts LayoutOptions) (LayoutPlan, error) {
	if len(s.Categories) == 0 {
		return LayoutPlan{}, fmt.Errorf("layout requires at least one category")
	}
	strategy := opts.Strategy
	if strategy == "" {
		strategy = s.Layout.Strategy
	}
	if strategy == "" {
		strategy = LayoutStrategyGridFlow
	}
	switch strategy {
	case LayoutStrategyClassic2026:
		return buildClassic2026(s, opts)
	case LayoutStrategyGridFlow:
		return buildGridFlow(s, opts)
	default:
		return LayoutPlan{}, fmt.Errorf("unknown layout strategy %q", strategy)
	}
}

func uniformRad(r float64) [4]float64 {
	return [4]float64{r, r, r, r}
}

func addBadge(els *[]Element, key string, x, y float64, n int) {
	*els = append(*els,
		Element{ID: key + "-nb", Kind: "box", Rect: Rect{x + 20, y + 20, 64, 64}, Color: "bg", Radius: uniformRad(18)},
		Element{ID: key + "-n", Kind: "text", Rect: Rect{x + 20, y + 20, 64, 64}, Text: fmt.Sprintf("%d", n), Font: "label", Size: 33, Color: "acc", HAlign: "center", VAlign: "center", RO: true},
	)
}

func addPhoto(els *[]Element, key string, x, y, w, h, rad float64, ph, notePH string, num int, note, narrow bool) {
	*els = append(*els, Element{ID: key + "-img", Kind: "img", Rect: Rect{x, y, w, h}, Radius: uniformRad(rad), Narrow: narrow})
	if note {
		boxH := math.Min(90, h*0.3)
		nboxH := math.Min(110, h*0.35)
		*els = append(*els,
			Element{ID: key + "-box", Kind: "box", Rect: Rect{x, y, w, boxH}, Color: "shade", Radius: [4]float64{rad, rad, 0, 0}, If: []string{key + "-cap"}, Top: true},
			Element{ID: key + "-cap", Kind: "text", Rect: Rect{x + 8, y, math.Max(1, w-16), boxH}, Font: "cap", Size: 37, Color: "white", HAlign: "center", VAlign: "center", PH: ph},
			Element{ID: key + "-nbox", Kind: "box", Rect: Rect{x, y + h - nboxH, w, nboxH}, Color: "shade", Radius: [4]float64{0, 0, rad, rad}, If: []string{key + "-note"}},
			Element{ID: key + "-note", Kind: "text", Rect: Rect{x + 8, y + h - nboxH + 6, math.Max(1, w-16), math.Max(1, nboxH-12)}, Font: "body", Size: 28, Color: "white", HAlign: "center", VAlign: "center", PH: notePH, Wrap: true, Opt: true, MaxLen: 40},
		)
	} else {
		boxH := math.Min(90, h*0.35)
		*els = append(*els,
			Element{ID: key + "-box", Kind: "box", Rect: Rect{x, y + h - boxH, w, boxH}, Color: "shade", Radius: [4]float64{0, 0, rad, rad}, If: []string{key + "-cap"}},
			Element{ID: key + "-cap", Kind: "text", Rect: Rect{x + 8, y + h - boxH, math.Max(1, w-16), boxH}, Font: "cap", Size: 37, Color: "white", HAlign: "center", VAlign: "center", PH: ph},
		)
	}
	if num > 0 {
		addBadge(els, key, x, y, num)
	}
}

func addCover(els *[]Element, key string, x, y, w, h, rad float64, artistPH, namePH string, num int) {
	boxH := math.Min(120, h*0.42)
	artistH := boxH * 0.42
	nameH := boxH - artistH
	*els = append(*els,
		Element{ID: key + "-img", Kind: "img", Rect: Rect{x, y, w, h}, Radius: uniformRad(rad)},
		Element{ID: key + "-box", Kind: "box", Rect: Rect{x, y + h - boxH, w, boxH}, Color: "shade", Radius: [4]float64{0, 0, rad, rad}, If: []string{key + "-artist", key + "-name"}},
		Element{ID: key + "-artist", Kind: "text", Rect: Rect{x + 12, y + h - boxH + 4, math.Max(1, w-24), artistH}, Font: "body", Size: 30, Color: "white", HAlign: "left", VAlign: "center", PH: artistPH},
		Element{ID: key + "-name", Kind: "text", Rect: Rect{x + 12, y + h - nameH, math.Max(1, w-24), nameH}, Font: "cap", Size: 37, Color: "white", HAlign: "left", VAlign: "center", PH: namePH},
	)
	if num > 0 {
		addBadge(els, key, x, y, num)
	}
}

func localizedFillItems(s LocalizedSchema) [][]string {
	items := [][]string{{"avatar-cap"}}
	for _, cat := range s.Categories {
		for _, n := range cat.Nominations {
			if !n.Enabled {
				continue
			}
			count := max(n.SlotsCount, 1)
			for i := range count {
				key := n.Slug
				if count > 1 {
					key = fmt.Sprintf("%s-%d", n.Slug, i+1)
				}
				if n.AnswerType == AnswerTypeRelease {
					items = append(items, []string{key + "-artist", key + "-name"})
				} else {
					items = append(items, []string{key + "-cap"})
				}
			}
		}
	}
	return items
}

func addHeader(els *[]Element, s LocalizedSchema, canvasW, pad float64) {
	authorHead := s.Layout.AuthorHead.Resolve(s.Lang)
	if authorHead == "" {
		authorHead = "AUTHOR"
	}
	authorPH := s.Layout.AuthorPH.Resolve(s.Lang)
	if authorPH == "" {
		authorPH = "@nick"
	}
	sx := canvasW - pad - 880
	sy := 133.0
	if sx < pad+400 {
		sx = canvasW - pad - math.Min(880, canvasW*0.35)
	}
	stubW := canvasW - pad - sx
	*els = append(*els,
		Element{ID: "title", Kind: "text", Rect: Rect{pad, pad, math.Max(100, sx-pad-80), 307}, Text: s.Title, Font: "title", Size: 213, Color: "fg", HAlign: "left", VAlign: "center", AccLast: true},
		Element{ID: "avatar-bg", Kind: "box", Rect: Rect{sx, sy, stubW, 280}, Color: "card", Radius: uniformRad(47)},
		Element{ID: "avatar-title", Kind: "text", Rect: Rect{sx + 60, sy + 40, math.Max(50, stubW-380), 50}, Text: authorHead, Font: "label", Size: 30, Color: "muted", HAlign: "left", VAlign: "center", RO: true},
		Element{ID: "avatar-cap", Kind: "text", Rect: Rect{sx + 60, sy + 100, math.Max(50, stubW-380), 130}, Font: "head", Size: 73, Color: "fg", HAlign: "left", VAlign: "center", PH: authorPH, Wrap: true},
		Element{ID: "avatar-line", Kind: "line", Rect: Rect{sx + stubW - 280, sy + 20, 0, 240}, Color: "bg"},
		Element{ID: "avatar-img", Kind: "img", Rect: Rect{sx + stubW - 280, sy, 280, 280}, Radius: [4]float64{0, 47, 47, 0}},
	)
}

func releasesCategoryIndex(cats []LocalizedCategory) int {
	for i, c := range cats {
		if c.LayoutKind == string(LayoutTracks) || c.LayoutKind == "album" {
			return i
		}
	}
	for i, c := range cats {
		for _, n := range c.Nominations {
			if n.LayoutKind == LayoutTracks || n.LayoutKind == LayoutCovers {
				return i
			}
		}
	}
	return 0
}

func buildClassic2026(s LocalizedSchema, opts LayoutOptions) (LayoutPlan, error) {
	posterW := float64(s.Layout.Width)
	if opts.Width > 0 {
		posterW = opts.Width
	}
	if posterW <= 0 {
		posterW = 6000
	}
	posterH := float64(s.Layout.Height)
	if opts.Height > 0 {
		posterH = opts.Height
	}
	if posterH <= 0 {
		posterH = 3000
	}
	pad := float64(s.Layout.Padding)
	if pad <= 0 {
		pad = 120
	}
	rad := float64(s.Layout.Radius)
	if rad <= 0 {
		rad = 33
	}
	lw := float64(s.Layout.LeftWidth)
	if lw <= 0 {
		lw = 1867
	}
	top := float64(s.Layout.HeaderTop)
	if top <= 0 {
		top = 494
	}
	sw := float64(s.Layout.SideWidth)
	if sw <= 0 {
		sw = 500
	}
	coverSize := float64(s.Layout.CoverSize)
	if coverSize <= 0 {
		coverSize = 350
	}
	cols := s.Layout.RightCols
	if cols <= 0 {
		cols = 9
	}
	rows := s.Layout.RightRows
	if rows <= 0 {
		rows = 4
	}
	artistPH := s.Layout.ArtistPH.Resolve(s.Lang)
	if artistPH == "" {
		artistPH = "artist"
	}
	titlePH := s.Layout.TitlePH.Resolve(s.Lang)
	if titlePH == "" {
		titlePH = "title"
	}
	trackPH := s.Layout.TrackPH.Resolve(s.Lang)
	if trackPH == "" {
		trackPH = "track"
	}
	notePH := s.Layout.NoteLabel.Resolve(s.Lang)
	if notePH == "" {
		notePH = "note"
	}

	els := make([]Element, 0, 320)
	addHeader(&els, s, posterW, pad)

	cats := enabledCategories(s.Categories)
	if len(cats) == 0 {
		return LayoutPlan{
			Strategy:  LayoutStrategyClassic2026,
			Canvas:    Canvas{Width: posterW, Height: posterH},
			Themes:    planThemes(s.Themes),
			Elements:  els,
			FillItems: localizedFillItems(s),
		}, nil
	}

	relIdx := releasesCategoryIndex(cats)
	first := cats[relIdx]
	var covers, side []LocalizedNomination
	var tracks *LocalizedNomination
	for i := range first.Nominations {
		n := first.Nominations[i]
		switch n.LayoutKind {
		case LayoutCovers:
			covers = append(covers, n)
		case LayoutTracks:
			if tracks == nil {
				cp := n
				tracks = &cp
			} else {
				side = append(side, n)
			}
		default:
			side = append(side, n)
		}
	}
	lineHead := func(n LocalizedNomination, x, y, w float64) {
		els = append(els,
			Element{ID: n.Slug + "-cat", Kind: "text", Rect: Rect{x, y, 230, 60}, Text: first.Name, Font: "label", Size: 30, Color: "acc", HAlign: "left", VAlign: "center", RO: true},
			Element{ID: n.Slug + "-title", Kind: "text", Rect: Rect{x + 240, y, math.Max(50, w-240), 60}, Text: n.Title, Font: "head", Size: 47, Color: "fg", HAlign: "left", VAlign: "center"},
		)
	}
	for j, n := range covers {
		keys := localizedAnswerKeys(n)
		cnt := len(keys)
		gap := 0.0
		if cnt > 1 {
			gap = (lw - float64(cnt)*coverSize) / float64(cnt-1)
		}
		y := top + float64(j)*477
		lineHead(n, pad, y, lw)
		for i, k := range keys {
			num := 0
			if cnt > 1 {
				num = i + 1
			}
			addCover(&els, k, pad+float64(i)*(coverSize+gap), y+80, coverSize, coverSize, rad, artistPH, titlePH, num)
		}
	}
	by := top + float64(len(covers))*477
	bh := posterH - pad - by
	tw := lw - sw - 47
	if len(side) == 0 {
		tw = lw
	}
	if tracks != nil {
		lineHead(*tracks, pad, by, tw)
		keys := localizedAnswerKeys(*tracks)
		cnt := len(keys)
		tRows := (cnt + 1) / 2
		rh := (bh - 80 - float64(max(tRows-1, 0))*20) / float64(max(tRows, 1))
		cw := (tw - 33) / 2
		for i, k := range keys {
			col := i / tRows
			row := i % tRows
			x := pad + float64(col)*(cw+33)
			y := by + 80 + float64(row)*(rh+20)
			nw := 70.0
			ix := x + nw
			tx := ix + rh + 30
			textW := math.Max(40, cw-nw-rh-50)
			els = append(els,
				Element{ID: k + "-bg", Kind: "box", Rect: Rect{x, y, cw, rh}, Color: "card", Radius: uniformRad(27)},
				Element{ID: k + "-pos", Kind: "text", Rect: Rect{x, y, nw, rh}, Text: fmt.Sprintf("%d", i+1), Font: "label", Size: 33, Color: "acc", HAlign: "center", VAlign: "center", RO: true},
				Element{ID: k + "-img", Kind: "img", Rect: Rect{ix, y, rh, rh}},
				Element{ID: k + "-name", Kind: "text", Rect: Rect{tx, y + 12, textW, rh / 2}, Font: "cap", Size: 40, Color: "fg", HAlign: "left", VAlign: "center", PH: trackPH},
				Element{ID: k + "-artist", Kind: "text", Rect: Rect{tx, y + rh/2, textW, rh/2 - 12}, Font: "body", Size: 33, Color: "muted", HAlign: "left", VAlign: "center", PH: artistPH},
			)
		}
	}
	if len(side) > 0 {
		sh := (bh - float64(len(side)-1)*33) / float64(len(side))
		for j, n := range side {
			x := pad + lw - sw
			y := by + float64(j)*(sh+33)
			els = append(els, Element{ID: n.Slug + "-title", Kind: "text", Rect: Rect{x, y, sw, 60}, Text: n.Title, Font: "head", Size: 37, Color: "fg", HAlign: "left", VAlign: "center"})
			if n.AnswerType == AnswerTypeRelease {
				addCover(&els, n.Slug, x, y+73, sw, sh-73, rad, artistPH, titlePH, 0)
			} else {
				addPhoto(&els, n.Slug, x, y+73, sw, sh-73, rad, n.Placeholder, notePH, 0, n.HasNote, n.Narrow)
			}
		}
	}

	rest := make([]LocalizedCategory, 0, len(cats)-1)
	for i, cat := range cats {
		if i != relIdx {
			rest = append(rest, cat)
		}
	}
	if len(rest) > 0 {
		gx := pad + lw + 80
		gw := posterW - pad - gx
		gh := posterH - pad - top
		cg, rg := 80.0, 80.0
		cw := (gw - float64(cols-1)*cg) / float64(cols)
		rh := (gh - float64(rows-1)*rg) / float64(rows)
		blocks, ok := packBlocks(rest, cols, rows)
		if !ok {
			return buildGridFlow(s, opts)
		}
		for b, cat := range rest {
			for j, n := range cat.Nominations {
				cs, rs := spanFor(n.LayoutKind)
				r := blocks[b].r + blocks[b].at[j][0]
				c := blocks[b].c + blocks[b].at[j][1]
				x := gx + float64(c)*(cw+cg)
				y := top + float64(r)*(rh+rg)
				w := float64(cs)*cw + float64(cs-1)*cg
				h := float64(rs)*rh + float64(rs-1)*rg
				titleSize := 37.0
				if cs*rs >= 4 {
					titleSize = 67
				} else if cs >= 2 {
					titleSize = 50
				}
				els = append(els,
					Element{ID: n.Slug + "-cat", Kind: "text", Rect: Rect{x, y, w, 36}, Text: cat.Name, Font: "label", Size: 27, Color: "acc", HAlign: "left", VAlign: "center", RO: true},
					Element{ID: n.Slug + "-title", Kind: "text", Rect: Rect{x, y + 36, w, 84}, Text: n.Title, Font: "head", Size: titleSize, Color: "fg", HAlign: "left", VAlign: "bottom", Wrap: true},
				)
				keys := localizedAnswerKeys(n)
				if len(keys) == 1 {
					addPhoto(&els, keys[0], x, y+133, w, h-133, rad, n.Placeholder, notePH, 0, n.HasNote, n.Narrow)
				} else {
					slotW := (w - float64(len(keys)-1)*cg) / float64(len(keys))
					for i, k := range keys {
						addPhoto(&els, k, x+float64(i)*(slotW+cg), y+133, slotW, h-133, rad, n.Placeholder, notePH, i+1, false, n.Narrow)
					}
				}
			}
		}
	}

	return LayoutPlan{
		Strategy:  LayoutStrategyClassic2026,
		Canvas:    Canvas{Width: posterW, Height: posterH},
		Themes:    planThemes(s.Themes),
		Elements:  els,
		FillItems: localizedFillItems(s),
	}, nil
}

func spanFor(kind LayoutKind) (cs, rs int) {
	switch kind {
	case LayoutHero:
		return 2, 2
	case LayoutWide:
		return 2, 1
	case LayoutGroup:
		return 3, 1
	default:
		return 1, 1
	}
}

type blockPos struct {
	w, h int
	r, c int
	at   [][2]int
}

func packItems(items [][2]int, w, h int) ([][2]int, bool) {
	taken := make([]bool, w*h)
	at := make([][2]int, len(items))
	for i, it := range items {
		cs, rs := it[0], it[1]
		placed := false
		for r := 0; r+rs <= h && !placed; r++ {
			for c := 0; c+cs <= w && !placed; c++ {
				free := true
				for dr := 0; dr < rs && free; dr++ {
					for dc := 0; dc < cs && free; dc++ {
						if taken[(r+dr)*w+(c+dc)] {
							free = false
						}
					}
				}
				if !free {
					continue
				}
				for dr := range rs {
					for dc := range cs {
						taken[(r+dr)*w+(c+dc)] = true
					}
				}
				at[i] = [2]int{r, c}
				placed = true
			}
		}
		if !placed {
			return nil, false
		}
	}
	return at, true
}

func packBlocks(cats []LocalizedCategory, cols, rows int) ([]blockPos, bool) {
	blocks := make([]blockPos, len(cats))
	for i, cat := range cats {
		items := make([][2]int, len(cat.Nominations))
		maxH := 1
		for j, n := range cat.Nominations {
			cs, rs := spanFor(n.LayoutKind)
			items[j] = [2]int{cs, rs}
			if rs > maxH {
				maxH = rs
			}
		}
		found := false
		for w := 1; w <= cols; w++ {
			if at, ok := packItems(items, w, maxH); ok {
				blocks[i] = blockPos{w: w, h: maxH, at: at}
				found = true
				break
			}
		}
		if !found {
			return nil, false
		}
	}
	grid := make([]bool, rows*cols)
	var place func(idx int) bool
	place = func(idx int) bool {
		if idx == len(blocks) {
			return true
		}
		b := &blocks[idx]
		for r := 0; r+b.h <= rows; r++ {
			for c := 0; c+b.w <= cols; c++ {
				ok := true
				for dr := 0; dr < b.h && ok; dr++ {
					for dc := 0; dc < b.w && ok; dc++ {
						if grid[(r+dr)*cols+(c+dc)] {
							ok = false
						}
					}
				}
				if !ok {
					continue
				}
				for dr := range b.h {
					for dc := range b.w {
						grid[(r+dr)*cols+(c+dc)] = true
					}
				}
				b.r, b.c = r, c
				if place(idx + 1) {
					return true
				}
				for dr := range b.h {
					for dc := range b.w {
						grid[(r+dr)*cols+(c+dc)] = false
					}
				}
			}
		}
		return false
	}
	return blocks, place(0)
}

func buildGridFlow(s LocalizedSchema, opts LayoutOptions) (LayoutPlan, error) {
	posterW := float64(s.Layout.Width)
	if opts.Width > 0 {
		posterW = opts.Width
	}
	if posterW <= 0 {
		posterW = 6000
	}
	posterH := float64(s.Layout.Height)
	if opts.Height > 0 {
		posterH = opts.Height
	}
	if posterH <= 0 {
		posterH = 3000
	}
	pad := float64(s.Layout.Padding)
	if pad <= 0 {
		pad = math.Min(120, posterW*0.02)
	}
	gap := float64(s.Layout.Gap)
	if gap <= 0 {
		gap = 24
	}
	rad := float64(s.Layout.Radius)
	if rad <= 0 {
		rad = 18
	}
	headerTop := math.Min(494, posterH*0.18)
	if s.Layout.HeaderTop > 0 && float64(s.Layout.HeaderTop) < posterH*0.4 {
		headerTop = float64(s.Layout.HeaderTop)
	}
	artistPH := s.Layout.ArtistPH.Resolve(s.Lang)
	if artistPH == "" {
		artistPH = "artist"
	}
	titlePH := s.Layout.TitlePH.Resolve(s.Lang)
	if titlePH == "" {
		titlePH = "title"
	}
	notePH := s.Layout.NoteLabel.Resolve(s.Lang)
	if notePH == "" {
		notePH = "note"
	}

	els := make([]Element, 0, 128)
	addHeader(&els, s, posterW, pad)

	type entry struct {
		cat string
		nom LocalizedNomination
	}
	var all []entry
	for _, cat := range s.Categories {
		for _, n := range cat.Nominations {
			all = append(all, entry{cat: cat.Name, nom: n})
		}
	}
	if len(all) == 0 {
		return LayoutPlan{
			Strategy:  LayoutStrategyGridFlow,
			Canvas:    Canvas{Width: posterW, Height: posterH},
			Themes:    planThemes(s.Themes),
			Elements:  els,
			FillItems: localizedFillItems(s),
		}, nil
	}

	innerW := math.Max(100, posterW-2*pad)
	innerH := math.Max(100, posterH-headerTop-pad)
	aspect := innerW / innerH
	cols := int(math.Ceil(math.Sqrt(float64(len(all)) * aspect)))
	if cols < 1 {
		cols = 1
	}
	if cols > len(all) {
		cols = len(all)
	}
	rows := (len(all) + cols - 1) / cols
	cellW := (innerW - float64(cols-1)*gap) / float64(cols)
	cellH := (innerH - float64(rows-1)*gap) / float64(rows)
	if cellW < 10 {
		cellW = innerW / float64(cols)
		gap = 0
	}
	if cellH < 10 {
		cellH = innerH / float64(rows)
		gap = 0
	}

	for idx, item := range all {
		r := idx / cols
		c := idx % cols
		x := pad + float64(c)*(cellW+gap)
		y := headerTop + float64(r)*(cellH+gap)
		catH := math.Min(28, cellH*0.10)
		titleH := math.Min(56, cellH*0.16)
		bodyY := y + catH + titleH + 4
		bodyH := math.Max(8, cellH-(bodyY-y))
		n := item.nom
		els = append(els,
			Element{ID: n.Slug + "-cat", Kind: "text", Rect: Rect{x, y, cellW, catH}, Text: item.cat, Font: "label", Size: 22, Color: "acc", HAlign: "left", VAlign: "center", RO: true},
			Element{ID: n.Slug + "-title", Kind: "text", Rect: Rect{x, y + catH, cellW, titleH}, Text: n.Title, Font: "head", Size: 30, Color: "fg", HAlign: "left", VAlign: "center", Wrap: true},
		)
		slots := max(n.SlotsCount, 1)
		slotGap := math.Min(10, cellW*0.02)
		if float64(slots-1)*slotGap >= cellW*0.5 {
			slotGap = 2
		}
		switch {
		case slots > 1 && cellW < float64(slots)*24:
			sCols := int(math.Ceil(math.Sqrt(float64(slots))))
			sRows := (slots + sCols - 1) / sCols
			sw := math.Max(2, (cellW-float64(sCols-1)*2)/float64(sCols))
			sh := math.Max(2, (bodyH-float64(sRows-1)*2)/float64(sRows))
			for i := range slots {
				sr, sc := i/sCols, i%sCols
				sx := x + float64(sc)*(sw+2)
				sy := bodyY + float64(sr)*(sh+2)
				key := fmt.Sprintf("%s-%d", n.Slug, i+1)
				if n.AnswerType == AnswerTypeRelease {
					addCover(&els, key, sx, sy, sw, sh, math.Min(rad, 8), artistPH, titlePH, i+1)
				} else {
					addPhoto(&els, key, sx, sy, sw, sh, math.Min(rad, 8), n.Placeholder, notePH, i+1, n.HasNote, n.Narrow)
				}
			}
		case slots == 1:
			if n.AnswerType == AnswerTypeRelease {
				addCover(&els, n.Slug, x, bodyY, cellW, bodyH, math.Min(rad, math.Min(cellW, bodyH)*0.1), artistPH, titlePH, 0)
			} else {
				addPhoto(&els, n.Slug, x, bodyY, cellW, bodyH, math.Min(rad, math.Min(cellW, bodyH)*0.1), n.Placeholder, notePH, 0, n.HasNote, n.Narrow)
			}
		default:
			sw := math.Max(2, (cellW-float64(slots-1)*slotGap)/float64(slots))
			for i := range slots {
				sx := x + float64(i)*(sw+slotGap)
				key := fmt.Sprintf("%s-%d", n.Slug, i+1)
				if n.AnswerType == AnswerTypeRelease {
					addCover(&els, key, sx, bodyY, sw, bodyH, math.Min(rad, math.Min(sw, bodyH)*0.1), artistPH, titlePH, i+1)
				} else {
					addPhoto(&els, key, sx, bodyY, sw, bodyH, math.Min(rad, math.Min(sw, bodyH)*0.1), n.Placeholder, notePH, i+1, n.HasNote, n.Narrow)
				}
			}
		}
	}

	return LayoutPlan{
		Strategy:  LayoutStrategyGridFlow,
		Canvas:    Canvas{Width: posterW, Height: posterH},
		Themes:    planThemes(s.Themes),
		Elements:  els,
		FillItems: localizedFillItems(s),
	}, nil
}

// NarrowFit fits a narrow frame to an image aspect ratio clamped to [9:16, 16:9].
func NarrowFit(r Rect, imgW, imgH int) Rect {
	x, y, W, H := r[0], r[1], r[2], r[3]
	if imgW <= 0 || imgH <= 0 || W <= 0 || H <= 0 {
		return r
	}
	a := math.Min(16.0/9.0, math.Max(9.0/16.0, float64(imgW)/float64(imgH)))
	frameA := W / H
	if math.Abs(math.Log(a/frameA)) < 0.15 {
		return r
	}
	var w, h float64
	if a < frameA {
		w, h = H*a, H
	} else {
		w, h = W, W/a
	}
	return Rect{x + (W-w)/2, y + (H-h)/2, w, h}
}

type layoutCacheKey struct {
	seasonID string
	rev      int
	lang     string
}

// LayoutCache memoizes LayoutPlan values in memory by (season_id, schema_rev, lang).
type LayoutCache struct {
	mu    sync.RWMutex
	items map[layoutCacheKey]LayoutPlan
}

// NewLayoutCache returns an empty thread-safe LayoutCache.
func NewLayoutCache() *LayoutCache {
	return &LayoutCache{items: make(map[layoutCacheKey]LayoutPlan)}
}

// GetOrBuild returns a cached LayoutPlan or builds and caches it.
func (c *LayoutCache) GetOrBuild(s LocalizedSchema, opts LayoutOptions) (LayoutPlan, error) {
	key := layoutCacheKey{seasonID: s.SeasonID, rev: s.Rev, lang: s.Lang}
	c.mu.RLock()
	if plan, ok := c.items[key]; ok {
		c.mu.RUnlock()
		return plan, nil
	}
	c.mu.RUnlock()
	plan, err := BuildLayout(s, opts)
	if err != nil {
		return LayoutPlan{}, err
	}
	c.mu.Lock()
	c.items[key] = plan
	c.mu.Unlock()
	return plan, nil
}
