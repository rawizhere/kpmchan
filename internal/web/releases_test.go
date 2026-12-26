package web_test

import (
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/rawizhere/kpmchan/internal/board"
	"github.com/rawizhere/kpmchan/internal/store/storetest"
)

func seedReleases(t *testing.T, s site) {
	t.Helper()
	today := board.KoreanToday()
	at := today.AddDate(0, 0, 1).Add(9 * time.Hour)
	posts := []board.ReleasePost{
		{ID: 1, ArtistIDs: []int64{11}, Releases: []board.Release{{Day: today.AddDate(0, 0, -2), Artist: "Alpha", Kind: "1st Album", Title: "Past song"}}},
		{ID: 2, ArtistIDs: []int64{12}, Releases: []board.Release{{
			Day: today.AddDate(0, 0, 1), At: &at, Artist: "Beta", Kind: "2nd EP", Title: "Next song", Track: "Title track", YouTube: "https://www.youtube.com/watch?v=abcdefgh",
		}}},
		{ID: 3, ArtistIDs: []int64{12}, Releases: []board.Release{{Day: time.Date(2020, 3, 5, 0, 0, 0, 0, time.UTC), Artist: "Beta", Title: "Old song"}}},
	}
	for i := range posts {
		posts[i].SourceURL = "https://kpopofficial.com/album/x/"
	}
	if err := s.store.SaveReleaseArtists(t.Context(), []board.ReleaseArtist{{ID: 11, Name: "Alpha"}, {ID: 12, Name: "Beta"}}, true); err != nil {
		t.Fatal(err)
	}
	if err := s.store.SaveReleasePosts(t.Context(), posts); err != nil {
		t.Fatal(err)
	}
}

func TestReleases(t *testing.T) {
	settings := storetest.Relaxed()
	s := newSite(t, settings)
	seedReleases(t, s)
	b := s.browser()
	if p := b.get("/releases/"); p.status != http.StatusNotFound {
		t.Errorf("section is off, got %d", p.status)
	}
	if strings.Contains(b.get("/").body, "/releases/") {
		t.Error("the home page links to a section that is off")
	}

	settings.Releases = true
	if err := s.store.SaveSettings(t.Context(), storetest.Admin, settings); err != nil {
		t.Fatal(err)
	}
	home := b.get("/").body
	if !strings.Contains(home, "Next song") || strings.Contains(home, "Past song") || !strings.Contains(home, `href="/releases/"`) {
		t.Error("the home page must list only what comes next")
	}
	for path, want := range map[string]string{
		"/releases/?year=":                       "Next song,Past song,Old song",
		"/releases/?artist=&month=&year=2020":    "Old song",
		"/releases/?artist=12":                   "Next song,Old song",
		"/releases/?artist=12&month=3&year=2020": "Old song",
		"/releases/?artist=11&month=3&year=2020": "",
		"/releases/?q=title%20track":             "Next song",
		"/releases/?q=alpha":                     "Past song",
		"/releases/?q=old":                       "Old song",
	} {
		p := b.get(path)
		var found []string
		for _, title := range []string{"Next song", "Past song", "Old song"} {
			if strings.Contains(p.body, "<strong>"+title+"</strong>") {
				found = append(found, title)
			}
		}
		if got := strings.Join(found, ","); p.status != http.StatusOK || got != want {
			t.Errorf("%s: %d %q, want %q", path, p.status, got, want)
		}
	}
	if p := b.get("/releases"); p.url != "/releases/" || p.status != http.StatusOK {
		t.Errorf("no slash: %d %s", p.status, p.url)
	}
	for _, path := range []string{"/releases/?month=13", "/releases/?year=x", "/releases/?artist=99", "/releases/cover/..%2fx.jpg"} {
		if p := b.get(path); p.status != http.StatusNotFound {
			t.Errorf("%s: %d", path, p.status)
		}
	}
}

func TestStaffReleases(t *testing.T) {
	s := newSite(t, storetest.Relaxed())
	seedReleases(t, s)
	if p := s.browser().form("/staff/releases", "releases", "1", "release_hours", "6"); p.status != http.StatusForbidden {
		t.Fatalf("a visitor changed the settings: %d", p.status)
	}
	const password = "long enough password"
	if err := s.store.CreateAccount(t.Context(), nil, "root", password, true); err != nil {
		t.Fatal(err)
	}
	admin := s.browser()
	admin.form("/staff/login", "name", "root", "password", password)
	if p := admin.form("/staff/releases", "releases", "1", "release_hours", "0"); p.status != http.StatusUnprocessableEntity {
		t.Errorf("zero hours: %d", p.status)
	}
	admin.form("/staff/releases", "releases", "1", "release_hours", "12")
	if got := s.store.Settings(); !got.Releases || got.ReleaseHours != 12 || got.ReleaseCovers || got.MaxFileMB != 1 {
		t.Errorf("release settings: %+v", got)
	}
	admin.form("/staff/settings",
		"pass_credits", "20", "thread_interval", "0", "reply_interval", "0", "max_file_mb", "5", "telegram_max_file_mb", "300", "posting", "1",
		"max_image_side", "2000", "image_quality", "80", "max_video_side", "1280", "thread_tail", "100", "room_hours", "24", "telegram", "off")
	if got := s.store.Settings(); got.MaxFileMB != 5 || !got.Releases || got.ReleaseHours != 12 {
		t.Errorf("the common form lost the release settings: %+v", got)
	}
	if p := admin.get("/staff/releases"); !strings.Contains(p.body, "Alpha") || !strings.Contains(p.body, "Beta") {
		t.Error("the artist list is not complete")
	}

	req, _ := http.NewRequest(http.MethodPost, s.url+"/staff/releases/artists", strings.NewReader(url.Values{"shown": {"11", "12"}, "artist": {"11"}}.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	admin.do(req)
	if p := admin.get("/releases/?year="); !strings.Contains(p.body, "Past song") || strings.Contains(p.body, "Next song") {
		t.Error("only Alpha must stay")
	}
	if p := admin.get("/releases/?artist=12"); p.status != http.StatusNotFound {
		t.Errorf("artist that is off: %d", p.status)
	}
}
