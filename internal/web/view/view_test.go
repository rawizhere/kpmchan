package view

import (
	"context"
	"strings"
	"testing"

	"github.com/rawizhere/kpmchan/internal/board"
)

func TestLayoutTheme(t *testing.T) {
	for _, tc := range []struct {
		theme       string
		wantAttr    string
		wantChecked bool
	}{
		{"light", `data-theme="light"`, true},
		{"dark", `data-theme="dark"`, false},
		{"", "", false},
		{"evil", "", false},
	} {
		var b strings.Builder
		p := Page{Site: Site{Name: "kpmchan"}, Theme: tc.theme}
		if err := Layout(p).Render(WithLang(context.Background(), "ru"), &b); err != nil {
			t.Fatal(err)
		}
		html := b.String()
		if tc.wantAttr != "" && !strings.Contains(html, tc.wantAttr) {
			t.Errorf("theme %q: missing %s", tc.theme, tc.wantAttr)
		}
		if tc.wantAttr == "" && strings.Contains(html, "data-theme=") {
			t.Errorf("theme %q: unexpected data-theme attribute", tc.theme)
		}
		hasChecked := strings.Contains(html, `<input type="checkbox" checked`)
		if hasChecked != tc.wantChecked {
			t.Errorf("theme %q: checked=%v, want %v", tc.theme, hasChecked, tc.wantChecked)
		}
	}
}

func TestEnglishMarkupHintAndBoardTitles(t *testing.T) {
	ctx := WithLang(context.Background(), "en")

	var formBuf strings.Builder
	f := Form{Board: board.Board{Slug: "kpop"}, ThreadID: 1}
	if err := PostForm(f).Render(ctx, &formBuf); err != nil {
		t.Fatal(err)
	}
	formHTML := formBuf.String()
	for _, want := range []string{"&gt;quote", "**bold**", "*italic*", "~~strike~~", "||spoiler||", "`code`"} {
		if !strings.Contains(formHTML, want) {
			t.Errorf("English PostForm missing %q", want)
		}
	}
	if strings.Contains(formHTML, "цитата") {
		t.Errorf("English PostForm still contains Russian markup hint")
	}

	// Admin-authored board title matching a Russian UI string must not be translated, while built-in /all/ must be.
	var pageBuf strings.Builder
	p := Page{
		Site:   Site{Name: "kpmchan"},
		Boards: []board.Board{{Slug: "find", Title: "Поиск", Category: "General"}},
	}
	if err := Layout(p).Render(ctx, &pageBuf); err != nil {
		t.Fatal(err)
	}
	pageHTML := pageBuf.String()
	if !strings.Contains(pageHTML, `title="All boards"`) {
		t.Errorf("expected built-in /all/ title to translate to All boards")
	}
	if !strings.Contains(pageHTML, `title="Поиск"`) {
		t.Errorf("admin board title Поиск was unexpectedly translated")
	}
}
