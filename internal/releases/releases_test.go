package releases

import (
	"bytes"
	"fmt"
	"image"
	"image/png"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/rawizhere/kpmchan/internal/board"
	"github.com/rawizhere/kpmchan/internal/media"
	"github.com/rawizhere/kpmchan/internal/store"
	"github.com/rawizhere/kpmchan/internal/store/storetest"
)

type fakePost struct {
	modified, artist, day string
	artistID              int64
}

type fakeSource struct {
	mu      sync.Mutex
	posts   map[int64]fakePost
	total   int
	details int
}

func (f *fakeSource) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var rows []string
	q := r.URL.Query()
	switch {
	case strings.HasPrefix(r.URL.Path, "/pic/"):
		_ = png.Encode(w, image.NewGray(image.Rect(0, 0, 400, 400)))
		return
	case !strings.HasSuffix(r.URL.Path, "/album"):
		for _, p := range f.posts {
			if r.URL.Path == "/wp-json/wp/v2/group" {
				rows = append(rows, fmt.Sprintf(`{"id":%d,"name":"%s"}`, p.artistID, p.artist))
			}
		}
	case q.Has("include"):
		f.details++
		for id := range strings.SplitSeq(q.Get("include"), ",") {
			n, _ := strconv.ParseInt(id, 10, 64)
			p := f.posts[n]
			rows = append(rows, fmt.Sprintf(`{"id":%d,"link":"http://%s/album/%d/","title":{"rendered":"%s – Song %d (2030)"},"content":{"rendered":""},
				"excerpt":{"rendered":"%s · 6 PM KST"},"_embedded":{"wp:featuredmedia":[{"source_url":"http://%s/pic/%d.png"}]}}`,
				n, r.Host, n, p.artist, n, p.day, r.Host, n))
		}
	default:
		w.Header().Set("X-WP-Total", strconv.Itoa(max(f.total, len(f.posts))))
		w.Header().Set("X-WP-TotalPages", "1")
		for id, p := range f.posts {
			rows = append(rows, fmt.Sprintf(`{"id":%d,"modified_gmt":"%s","group":[%d],"artist_solo":[]}`, id, p.modified, p.artistID))
		}
	}
	_, _ = fmt.Fprintf(w, "[%s]", strings.Join(rows, ","))
}

func (f *fakeSource) set(change func()) {
	f.mu.Lock()
	defer f.mu.Unlock()
	change()
}

func titles(t *testing.T, s *store.Store, f board.ReleaseFilter) []string {
	t.Helper()
	f.Limit = board.ReleaseLimit
	found, err := s.Releases(t.Context(), f)
	if err != nil {
		t.Fatal(err)
	}
	out := []string{}
	for _, r := range found {
		out = append(out, r.Day.Format(time.DateOnly)+" "+r.Title)
	}
	return out
}

