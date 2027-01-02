package kpopmaxxing

import (
	"cmp"
	"errors"
	"fmt"
	"math"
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
	RO      bool       `json:"ro,omitempty"`
	Wrap    bool       `json:"wrap,omitempty"`
	MaxLen  int        `json:"max,omitempty"`
	AccLast bool       `json:"accLast,omitempty"`
	If      []string   `json:"if,omitempty"`
	Narrow  bool       `json:"narrow,omitempty"`
}

type Canvas struct {
	Width  float64 `json:"width"`
	Height float64 `json:"height"`
}

type LayoutPlan struct {
	Strategy LayoutStrategy `json:"strategy"`
	Canvas   Canvas         `json:"canvas"`
	Themes   []Theme        `json:"themes,omitempty"`
	Elements []Element      `json:"elements"`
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

// BuildLayout places the questions of a season on its poster.
func BuildLayout(schema SeasonSchema, lang string) (LayoutPlan, error) {
	if len(schema.Categories) == 0 {
		return LayoutPlan{}, errors.New("layout requires at least one category")
	}
	s := ResolveLocale(schema, lang)
	switch strategy := cmp.Or(s.Layout.Strategy, LayoutStrategyGridFlow); strategy {
	case LayoutStrategyClassic2026:
		return buildClassic2026(s), nil
	case LayoutStrategyGridFlow:
		return buildGridFlow(s), nil
	default:
		return LayoutPlan{}, fmt.Errorf("unknown layout strategy %q", strategy)
	}
}

// px is a size from the layout settings, or the default when it is not set.
func px(set int, def float64) float64 {
	if set > 0 {
		return float64(set)
	}
	return def
}

func uniformRad(r float64) [4]float64 {
	return [4]float64{r, r, r, r}
}

// addBadge numbers a slot. The badge shrinks with slots under 190 px, so that it stays inside them.
func addBadge(els *[]Element, key string, x, y, w, h float64, n int) {
	k := math.Min(1, math.Min(w, h)/190)
	at := Rect{x + 20*k, y + 20*k, 64 * k, 64 * k}
	*els = append(*els,
		Element{ID: key + "-nb", Kind: "box", Rect: at, Color: "bg", Radius: uniformRad(18 * k)},
		Element{ID: key + "-n", Kind: "text", Rect: at, Text: fmt.Sprintf("%d", n), Font: "label", Size: 33 * k, Color: "acc", HAlign: "center", VAlign: "center", RO: true},
	)
}

func addPhoto(els *[]Element, n LocalizedNomination, key string, x, y, w, h, rad float64, num int) {
	*els = append(*els, Element{ID: key + "-img", Kind: "img", Rect: Rect{x, y, w, h}, Radius: uniformRad(rad), Narrow: n.Narrow})
	boxH := math.Min(90, h*0.35)
	boxY, corners := y+h-boxH, [4]float64{0, 0, rad, rad}
	if n.HasNote { // the note takes the bottom
		boxH = math.Min(90, h*0.3)
		boxY, corners = y, [4]float64{rad, rad, 0, 0}
	}
	*els = append(*els,
		Element{ID: key + "-box", Kind: "box", Rect: Rect{x, boxY, w, boxH}, Color: "shade", Radius: corners, If: []string{key + "-cap"}},
		Element{ID: key + "-cap", Kind: "text", Rect: Rect{x + 8, boxY, math.Max(1, w-16), boxH}, Font: "cap", Size: 37, Color: "white", HAlign: "center", VAlign: "center"},
	)
	if n.HasNote {
		noteH := math.Min(110, h*0.35)
		addNote(els, key, x, y+h-noteH, w, noteH, [4]float64{0, 0, rad, rad})
	}
	if num > 0 {
		addBadge(els, key, x, y, w, h, num)
	}
}

func addNote(els *[]Element, key string, x, y, w, h float64, corners [4]float64) {
	*els = append(*els,
		Element{ID: key + "-nbox", Kind: "box", Rect: Rect{x, y, w, h}, Color: "shade", Radius: corners, If: []string{key + "-note"}},
		Element{ID: key + "-note", Kind: "text", Rect: Rect{x + 8, y + 6, math.Max(1, w-16), math.Max(1, h-12)}, Font: "body", Size: 28, Color: "white", HAlign: "center", VAlign: "center", Wrap: true, MaxLen: 40},
	)
}

func addCover(els *[]Element, n LocalizedNomination, key string, x, y, w, h, rad float64, num int) {
	boxH := math.Min(120, h*0.42)
	artistH := boxH * 0.42
	nameH := boxH - artistH
	*els = append(*els,
		Element{ID: key + "-img", Kind: "img", Rect: Rect{x, y, w, h}, Radius: uniformRad(rad), Narrow: n.Narrow},
		Element{ID: key + "-box", Kind: "box", Rect: Rect{x, y + h - boxH, w, boxH}, Color: "shade", Radius: [4]float64{0, 0, rad, rad}, If: []string{key + "-artist", key + "-name"}},
		Element{ID: key + "-artist", Kind: "text", Rect: Rect{x + 12, y + h - boxH + 4, math.Max(1, w-24), artistH}, Font: "body", Size: 30, Color: "white", HAlign: "left", VAlign: "center"},
		Element{ID: key + "-name", Kind: "text", Rect: Rect{x + 12, y + h - nameH, math.Max(1, w-24), nameH}, Font: "cap", Size: 37, Color: "white", HAlign: "left", VAlign: "center"},
	)
	if n.HasNote {
		addNote(els, key, x, y, w, math.Min(110, h*0.35), [4]float64{rad, rad, 0, 0})
	}
	if num > 0 {
		addBadge(els, key, x, y, w, h, num)
	}
}

// addAnswer draws a slot with the fields that its answer type has.
func addAnswer(els *[]Element, n LocalizedNomination, key string, x, y, w, h, rad float64, num int) {
	if n.AnswerType == AnswerTypeRelease {
		addCover(els, n, key, x, y, w, h, rad, num)
	} else {
		addPhoto(els, n, key, x, y, w, h, rad, num)
	}
}

// addHeader fills the strip above top, which is 494 px on the 2026 poster. A lower strip gets a smaller header.
func addHeader(els *[]Element, s LocalizedSchema, canvasW, pad, top float64) {
	k := math.Min(1, top/494)
	stubW := math.Min(880*k, (canvasW-2*pad)*0.4)
	sx, sy, pic := canvasW-pad-stubW, 133*k, math.Min(280*k, stubW/2)
	textW := stubW - pic - 100*k
	*els = append(*els,
		Element{ID: "title", Kind: "text", Rect: Rect{pad, math.Min(pad, 120*k), sx - pad - 80*k, 307 * k}, Text: s.Title, Font: "title", Size: 213 * k, Color: "fg", HAlign: "left", VAlign: "center", AccLast: true},
		Element{ID: "avatar-bg", Kind: "box", Rect: Rect{sx, sy, stubW, 280 * k}, Color: "card", Radius: uniformRad(47 * k)},
		Element{ID: "avatar-title", Kind: "text", Rect: Rect{sx + 60*k, sy + 40*k, textW, 50 * k}, Text: cmp.Or(s.Layout.AuthorHead.Resolve(s.Lang), "AUTHOR"), Font: "label", Size: 30 * k, Color: "muted", HAlign: "left", VAlign: "center", RO: true},
		Element{ID: "avatar-cap", Kind: "text", Rect: Rect{sx + 60*k, sy + 100*k, textW, 130 * k}, Font: "head", Size: 73 * k, Color: "fg", HAlign: "left", VAlign: "center", Wrap: true},
		Element{ID: "avatar-line", Kind: "line", Rect: Rect{sx + stubW - pic, sy + 20*k, 0, 240 * k}, Color: "bg"},
		Element{ID: "avatar-img", Kind: "img", Rect: Rect{sx + stubW - pic, sy, pic, 280 * k}, Radius: [4]float64{0, 47 * k, 47 * k, 0}},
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

func buildClassic2026(s LocalizedSchema) LayoutPlan {
	posterW, posterH := px(s.Layout.Width, 6000), px(s.Layout.Height, 3000)
	pad, rad := px(s.Layout.Padding, 120), px(s.Layout.Radius, 33)
	lw, sw := px(s.Layout.LeftWidth, 1867), px(s.Layout.SideWidth, 500)
	top, coverSize := px(s.Layout.HeaderTop, 494), px(s.Layout.CoverSize, 350)
	cols, rows := int(px(s.Layout.RightCols, 9)), int(px(s.Layout.RightRows, 4))

	els := make([]Element, 0, 320)
	addHeader(&els, s, posterW, pad, top)

	cats := enabledCategories(s.Categories)
	if len(cats) == 0 {
		return LayoutPlan{Strategy: LayoutStrategyClassic2026, Canvas: Canvas{Width: posterW, Height: posterH}, Themes: s.Themes, Elements: els}
	}

	relIdx := releasesCategoryIndex(cats)
	first := cats[relIdx]
	var covers, side []LocalizedNomination
	var tracks *LocalizedNomination
	for i := range first.Nominations {
		n := first.Nominations[i]
		switch release := n.AnswerType == AnswerTypeRelease; {
		case release && n.LayoutKind == LayoutCovers:
			covers = append(covers, n)
		case release && n.LayoutKind == LayoutTracks && tracks == nil && !n.HasNote:
			tracks = &n
		case n.SlotsCount > 1: // the side column has one slot for each nomination
			return buildGridFlow(s)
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
		keys := AnswerKeys(n.Nomination)
		cnt := len(keys)
		size, gap := coverSize, 0.0
		if cnt > 1 {
			size = math.Min(coverSize, (lw-float64(cnt-1)*20)/float64(cnt))
			gap = (lw - float64(cnt)*size) / float64(cnt-1)
		}
		y := top + float64(j)*477
		lineHead(n, pad, y, lw)
		for i, k := range keys {
			num := 0
			if cnt > 1 {
				num = i + 1
			}
			addCover(&els, n, k, pad+float64(i)*(size+gap), y+80, size, size, rad, num)
		}
	}
	by := top + float64(len(covers))*477
	bh := posterH - pad - by
	tw := lw - sw - 47
	if len(side) == 0 {
		tw = lw
	}
	need := -47.0 // the gap after the last row of covers may end at the margin
	if tracks != nil {
		need = 80 + float64((tracks.SlotsCount+1)/2)*80
	}
	if len(side) > 0 {
		need = math.Max(need, float64(len(side))*240)
	}
	if bh < need || posterW < lw+2*pad {
		return buildGridFlow(s)
	}
	if tracks != nil {
		lineHead(*tracks, pad, by, tw)
		keys := AnswerKeys(tracks.Nomination)
		cnt := len(keys)
		tRows := (cnt + 1) / 2
		rh := (bh - 80 - float64(max(tRows-1, 0))*20) / float64(max(tRows, 1))
		cw := (tw - 33) / 2
		rh = math.Min(rh, cw/3) // a short list would get pictures wider than its column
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
				Element{ID: k + "-name", Kind: "text", Rect: Rect{tx, y + 12, textW, rh / 2}, Font: "cap", Size: 40, Color: "fg", HAlign: "left", VAlign: "center"},
				Element{ID: k + "-artist", Kind: "text", Rect: Rect{tx, y + rh/2, textW, rh/2 - 12}, Font: "body", Size: 33, Color: "muted", HAlign: "left", VAlign: "center"},
			)
		}
	}
	if len(side) > 0 {
		sh := (bh - float64(len(side)-1)*33) / float64(len(side))
		for j, n := range side {
			x := pad + lw - sw
			y := by + float64(j)*(sh+33)
			els = append(els, Element{ID: n.Slug + "-title", Kind: "text", Rect: Rect{x, y, sw, 60}, Text: n.Title, Font: "head", Size: 37, Color: "fg", HAlign: "left", VAlign: "center"})
			addAnswer(&els, n, n.Slug, x, y+73, sw, sh-73, rad, 0)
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
		if !ok || cw < 100 || rh < 240 { // a cell has 133 px of titles
			return buildGridFlow(s)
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
				keys := AnswerKeys(n.Nomination)
				if len(keys) == 1 {
					addAnswer(&els, n, keys[0], x, y+133, w, h-133, rad, 0)
				} else {
					sg := math.Min(cg, w/2/float64(len(keys)-1))
					slotW := (w - float64(len(keys)-1)*sg) / float64(len(keys))
					for i, k := range keys {
						addAnswer(&els, n, k, x+float64(i)*(slotW+sg), y+133, slotW, h-133, rad, i+1)
					}
				}
			}
		}
	}

	return LayoutPlan{Strategy: LayoutStrategyClassic2026, Canvas: Canvas{Width: posterW, Height: posterH}, Themes: s.Themes, Elements: els}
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
	tries := 0
	var place func(idx int) bool
	place = func(idx int) bool {
		if idx == len(blocks) {
			return true
		}
		if tries++; tries > 10_000 { // a full grid has too many orders to try them all
			return false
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

func buildGridFlow(s LocalizedSchema) LayoutPlan {
	posterW, posterH := px(s.Layout.Width, 6000), px(s.Layout.Height, 3000)
	pad, rad, gap := px(s.Layout.Padding, math.Min(120, posterW*0.02)), px(s.Layout.Radius, 18), px(s.Layout.Gap, 24)
	headerTop := math.Min(494, posterH*0.18)
	if s.Layout.HeaderTop > 0 && float64(s.Layout.HeaderTop) < posterH*0.4 {
		headerTop = float64(s.Layout.HeaderTop)
	}

	els := make([]Element, 0, 128)
	addHeader(&els, s, posterW, pad, headerTop)

	type entry struct {
		cat string
		nom LocalizedNomination
	}
	var all []entry
	for _, cat := range enabledCategories(s.Categories) {
		for _, n := range cat.Nominations {
			all = append(all, entry{cat: cat.Name, nom: n})
		}
	}
	if len(all) == 0 {
		return LayoutPlan{Strategy: LayoutStrategyGridFlow, Canvas: Canvas{Width: posterW, Height: posterH}, Themes: s.Themes, Elements: els}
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
				addAnswer(&els, n, key, sx, sy, sw, sh, math.Min(rad, 8), i+1)
			}
		case slots == 1:
			addAnswer(&els, n, n.Slug, x, bodyY, cellW, bodyH, math.Min(rad, math.Min(cellW, bodyH)*0.1), 0)
		default:
			sw := math.Max(2, (cellW-float64(slots-1)*slotGap)/float64(slots))
			for i := range slots {
				sx := x + float64(i)*(sw+slotGap)
				key := fmt.Sprintf("%s-%d", n.Slug, i+1)
				addAnswer(&els, n, key, sx, bodyY, sw, bodyH, math.Min(rad, math.Min(sw, bodyH)*0.1), i+1)
			}
		}
	}

	return LayoutPlan{Strategy: LayoutStrategyGridFlow, Canvas: Canvas{Width: posterW, Height: posterH}, Themes: s.Themes, Elements: els}
}
