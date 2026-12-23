package telegram

import (
	"fmt"
	"strings"
	"testing"

	"github.com/rawizhere/kpmchan/internal/board"
	"github.com/rawizhere/kpmchan/internal/markup"
)

func TestToMarkup(t *testing.T) {
	for _, c := range []struct {
		name     string
		text     string
		entities []entity
		want     string
	}{
		{"emoji takes two units", "🎤 bold", []entity{{Type: "bold", Offset: 3, Length: 4}}, "🎤 **bold**"},
		{"nested", "abc", []entity{{Type: "bold", Offset: 0, Length: 3}, {Type: "italic", Offset: 0, Length: 3}}, "***abc***"},
		{"spaces stay outside", "a b c", []entity{{Type: "spoiler", Offset: 1, Length: 3}}, "a ||b|| c"},
		{"several lines", "a\nb", []entity{{Type: "bold", Offset: 0, Length: 3}}, "**a**\n**b**"},
		{"quote with bold", "a\nb", []entity{{Type: "bold", Offset: 0, Length: 1}, {Type: "blockquote", Offset: 0, Length: 3}}, ">**a**\n>b"},
		{"link", "site", []entity{{Type: "text_link", Offset: 0, Length: 4, URL: "https://a.b/"}}, "site (https://a.b/)"},
		{"code block", "run\nx := 1", []entity{{Type: "pre", Offset: 4, Length: 6}}, "run\n```\nx := 1\n```"},
		{"broken range", "ab", []entity{{Type: "bold", Offset: 1, Length: 9}}, "ab"},
		{"unknown", "ab", []entity{{Type: "hashtag", Offset: 0, Length: 2}}, "ab"},
	} {
		if got := toMarkup(c.text, c.entities); got != c.want {
			t.Errorf("%s: got %q, want %q", c.name, got, c.want)
		}
	}
}

func TestRichCountsUTF16(t *testing.T) {
	r := &rich{}
	r.write("🎤 ")
	r.nodes(board.Post{Rolls: []int32{4}}, markup.Parse(">**цитата**\n/roll 1-6"), nil)
	if got := r.text.String(); got != "🎤 >цитата\n🎲 1-6: 4" {
		t.Errorf("text %q", got)
	}
	want := []entity{{Type: "blockquote", Offset: 3, Length: 7}, {Type: "bold", Offset: 4, Length: 6}}
	for i, e := range want {
		if r.entities[i] != e {
			t.Errorf("entity %d: %+v", i, r.entities[i])
		}
	}
}

// The chat has posts 11 to 13, 16 and 18. Posts 14 and 21 are only on the board, and 99 does not exist.
func TestAnswers(t *testing.T) {
	inChat := map[int64]int64{11: 110, 12: 120, 13: 130, 16: 160, 18: 180}
	links := map[int64]board.Link{}
	for _, id := range []int64{11, 12, 13, 14, 16, 18, 21} {
		links[id] = board.Link{PostID: id}
	}
	for body, want := range map[string]string{
		"привет":                       "0:\nпривет",
		"":                             "0:",
		">>16\nТест":                   "160:\nТест",
		">>14":                         "0:\n>>14",
		">>21\nборде":                  "0:\n>>21\nборде",
		">>14\n\nне я\n>>16\nну я":     "0:\n>>14\nне я\n\n>>16\nну я",
		">>16\nТест\n\n>>21":           "0:\n>>16\nТест\n\n>>21",
		">>18\nТест1\n\n>>16\nТест2":   "0:\n>>18\nТест1\n\n>>16\nТест2",
		">>11 >>12 >>13 >>12\nобщее":   "0:\n>>11 >>12 >>13\nобщее",
		">>21 >>16 >>18 ага":           "0:\n>>21 >>16 >>18\nага",
		">>16 раз\n>>18 два\n>>16 три": "0:\n>>16\nраз\n\n>>18\nдва\n\n>>16\nтри",
		"всем\n>>16 тебе":              "0:\nвсем\n\n>>16\nтебе",
		"как в >>16, но лучше":         "0:\nкак в >>16, но лучше",
		">>99 ау":                      "0:\n>>99 ау",
	} {
		sections := split(markup.Parse(body), links)
		to := nativeReply(sections, inChat)
		r := &rich{}
		r.sections(board.Post{Links: links}, sections, func(board.Link) string { return "" })
		if got := fmt.Sprintf("%d:%s", to, r.text.String()); got != want {
			t.Errorf("%q: %q, want %q", body, got, want)
		}
	}
}

func TestQuoteLimit(t *testing.T) {
	r := &rich{}
	r.sections(board.Post{}, []section{{to: []int64{2, 3, 4, 5, 6, 7, 8}}}, func(board.Link) string { return "https://a.b/" })
	if got := r.text.String(); got != "\n>>2 >>3 >>4 >>5 >>6 и ещё 2" {
		t.Errorf("text %q", got)
	}
	if len(r.entities) != 5 || r.entities[0] != (entity{Type: "text_link", Offset: 1, Length: 3, URL: "https://a.b/"}) {
		t.Errorf("entities %+v", r.entities)
	}
}

func TestCut(t *testing.T) {
	r := &rich{}
	r.span("bold", "", strings.Repeat("🎤", 3000))
	r.cut(maxText, "https://a.b/")
	if r.size > maxText || units(r.text.String()) != r.size {
		t.Errorf("size %d, real %d", r.size, units(r.text.String()))
	}
	last := r.entities[len(r.entities)-1]
	if len(r.entities) != 2 || last.Offset+last.Length != r.size || r.entities[0].Length != last.Offset {
		t.Errorf("entities %+v", r.entities)
	}
}

func TestFit(t *testing.T) {
	var c content
	c.add(strings.Repeat("**a** ", 1000), strings.Repeat("a ", 1000))
	if body := c.fit(">>1\n"); strings.Contains(body, "*") || !strings.HasPrefix(body, ">>1\na a") {
		t.Errorf("body %.40q", body)
	}
	c = content{}
	c.add(strings.Repeat("a\n", 900)+"end", strings.Repeat("a\n", 900)+"end")
	body := c.fit("")
	if err := board.CheckText(false, "", body, 0); err != nil || !strings.HasSuffix(body, "end") {
		t.Errorf("%v, %q", err, body[len(body)-20:])
	}
}

func FuzzToMarkup(f *testing.F) {
	f.Add("🎤 a\nb", 0, 3, 1, 2)
	f.Fuzz(func(_ *testing.T, text string, a, b, c, d int) {
		toMarkup(text, []entity{{Type: "blockquote", Offset: a, Length: b}, {Type: "bold", Offset: c, Length: d}, {Type: "pre", Offset: a, Length: d}})
	})
}
