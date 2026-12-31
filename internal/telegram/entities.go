package telegram

import (
	"cmp"
	"fmt"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"unicode/utf16"
	"unicode/utf8"

	"github.com/rawizhere/pabochan/internal/board"
	"github.com/rawizhere/pabochan/internal/markup"
)

var marks = map[string]string{
	"bold": "**", "italic": "*", "strikethrough": "~~", "spoiler": "||", "code": "`",
}

func toMarkup(text string, entities []entity) string {
	if len(entities) == 0 {
		return text
	}
	units := make([]uint16, 0, len(text))
	for _, r := range text {
		units = utf16.AppendRune(units, r)
	}
	before, after := map[int]string{}, map[int]string{}
	entities = slices.Clone(entities)
	slices.SortStableFunc(entities, func(a, b entity) int {
		return cmp.Compare(quoteRank(a), quoteRank(b))
	})
	for _, e := range entities {
		start, end := e.Offset, e.Offset+e.Length
		if start < 0 || end > len(units) || start >= end {
			continue
		}
		switch e.Type {
		case "blockquote", "expandable_blockquote":
			for _, line := range lines(units, start, end) {
				before[line[0]] += ">"
			}
		case "pre":
			before[start] += fenceBefore(units, start)
			after[end] = fenceAfter(units, end) + after[end]
		case "text_link":
			after[end] = " (" + e.URL + ")" + after[end]
		default:
			mark := marks[e.Type]
			if mark == "" {
				continue
			}
			for _, line := range lines(units, start, end) {
				if from, to := trim(units, line[0], line[1]); from < to {
					before[from] += mark
					after[to] = mark + after[to]
				}
			}
		}
	}
	if len(before) == 0 && len(after) == 0 {
		return text
	}
	cuts := make([]int, 0, len(before)+len(after))
	size := len(text)
	for i, mark := range before {
		size += len(mark)
		cuts = append(cuts, i)
	}
	for i, mark := range after {
		size += len(mark)
		if _, seen := before[i]; !seen {
			cuts = append(cuts, i)
		}
	}
	slices.Sort(cuts)
	var b strings.Builder
	b.Grow(size)
	last := 0
	for _, i := range cuts {
		b.WriteString(string(utf16.Decode(units[last:i])))
		b.WriteString(after[i])
		b.WriteString(before[i])
		last = i
	}
	b.WriteString(string(utf16.Decode(units[last:])))
	return b.String()
}

// quoteRank puts quotes first, because ">" must open the line.
func quoteRank(e entity) int {
	if strings.HasSuffix(e.Type, "blockquote") {
		return 0
	}
	return 1
}

// lines splits a range, because board markup never spans lines.
func lines(units []uint16, start, end int) [][2]int {
	var out [][2]int
	from := start
	for i := start; i < end; i++ {
		if units[i] == '\n' {
			out = append(out, [2]int{from, i})
			from = i + 1
		}
	}
	if from < end {
		out = append(out, [2]int{from, end})
	}
	return out
}

func trim(units []uint16, start, end int) (from, to int) {
	for start < end && units[start] == ' ' {
		start++
	}
	for start < end && units[end-1] == ' ' {
		end--
	}
	return start, end
}

func fenceBefore(units []uint16, at int) string {
	if at > 0 && units[at-1] != '\n' {
		return "\n```\n"
	}
	return "```\n"
}

func fenceAfter(units []uint16, at int) string {
	if at < len(units) && units[at] != '\n' {
		return "\n```\n"
	}
	return "\n```"
}

// rich builds a message text with its entities.
type rich struct {
	text     strings.Builder
	size     int
	entities []entity
}

func (r *rich) write(s string) {
	r.text.WriteString(s)
	r.size += units(s)
}

func units(s string) int {
	n := 0
	for _, c := range s {
		n += utf16.RuneLen(c)
	}
	return n
}

func (r *rich) wrap(kind, url string, write func()) {
	start := r.size
	i := len(r.entities)
	r.entities = append(r.entities, entity{Type: kind, Offset: start, URL: url})
	write()
	r.entities[i].Length = r.size - start
}

func (r *rich) span(kind, url, s string) { r.wrap(kind, url, func() { r.write(s) }) }

func (r *rich) customEmoji(id, fallback string) {
	start := r.size
	r.write(fallback)
	r.entities = append(r.entities, entity{Type: "custom_emoji", Offset: start, Length: r.size - start, CustomEmojiID: id})
}

var wraps = map[markup.Kind]string{
	markup.Bold: "bold", markup.Italic: "italic", markup.Strike: "strikethrough", markup.Spoiler: "spoiler",
	markup.Quote: "blockquote", markup.Code: "code", markup.CodeBlock: "pre", markup.URL: "url",
}

