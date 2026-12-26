package view

import (
	"context"
	"html"
	"io"
	"strconv"
	"strings"

	"github.com/a-h/templ"

	"github.com/rawizhere/kpmchan/internal/board"
	"github.com/rawizhere/kpmchan/internal/markup"
)

var wrappers = map[markup.Kind][2]string{
	markup.Bold:    {"<strong>", "</strong>"},
	markup.Italic:  {"<em>", "</em>"},
	markup.Strike:  {"<s>", "</s>"},
	markup.Quote:   {`<span class="quote">`, "</span>"},
	markup.Spoiler: {`<span class="spoiler" tabindex="0">`, "</span>"},
}

// body writes HTML directly because long threads have thousands of small nodes.
func body(p board.Post) templ.Component {
	return templ.ComponentFunc(func(ctx context.Context, w io.Writer) error {
		var b strings.Builder
		b.Grow(len(p.Body) * 2)
		text := p.Body
		if p.Board == board.RoomsSlug && text == board.SharedRoomText {
			text = tr(ctx, text)
		}
		writeNodes(ctx, &b, p, markup.Parse(text))
		_, err := io.WriteString(w, b.String())
		return err
	})
}

func writeNodes(ctx context.Context, b *strings.Builder, p board.Post, nodes []markup.Node) {
	for _, n := range nodes {
		text := html.EscapeString(n.Text)
		switch n.Kind {
		case markup.Text:
			b.WriteString(text)
		case markup.Break:
			b.WriteString("<br>")
		case markup.Code:
			b.WriteString("<code>" + text + "</code>")
		case markup.CodeBlock:
			b.WriteString("<pre><code>" + text + "</code></pre>")
		case markup.URL:
			b.WriteString("<a")
			if media := board.MediaPreview(n.Text); media.Kind != "" {
				b.WriteString(` data-media="` + media.Kind + "/" + media.ID + `"`)
			}
			b.WriteString(` href="` + text + `" rel="nofollow ugc noopener noreferrer" target="_blank">` + text + `</a>`)
		case markup.Ref:
			writeRef(ctx, b, p, n.ID)
		case markup.Roll, markup.Flip:
			writeDice(ctx, b, p, n, text)
		default:
			b.WriteString(wrappers[n.Kind][0])
			writeNodes(ctx, b, p, n.Children)
			b.WriteString(wrappers[n.Kind][1])
		}
	}
}

func writeRef(ctx context.Context, b *strings.Builder, p board.Post, id int64) {
	number := strconv.FormatInt(id, 10)
	link, ok := p.Links[id]
	if !ok {
		b.WriteString(`<span class="ref-dead">&gt;&gt;` + number + `</span>`)
		return
	}
	b.WriteString(`<a class="ref" data-ref="` + number + `" href="` + link.Path() + `">&gt;&gt;` + number)
	switch {
	case link.ThreadID != p.ThreadID:
		b.WriteString(" →")
	case id == p.ThreadID:
		b.WriteString(" (" + tr(ctx, "ОП") + ")")
	}
	b.WriteString("</a>")
}

func writeDice(ctx context.Context, b *strings.Builder, p board.Post, n markup.Node, spec string) {
	if n.ID >= int64(len(p.Rolls)) {
		b.WriteString(spec)
		return
	}
	result := strconv.Itoa(int(p.Rolls[n.ID]))
	if n.Kind == markup.Flip {
		result = tr(ctx, "мимо")
		if p.Rolls[n.ID] == 1 {
			result = tr(ctx, "выпало")
		}
	}
	b.WriteString(`<span class="dice">` + spec + `: <b>` + result + `</b></span>`)
}
