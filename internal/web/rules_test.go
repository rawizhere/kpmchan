package web_test

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"regexp"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/rawizhere/kpmchan/internal/board"
	"github.com/rawizhere/kpmchan/internal/store"
	"github.com/rawizhere/kpmchan/internal/store/storetest"
)

// Routes with a parameter that names no board, thread or post.
var publicRoutes = map[string]string{
	"GET /posts/player/{kind}/{mediaID}":        "an outside service",
	"GET /posts/player/youtube/{mediaID}/cover": "an outside service",
	"GET /media/{name}":                         "the name is a hash that only the post shows",
	"GET /thumb/{name}":                         "the name is a hash that only the post shows",
	"GET /sticker/{name}":                       "stickers are public",
	"GET /captcha/{file}":                       "a random id",
}

// Every new route has to hide a staff board, or be listed above with the reason.
func TestEveryRouteHidesStaffBoards(t *testing.T) {
	s := newSite(t, storetest.Relaxed())
	storetest.Board(t, s.store, "mods", func(b *board.Board) { b.StaffOnly = true })
	id, err := s.store.CreatePost(t.Context(), store.NewPost{Board: "mods", Subject: "s", Body: "секрет", Staff: storetest.Admin})
	if err != nil {
		t.Fatal(err)
	}
	const password = "long enough password"
	if err := s.store.CreateAccount(t.Context(), nil, "mina", password, false); err != nil {
		t.Fatal(err)
	}
	staff, err := s.store.AllStaff(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if err := s.store.SetRole(t.Context(), storetest.Admin, staff[0].ID, "kpop", board.Owner); err != nil {
		t.Fatal(err)
	}
	visitor, stranger := s.browser(), s.browser()
	visitor.http.Transport, stranger.http.Transport = &roaming{}, &roaming{}
	stranger.form("/staff/login", "name", "mina", "password", password)

	source, err := os.ReadFile("server.go")
	if err != nil {
		t.Fatal(err)
	}
	routes := regexp.MustCompile(`\b(handle|upload|staff|admin)\("((GET|POST) ([^"]+))"`).FindAllStringSubmatch(string(source), -1)
	if len(routes) < 40 {
		t.Fatalf("found only %d routes", len(routes))
	}
	number := fmt.Sprint(id)
	fill := strings.NewReplacer("{board}", "mods", "{slug}", "mods", "{thread}", number, "{id}", number, "{$}", "")
	for _, route := range routes {
		kind, pattern, method, path := route[1], route[2], route[3], fill.Replace(route[4])
		if publicRoutes[pattern] != "" || !strings.Contains(pattern, "{") || pattern == "GET /{$}" {
			continue
		}
		for name, b := range map[string]browser{"visitor": visitor, "owner of another board": stranger} {
			var p page
			if method == http.MethodGet {
				p = b.get(path)
			} else {
				p = b.form(path, "body", "x", "subject", "x", "reason", "x", "emoji", "👍", "delete", "1")
			}
			hidden := p.status == http.StatusNotFound || p.status == http.StatusForbidden || kind != "handle" && p.url == "/staff/login"
			if !hidden || strings.Contains(p.body, "секрет") {
				t.Errorf("%s, %s: %d at %s", pattern, name, p.status, p.url)
			}
		}
	}
	if _, err := s.store.Post(t.Context(), id); err != nil {
		t.Errorf("the hidden post: %v", err)
	}
	for _, path := range []string{"/", "/all/", "/all/catalog", "/posts/search?q=" + "%D1%81%D0%B5%D0%BA%D1%80%D0%B5%D1%82"} {
		if p := stranger.get(path); p.status != http.StatusOK || strings.Contains(p.body, "/mods/") {
			t.Errorf("%s: %d, shows a staff board", path, p.status)
		}
	}
}

// roaming takes a new address for every request, so the rate limits do not answer before the handlers.
type roaming struct{ n atomic.Int64 }

func (r *roaming) RoundTrip(req *http.Request) (*http.Response, error) {
	req = req.Clone(req.Context())
	n := r.n.Add(1)
	req.Header.Set("X-Address", fmt.Sprintf("192.0.%d.%d", 2+n/250, 1+n%250))
	return http.DefaultTransport.RoundTrip(req)
}

type queryCount struct{ n atomic.Int64 }

func (q *queryCount) TraceQueryStart(ctx context.Context, _ *pgx.Conn, _ pgx.TraceQueryStartData) context.Context {
	q.n.Add(1)
	return ctx
}

func (q *queryCount) TraceQueryEnd(context.Context, *pgx.Conn, pgx.TraceQueryEndData) {}

// Counts do not depend on the machine, so they catch a query in a loop where timings cannot.
func TestQueryBudget(t *testing.T) {
	var queries queryCount
	s := newSite(t, storetest.Relaxed(), func(c *pgxpool.Config) { c.ConnConfig.Tracer = &queries })
	var thread int64
	for i := range 12 {
		id, err := s.store.CreatePost(t.Context(), store.NewPost{Board: "kpop", Subject: "s", Body: "слово", Staff: storetest.Admin})
		if err != nil {
			t.Fatal(err)
		}
		for range 5 + 10*i {
			n := store.NewPost{Board: "kpop", ThreadID: id, Body: fmt.Sprintf(">>%d\nслово", id), Staff: storetest.Admin}
			if _, err := s.store.CreatePost(t.Context(), n); err != nil {
				t.Fatal(err)
			}
		}
		thread = id
	}
	b := s.browser()
	for _, tt := range []struct {
		path       string
		cold, warm int64
	}{
		{"/", 6, 0},
		{"/kpop/", 7, 0},
		{"/kpop/catalog", 6, 0},
		{fmt.Sprintf("/kpop/%d", thread), 6, 0},
		{fmt.Sprintf("/posts/%d/embed", thread), 5, 5},
		{"/posts/search?q=%D1%81%D0%BB%D0%BE%D0%B2%D0%BE", 1, 1},
	} {
		for _, visit := range []struct {
			name string
			most int64
		}{{"first", tt.cold}, {"next", tt.warm}} {
			queries.n.Store(0)
			if p := b.get(tt.path); p.status != http.StatusOK {
				t.Fatalf("%s: %d", tt.path, p.status)
			}
			if got := queries.n.Load(); got > visit.most {
				t.Errorf("%s, %s visit: %d queries, the budget is %d", tt.path, visit.name, got, visit.most)
			}
		}
	}
}
