package view

import (
	"slices"
	"strings"
	"testing"

	"github.com/rawizhere/kpmchan/internal/board"
)

func render(t testing.TB, p board.Post) string {
	t.Helper()
	var b strings.Builder
	if err := body(p).Render(t.Context(), &b); err != nil {
		t.Fatal(err)
	}
	return b.String()
}

func TestBody(t *testing.T) {
	links := map[int64]board.Link{1: {PostID: 1, ThreadID: 1, Board: "kpop"}, 9: {PostID: 9, ThreadID: 8, Board: "b"}}
	tests := map[string]string{
		`<script>`:             `&lt;script&gt;`,
		`>тест`:                `<span class="quote">&gt;тест</span>`,
		`>>1`:                  `<a class="ref" data-ref="1" href="/kpop/1?post=1#p1">&gt;&gt;1 (ОП)</a>`,
		`>>9`:                  `<a class="ref" data-ref="9" href="/b/8?post=9#p9">&gt;&gt;9 →</a>`,
		`>>404`:                `<span class="ref-dead">&gt;&gt;404</span>`,
		`/roll 1-6`:            `<span class="dice">1-6: <b>4</b></span>`,
		`https://x.y/?a=1&b='`: `<a href="https://x.y/?a=1&amp;b=" rel="nofollow ugc noopener noreferrer" target="_blank">https://x.y/?a=1&amp;b=</a>&#39;`,
	}
	for in, want := range tests {
		if got := render(t, board.Post{ID: 2, ThreadID: 1, Body: in, Links: links, Rolls: []int32{4}}); got != want {
			t.Errorf("%q\n got %s\nwant %s", in, got, want)
		}
	}
}

func TestPager(t *testing.T) {
	for _, c := range []struct {
		pager Pager
		want  []int
	}{
		{Pager{0, 1}, []int{1}},
		{Pager{0, 9}, []int{1, 0, 7, 8, 9}},
		{Pager{5, 9}, []int{1, 0, 3, 4, 5, 6, 7, 0, 9}},
		{Pager{2, 9}, []int{1, 2, 3, 4, 0, 9}},
	} {
		if got := c.pager.near(); !slices.Equal(got, c.want) {
			t.Errorf("%+v: %v, want %v", c.pager, got, c.want)
		}
	}
	thread := board.Thread{PostCount: 251}
	for number, want := range map[int][2]int{0: {2, 150}, 1: {0, 0}, 3: {2, 200}} {
		if page, count := earlier(thread, number, 100); page != want[0] || count != want[1] {
			t.Errorf("before page %d: page %d, %d replies, want %v", number, page, count, want)
		}
	}
}

func FuzzBody(f *testing.F) {
	f.Add(`**<img src=x onerror=alert(1)>** https://a.b/"onmouseover="x`)
	f.Fuzz(func(t *testing.T, s string) {
		if len(s) > 2000 {
			return
		}
		got := render(t, board.Post{ID: 2, ThreadID: 1, Body: s})
		if strings.Contains(got, "<img") || strings.Contains(got, "<script") {
			t.Errorf("tag from the visitor: %s", got)
		}
	})
}

func TestPlayerAttributes(t *testing.T) {
	got := render(t, board.Post{Body: "https://youtu.be/dQw4w9WgXcQ?t=42 https://example.com/user/status/123456789012345"})
	if strings.Count(got, "data-media=") != 1 || !strings.Contains(got, `data-media="youtube/dQw4w9WgXcQ" href="https://youtu.be/dQw4w9WgXcQ?t=42"`) {
		t.Fatal(got)
	}
}

func TestEnglishPostBody(t *testing.T) {
	var b strings.Builder
	p := board.Post{ThreadID: 1, Links: map[int64]board.Link{1: {PostID: 1, ThreadID: 1, Board: "kpop"}}, Body: ">>1\n/flip 50%\n/flip 50%", Rolls: []int32{1, 0}}
	if err := body(p).Render(WithLang(t.Context(), "en"), &b); err != nil {
		t.Fatal(err)
	}
	for _, part := range []string{"(OP)", ">hit<", ">miss<"} {
		if !strings.Contains(b.String(), part) {
			t.Fatal(b.String())
		}
	}
}
