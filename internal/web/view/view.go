// Package view renders pages.
package view

import (
	"cmp"
	"context"
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/a-h/templ"

	"github.com/rawizhere/pabochan/internal/board"
	"github.com/rawizhere/pabochan/internal/markup"
)

// Site is the part of a page that does not depend on the visitor.
type Site struct {
	Name     string
	BaseURL  string
	Location *time.Location
	CSS      string
	KpopCSS  string
	JS       string
	Icon     string
}

// Page is the frame around the content.
type Page struct {
	Players         bool
	YouTubeNoCookie bool
	SearchEnabled   bool
	ChatFeed        bool
	Releases        bool
	Kpopmaxxing     bool
	KpopHome        templ.Component
	Live            bool
	Reactions       bool
	Rooms           bool
	Framed          bool
	Watched         []board.Room
	ThreadID        int64
	Site
	Title       string
	Theme       string
	Description string
	Image       string
	Accent      string
	Boards      []board.Board
	Current     string
	Staff       *board.Staff
}

func (p Page) moduleURL(name string) string {
	if !strings.HasSuffix(p.JS, "app.js") {
		return ""
	}
	return strings.TrimSuffix(p.JS, "app.js") + name
}

// KpopScript resolves a kpopmaxxing module under the shared JS version path so ui.js is loaded once.
func (p Page) KpopScript(name string) string {
	return p.moduleURL("kpopmaxxing/" + name)
}

func (p Page) fullTitle() string {
	if p.Title == "" {
		return p.Name
	}
	return p.Title + " · " + p.Name
}

func (p Page) visibleBoards() []board.Board {
	return slices.DeleteFunc(slices.Clone(p.Boards), func(b board.Board) bool { return !p.Staff.CanView(b) })
}

func (p Page) sections(ctx context.Context) []board.Board {
	boards := p.visibleBoards()
	if p.Rooms {
		rooms := board.RoomsBoard
		rooms.Title, rooms.Description = tr(ctx, rooms.Title), tr(ctx, rooms.Description)
		boards = append(boards, rooms)
	}
	return boards
}

func (p Page) accentClass() string {
	if p.Accent == "" {
		return "accent-rose"
	}
	return "accent-" + p.Accent
}

// Form is a posting form with what the visitor has already typed.
type Form struct {
	Board       board.Board
	ThreadID    int64
	Subject     string
	Name        string
	Names       bool
	Icon        string
	Icons       bool
	Sticker     string
	Stickers    bool
	Body        string
	Sage        bool
	CaptchaID   string
	NeedCaptcha bool
	Stamp       string
	IsStaff     bool
	Files       bool
	AudioVideo  bool
	URLUploads  bool
	Polls       bool
	VideoURL    string
	VideoRotate int
	MaxFileMB   int
	Error       string
}

type RoomForm struct {
	Form
	Link           string
	HostOnly       bool
	MaxSeconds     int
	RepeatSeconds  int
	AllowPlaylists bool
	Playlist       bool
}

func Watched(rooms []board.Room) []board.Room {
	return slices.DeleteFunc(slices.Clone(rooms), func(r board.Room) bool { return !r.Active() })
}

func totalViewers(rooms []board.Room) int {
	n := 0
	for _, r := range rooms {
		n += r.Viewers
	}
	return n
}

func splitRooms(rooms []board.Room) (busy, quiet []board.Room) {
	for _, r := range rooms {
		if r.Viewers > 0 {
			busy = append(busy, r)
		} else {
			quiet = append(quiet, r)
		}
	}
	return busy, quiet
}

func roomName(ctx context.Context, r board.Room) string {
	if r.Shared {
		return tr(ctx, r.Name)
	}
	return r.Name
}

func roomNow(ctx context.Context, r board.Room) string {
	switch {
	case r.PlayingID == 0:
		return tr(ctx, "Nothing is playing")
	case r.Paused:
		return "❚❚ " + r.Title
	}
	return "▶ " + r.Title
}

func roomPath(id int64, rest string) templ.SafeURL {
	return templ.SafeURL(threadPath(board.RoomsSlug, id) + rest)
}

func videoCover(video string) string { return "/posts/player/youtube/" + video + "/cover" }

func watchLink(video string) templ.SafeURL {
	return templ.SafeURL("https://www.youtube.com/watch?v=" + video)
}

func roomLength(ctx context.Context, seconds int) string {
	if seconds < 3600 {
		return plural(ctx, seconds/60, "minute")
	}
	return plural(ctx, seconds/3600, "hour")
}

func (f Form) action() templ.SafeURL {
	if f.ThreadID == 0 {
		return templ.SafeURL("/" + f.Board.Slug + "/")
	}
	return templ.SafeURL(threadPath(f.Board.Slug, f.ThreadID))
}

func (f Form) accept() string {
	images := "image/jpeg,image/png,image/gif,image/webp"
	if !f.AudioVideo {
		return images
	}
	return images + ",video/mp4,video/webm,audio/mpeg,audio/ogg"
}

