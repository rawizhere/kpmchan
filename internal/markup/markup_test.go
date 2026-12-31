package markup

import (
	"reflect"
	"strings"
	"testing"
)

func text(s string) Node { return Node{Kind: Text, Text: s} }

func TestParse(t *testing.T) {
	tests := map[string][]Node{
		"*МИР*":                  {{Kind: Italic, Children: []Node{text("МИР")}}},
		"*\u00a0текст*":          {text("*\u00a0текст*")},
		"@ab*c @de**f @gh*****i": {text("@ab*c @de**f @gh*****i")},
		"**@ab***c** *@de*f*":    {{Kind: Bold, Children: []Node{text("@ab***c")}}, text(" "), {Kind: Italic, Children: []Node{text("@de*f")}}},
		"просто текст":           {text("просто текст")},
		">цитата":                {{Kind: Quote, Children: []Node{text(">цитата")}}},
		">>12 да":                {{Kind: Ref, ID: 12}, text(" да")},
		"a\nb":                   {text("a"), {Kind: Break}, text("b")},
		"**a *b* c**":            {{Kind: Bold, Children: []Node{text("a "), {Kind: Italic, Children: []Node{text("b")}}, text(" c")}}},
		"2 * 3 * 4":              {text("2 * 3 * 4")},
		"**не закрыто":           {text("**не закрыто")},
		"||тайна||":              {{Kind: Spoiler, Children: []Node{text("тайна")}}},
		"`**код**`":              {{Kind: Code, Text: "**код**"}},
		"```\n>>1\n*x*\n```":     {{Kind: CodeBlock, Text: ">>1\n*x*"}},
		"```\nбез конца":         {text("```"), {Kind: Break}, text("без конца")},
		"https://a.b/c.":         {{Kind: URL, Text: "https://a.b/c"}, text(".")},
		"(https://a.b)":          {text("("), {Kind: URL, Text: "https://a.b"}, text(")")},
		"javascript:x":           {text("javascript:x")},
		"/roll 1-6":              {{Kind: Roll, Text: "1-6"}},
		"/roll 6-1":              {text("/roll 6-1")},
		"/flip 50%":              {{Kind: Flip, Text: "50%"}},
	}
	for in, want := range tests {
		if got := Parse(in); !reflect.DeepEqual(got, want) {
			t.Errorf("Parse(%q)\n got %+v\nwant %+v", in, got, want)
		}
	}
}

func TestRefsAreDistinctAndSkipCode(t *testing.T) {
	got := Refs(Parse(">>1 **>>2** >>1 `>>3`"))
	if want := []int64{1, 2}; !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

func TestThrowStaysInRange(t *testing.T) {
	nodes := Parse("/roll 3-5\n/flip 0%")
	for range 200 {
		got := Throw(nodes)
		if len(got) != 2 || got[0] < 3 || got[0] > 5 || got[1] != 0 {
			t.Fatalf("got %v", got)
		}
	}
}

func FuzzParse(f *testing.F) {
	f.Add("**a||b**||\n>q\n```\nx\n```\n/roll 1-2 https://x.y")
	f.Fuzz(func(t *testing.T, s string) {
		if len(s) > 5000 {
			return
		}
		nodes := Parse(s)
		if len(Throw(nodes)) > maxRolls {
			t.Error("too many rolls")
		}
		if !strings.Contains(s, ">>") && len(Refs(nodes)) > 0 {
			t.Error("ref from nowhere")
		}
	})
}

func BenchmarkParse(b *testing.B) {
	for _, tc := range []struct{ name, body string }{
		{"Plain", strings.Repeat("Привет, как дела? ", 50)},
		{"Mixed", strings.Repeat(">>42 **текст** ||тайна|| https://example.com/abc\n", 20)},
	} {
		b.Run(tc.name, func(b *testing.B) {
			for b.Loop() {
				_ = Parse(tc.body)
			}
		})
	}
}