func TestCheck(t *testing.T) {
	settings := storetest.Relaxed()
	settings.Releases = true
	db := storetest.New(t, settings)
	library, err := media.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	fake := &fakeSource{posts: map[int64]fakePost{
		1: {"2026-01-01T00:00:00", "Alpha", "January 5, 2020", 11},
		2: {"2026-01-01T00:00:00", "Beta", "March 5, 2090", 12},
		3: {"2026-01-01T00:00:00", "Beta", "March 9, 2090", 12},
	}}
	server := httptest.NewServer(fake)
	defer server.Close()
	service := New(db, library)
	service.source.base, service.source.pause = server.URL, 0
	expect := func(step string, f board.ReleaseFilter, want ...string) {
		t.Helper()
		if got := titles(t, db, f); !slices.Equal(got, want) {
			t.Errorf("%s: got %q, want %q", step, got, want)
		}
	}
	status := func() board.ReleaseStatus {
		t.Helper()
		status, err := db.ReleaseStatus(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		return status
	}

	service.check(t.Context())
	if got := status(); got.Error != "" || got.Posts != 3 || got.Covers != 3 || got.FinishedAt == nil {
		t.Fatalf("first check: %+v", got)
	}
	all := board.ReleaseFilter{}
	expect("first check", all, "2020-01-05 Song 1", "2090-03-05 Song 2", "2090-03-09 Song 3")
	expect("newest", board.ReleaseFilter{Newest: true, Year: 2090}, "2090-03-09 Song 3", "2090-03-05 Song 2")
	expect("artist", board.ReleaseFilter{ArtistID: 11}, "2020-01-05 Song 1")
	expect("month", board.ReleaseFilter{Month: time.March}, "2090-03-05 Song 2", "2090-03-09 Song 3")
	covers, err := db.ReleaseCovers(t.Context())
	if err != nil || len(covers) != 1 {
		t.Fatalf("covers %q: %v", covers, err)
	}
	if _, err := library.Cover(covers[0]); err != nil {
		t.Error(err)
	}

	before, asked := db.Changes(), fake.details
	service.check(t.Context())
	if db.Changes() != before || fake.details != asked {
		t.Error("a check without news must not clear the cache or download posts")
	}

	fake.set(func() {
		fake.posts[2] = fakePost{"2026-02-01T00:00:00", "Beta", "April 1, 2090", 12}
		delete(fake.posts, 1)
		delete(fake.posts, 3)
	})
	service.check(t.Context())
	expect("moved, cancelled and archived", all, "2020-01-05 Song 1", "2090-04-01 Song 2")

	fake.set(func() { fake.total = 50; delete(fake.posts, 2) })
	service.check(t.Context())
	if status().Error == "" {
		t.Error("an incomplete index must fail")
	}
	expect("incomplete index", all, "2020-01-05 Song 1", "2090-04-01 Song 2")

	if err := db.SetReleaseArtists(t.Context(), storetest.Admin, []int64{11, 12}, []int64{11}); err != nil {
		t.Fatal(err)
	}
	expect("artist turned off", all, "2020-01-05 Song 1")

	settings.ReleaseNewArtists = false
	if err := db.SaveSettings(t.Context(), storetest.Admin, settings); err != nil {
		t.Fatal(err)
	}
	fake.set(func() {
		fake.total = 0
		fake.posts[4] = fakePost{"2026-02-01T00:00:00", "Gamma", "May 1, 2090", 13}
	})
	service.check(t.Context())
	expect("new artist waits for staff", all, "2020-01-05 Song 1")
}

func TestDue(t *testing.T) {
	now := time.Now()
	ago := func(d time.Duration) *time.Time { at := now.Add(-d); return &at }
	for name, c := range map[string]struct {
		status board.ReleaseStatus
		want   bool
	}{
		"never":       {board.ReleaseStatus{}, true},
		"recent":      {board.ReleaseStatus{StartedAt: ago(2 * time.Hour)}, false},
		"old":         {board.ReleaseStatus{StartedAt: ago(7 * time.Hour)}, true},
		"failed":      {board.ReleaseStatus{StartedAt: ago(2 * time.Hour), Error: "x"}, true},
		"just failed": {board.ReleaseStatus{StartedAt: ago(time.Minute), Error: "x"}, false},
	} {
		if due(c.status, 6, now) != c.want {
			t.Error(name)
		}
	}
}

func TestCoverStaysAtSource(t *testing.T) {
	s := newSource()
	for _, address := range []string{"http://127.0.0.1/a.png", "https://kpopofficial.com.evil.example/a.png", "https://kpopofficial.com@evil.example/a.png"} {
		if _, err := s.cover(t.Context(), address); err == nil || !strings.Contains(err.Error(), "another site") {
			t.Errorf("%s: %v", address, err)
		}
	}
}

func TestCoverRejectsOtherFiles(t *testing.T) {
	library, err := media.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := library.SaveCover(bytes.Repeat([]byte("<svg>"), 100)); err == nil {
		t.Error("not a picture was saved")
	}
	if _, err := library.Cover("../secret.jpg"); err == nil {
		t.Error("a path outside of the covers was accepted")
	}
}