func threadPath(slug string, id int64) string { return "/" + slug + "/" + strconv.FormatInt(id, 10) }

func postPath(p board.Post) string {
	return board.Link{PostID: p.ID, ThreadID: p.ThreadID, Board: p.Board}.Path()
}

// answerPath opens the form with a reference to the post.
func answerPath(p board.Post) templ.SafeURL {
	return templ.SafeURL(fmt.Sprintf("%s?reply=%d#reply", threadPath(p.Board, p.ThreadID), p.ID))
}

// ThreadPath leads to a page of a thread. Page 0 holds the newest replies.
func ThreadPath(t board.Thread, number int) string {
	path := threadPath(t.Board, t.ID)
	if number == 0 {
		return path
	}
	return fmt.Sprintf("%s?page=%d", path, number)
}

// Pager describes the pages of a thread. Number 0 is the page with the newest replies.
type Pager struct {
	Number int
	Total  int
}

// near lists the first page, the last one and the neighbours of the current one. 0 stands for a gap.
func (p Pager) near() []int {
	const around = 2
	current := p.Number
	if current == 0 {
		current = p.Total
	}
	var out []int
	for n := 1; n <= p.Total; n++ {
		switch {
		case n == 1, n == p.Total, n >= current-around && n <= current+around:
			out = append(out, n)
		case out[len(out)-1] != 0:
			out = append(out, 0)
		}
	}
	return out
}

// earlier returns the page before the shown replies and how many replies are older than them.
func earlier(t board.Thread, number, size int) (page, count int) {
	if number == 0 {
		count = max(0, t.Replies()-size)
	} else {
		count = (number - 1) * size
	}
	return (count + size - 1) / size, count
}

func num(n int64) string { return strconv.FormatInt(n, 10) }

func pagePath(slug string, number int) string {
	if number == 1 {
		return "/" + slug + "/"
	}
	return fmt.Sprintf("/%s/?page=%d", slug, number)
}

// PageTitle is the subject with the board, for tabs and link previews.
func PageTitle(t board.Thread) string { return t.Subject + " · /" + t.Board + "/" }

// Excerpt cuts a body to one plain line.
func Excerpt(body string, limit int) string {
	text := markup.Plain(markup.Parse(body))
	for i := range text {
		if limit == 0 {
			return strings.TrimSpace(text[:i]) + "…"
		}
		limit--
	}
	return text
}

func fileLength(f board.File) string {
	sec := f.DurationMS / 1000
	return fmt.Sprintf("%d:%02d", sec/60, sec%60)
}

func fileFormat(f board.File) string {
	return strings.ToUpper(cmp.Or(f.Codec, f.Ext))
}

var (
	weekdaysRU = [...]string{"Вс", "Пн", "Вт", "Ср", "Чт", "Пт", "Сб"}
	weekdaysEN = [...]string{"Sun", "Mon", "Tue", "Wed", "Thu", "Fri", "Sat"}
	weekdaysKO = [...]string{"일", "월", "화", "수", "목", "금", "토"}
)

// stamp prints a time in the site zone. app.js switches it to the visitor's zone.
func stamp(at time.Time, zone *time.Location) templ.Component {
	return templ.ComponentFunc(func(ctx context.Context, w io.Writer) error {
		local := at.In(zone)
		var day string
		switch LangOf(ctx) {
		case "ru":
			day = weekdaysRU[local.Weekday()]
		case "ko":
			day = weekdaysKO[local.Weekday()]
		default:
			day = weekdaysEN[local.Weekday()]
		}
		_, err := fmt.Fprintf(w, `<time datetime="%s">%s %s %s</time>`, at.UTC().Format(time.RFC3339),
			local.Format("02/01/06"), day, local.Format("15:04"))
		return err
	})
}

type originKey struct{}

func WithOrigin(ctx context.Context, origin string) context.Context {
	return context.WithValue(ctx, originKey{}, origin)
}

type kpopKey struct{}

func WithKpopmaxxing(ctx context.Context, enabled bool) context.Context {
	return context.WithValue(ctx, kpopKey{}, enabled)
}

func KpopmaxxingOf(ctx context.Context) bool {
	v, _ := ctx.Value(kpopKey{}).(bool)
	return v
}

// RenderPost makes the fragment that live updates and replay use.
func RenderPost(zone *time.Location, origin string) func(board.Post, string) string {
	ctx := WithOrigin(context.Background(), origin)
	return func(p board.Post, lang string) string {
		var b strings.Builder
		if err := Post(p, zone).Render(WithLang(ctx, lang), &b); err != nil {
			return ""
		}
		return b.String()
	}
}

func signature(ctx context.Context, author, tripcode string) string {
	if author == "" && tripcode == "" {
		return tr(ctx, "Anonymous")
	}
	return author + tripcode
}