func (r *rich) nodes(p board.Post, nodes []markup.Node, link func(board.Link) string) {
	for _, n := range nodes {
		switch n.Kind {
		case markup.Text:
			r.write(n.Text)
		case markup.Break:
			r.write("\n")
		case markup.Code, markup.CodeBlock, markup.URL:
			r.span(wraps[n.Kind], "", n.Text)
		case markup.Ref:
			text := ">>" + strconv.FormatInt(n.ID, 10)
			if target, ok := p.Links[n.ID]; ok {
				r.span("text_link", link(target), text)
			} else {
				r.write(text)
			}
		case markup.Roll, markup.Flip:
			r.write(dice(p, n))
		default:
			r.wrap(wraps[n.Kind], "", func() { r.nodes(p, n.Children, link) })
		}
	}
}

// section is a piece of a post with the references that open it.
type section struct {
	to    []int64
	nodes []markup.Node
}

// split starts a section at lines opening with existing references; inline or missing ones stay in text.
func split(nodes []markup.Node, links map[int64]board.Link) []section {
	out := []section{{}}
	opening := true
	for _, n := range nodes {
		last := &out[len(out)-1]
		if _, exists := links[n.ID]; opening && exists && n.Kind == markup.Ref {
			if len(last.nodes) > 0 {
				out = append(out, section{})
				last = &out[len(out)-1]
			}
			if !slices.Contains(last.to, n.ID) {
				last.to = append(last.to, n.ID)
			}
			continue
		}
		if len(last.nodes) == 0 {
			n.Text = trimStart(n)
			if n.Kind == markup.Break || n.Kind == markup.Text && n.Text == "" {
				continue
			}
		}
		opening = n.Kind == markup.Break
		last.nodes = append(last.nodes, n)
	}
	for i := range out {
		for k := len(out[i].nodes); k > 0 && out[i].nodes[k-1].Kind == markup.Break; k-- {
			out[i].nodes = out[i].nodes[:k-1]
		}
	}
	return out
}

func trimStart(n markup.Node) string {
	if n.Kind == markup.Text {
		return strings.TrimLeft(n.Text, " ")
	}
	return n.Text
}

// sections writes the texts with links to every answered post above its answer.
func (r *rich) sections(p board.Post, sections []section, link func(board.Link) string) {
	for i, s := range sections {
		if i > 0 {
			r.write("\n")
		}
		if len(s.to) > 0 {
			r.write("\n")
			for k, id := range s.to[:min(len(s.to), maxQuotes)] {
				if k > 0 {
					r.write(" ")
				}
				r.span("text_link", link(p.Links[id]), fmt.Sprintf(">>%d", id))
			}
			if more := len(s.to) - maxQuotes; more > 0 {
				r.write(fmt.Sprintf(" and %d more", more))
			}
		}
		if len(s.nodes) > 0 {
			r.write("\n")
			r.nodes(p, s.nodes, link)
		}
	}
}

func dice(p board.Post, n markup.Node) string {
	if n.ID >= int64(len(p.Rolls)) {
		return n.Text
	}
	result := p.Rolls[n.ID]
	if n.Kind == markup.Roll {
		return fmt.Sprintf("[dice] %s: %d", n.Text, result)
	}
	if result == 1 {
		return "[dice] " + n.Text + ": hit"
	}
	return "[dice] " + n.Text + ": miss"
}

// cut shortens the text to limit units and adds a link to the rest.
func (r *rich) cut(limit int, url string) {
	const more = "\nRead on the board"
	if r.size <= limit {
		return
	}
	limit -= units(more)
	text := r.text.String()
	kept, size := 0, 0
	for i, c := range text {
		if size+utf16.RuneLen(c) > limit {
			break
		}
		size += utf16.RuneLen(c)
		kept = i + utf8.RuneLen(c)
	}
	r.text.Reset()
	r.text.WriteString(text[:kept])
	r.size = size
	r.entities = slices.DeleteFunc(r.entities, func(e entity) bool { return e.Offset >= size || e.Type == "url" && e.Offset+e.Length > size })
	for i, e := range r.entities {
		r.entities[i].Length = min(e.Length, size-e.Offset)
	}
	r.span("text_link", url, more)
}

// trimmed drops the entities that make Telegram refuse the whole message.
func (r *rich) trimmed() []entity {
	return slices.DeleteFunc(r.entities, func(e entity) bool {
		return e.Length == 0 || e.Type == "text_link" && !linkable(e.URL)
	})
}

// linkable is false for hosts without a dot, such as localhost.
func linkable(address string) bool {
	u, err := url.Parse(address)
	return err == nil && strings.Contains(u.Hostname(), ".")
}

// previewURL ignores generated post links and URLs hidden under spoilers.
func (r *rich) previewURL() string {
	var text []uint16
	for _, e := range r.entities {
		if e.Type != "url" || slices.ContainsFunc(r.entities, func(other entity) bool {
			return other.Type == "spoiler" && other.Offset <= e.Offset && e.Offset < other.Offset+other.Length
		}) {
			continue
		}
		if text == nil {
			text = utf16.Encode([]rune(r.text.String()))
		}
		raw := string(utf16.Decode(text[e.Offset : e.Offset+e.Length]))
		if board.MediaPreview(raw).Telegram {
			return raw
		}
	}
	return ""
}
