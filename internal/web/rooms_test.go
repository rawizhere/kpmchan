package web_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/rawizhere/pabochan/internal/awards"
	"github.com/rawizhere/pabochan/internal/board"
	"github.com/rawizhere/pabochan/internal/kpopmaxxing"
	"github.com/rawizhere/pabochan/internal/store"
	"github.com/rawizhere/pabochan/internal/store/storetest"
	"github.com/rawizhere/pabochan/internal/web/view"
)

const longVideo = "lllllllllll"

type videos struct{ singles, playlists atomic.Int32 }

func (v *videos) Video(_ context.Context, id string) (board.Video, error) {
	v.singles.Add(1)
	if id == longVideo {
		return board.Video{Video: id, Title: "Long", Seconds: 601}, nil
	}
	return board.Video{Video: id, Title: "Video " + id, Seconds: 200}, nil
}

func (*videos) Search(_ context.Context, query string) ([]board.Video, error) {
	return []board.Video{{Video: "aaaaaaaaaaa", Title: "Found " + query, Channel: "KPopTV", Seconds: 195}}, nil
}

func (v *videos) Playlist(_ context.Context, _ string) ([]board.Video, error) {
	v.playlists.Add(1)
	return []board.Video{
		{Video: "pppppppppp1", Title: "Playlist 1", Seconds: 180},
		{Video: "pppppppppp2", Title: "Playlist 2", Seconds: 210},
		{Video: "pppppppppp3", Title: "Playlist 3", Seconds: 150},
		{Video: "pppppppppp4", Title: "Playlist 4", Seconds: 240},
	}, nil
}

func roomSite(t *testing.T) site {
	settings := storetest.Relaxed()
	settings.Rooms = true
	settings.RoomPlaylists = true
	return newSite(t, settings)
}

func TestRoomsAreHiddenUntilTurnedOn(t *testing.T) {
	b := newSite(t, storetest.Relaxed()).browser()
	for _, path := range []string{"/rooms/", "/rooms/search?q=kpop", "/rooms/1", "/rooms/1/panel", "/rooms/catalog", "/posts/player/youtube/aaaaaaaaaaa/cover"} {
		if p := b.get(path); p.status != http.StatusNotFound {
			t.Errorf("%s: %d", path, p.status)
		}
	}
	if status, _ := b.post("/rooms/", nil, "subject", "s", "link", "https://youtu.be/aaaaaaaaaaa", "max_seconds", "600"); status != http.StatusNotFound {
		t.Errorf("open a room: %d", status)
	}
	if strings.Contains(b.get("/").body, "/rooms/") {
		t.Error("the home page links to the rooms")
	}
}

func TestRoomsAreListedWithBoards(t *testing.T) {
	b := roomSite(t).browser()
	for path, want := range map[string]string{
		"/":       `<b class="slug">/rooms/</b>`,
		"/rooms/": `aria-label="/rooms/ `,
	} {
		if !strings.Contains(b.get(path).body, want) {
			t.Errorf("%s has no %s", path, want)
		}
	}
}

func TestRoomPlaylistHostOnlyEndpoint(t *testing.T) {
	s := roomSite(t)
	host, guest := s.browser(), s.browser()
	status, a := host.post("/rooms/", nil, "subject", "s", "link", "https://youtu.be/aaaaaaaaaaa", "max_seconds", "600")
	if status != http.StatusCreated {
		t.Fatalf("open a room: %d %+v", status, a)
	}
	endpoint := fmt.Sprintf("/rooms/%d/videos", a.ID)
	pl := "https://www.youtube.com/playlist?list=PL1234567890abcdef"
	if status, _ := guest.post(endpoint, nil, "link", pl); status != http.StatusUnprocessableEntity {
		t.Errorf("guest playlist status: %d", status)
	}
	if got := s.youtube.playlists.Load(); got != 0 {
		t.Fatal("guest reached YouTube", got)
	}
	if status, answer := host.post(endpoint, nil, "link", pl); status != http.StatusCreated || answer.Notice != "Добавлено видео: 4 из 4." {
		t.Fatal(status, answer)
	}
	if p := host.form(fmt.Sprintf("/rooms/%d/queue/clear", a.ID)); p.status != http.StatusOK {
		t.Fatalf("host clear queue: %d", p.status)
	}
	if status, _ := host.post(endpoint, nil, "link", "https://youtu.be/ccccccccccc?list=PL1234567890abcdef", "playlist", "1"); status != http.StatusCreated {
		t.Fatalf("host youtu.be playlist status: %d", status)
	}
	if status, answer := guest.post("/rooms/", nil, "subject", "playlist", "link", pl, "max_seconds", "600"); status != http.StatusCreated || answer.ID == 0 {
		t.Fatal(status, answer)
	}
	settings := s.store.Settings()
	settings.RoomPlaylists = false
	if err := s.store.SaveSettings(t.Context(), storetest.Admin, settings); err != nil {
		t.Fatal(err)
	}
	if status, _ := host.post(endpoint, nil, "link", pl); status != http.StatusUnprocessableEntity {
		t.Errorf("disabled playlist status: %d", status)
	}
}

func TestRefusedVideosNeverReachYouTube(t *testing.T) {
	s := roomSite(t)
	ctx := t.Context()
	host, guest := s.browser(), s.browser()
	link := func(id string) string { return "https://youtu.be/" + id }
	open := func(options ...string) int64 {
		t.Helper()
		status, a := host.post("/rooms/", nil, append([]string{"subject", "s", "link", link("aaaaaaaaaaa"), "max_seconds", "600"}, options...)...)
		if status != http.StatusCreated {
			t.Fatal(status, a)
		}
		return a.ID
	}
	ordinary, hostOnly, noRepeats := open(), open("host_only", "1"), open("repeat_seconds", strconv.Itoa(board.RoomRepeats[len(board.RoomRepeats)-1]))
	locked, archived, full := open(), open(), open()
	if err := s.store.SetThreadFlags(ctx, storetest.Admin, locked, false, true); err != nil {
		t.Fatal(err)
	}
	if p := host.form(fmt.Sprintf("/rooms/%d/archive", archived)); p.status != http.StatusOK {
		t.Fatal(p.status)
	}
	for _, id := range []string{"bbbbbbbbbbb", "ccccccccccc", "ddddddddddd"} {
		if status, a := guest.post(fmt.Sprintf("/rooms/%d/videos", full), nil, "link", link(id)); status != http.StatusCreated {
			t.Fatal(status, a)
		}
	}
	setPosting := func(open bool) {
		t.Helper()
		settings := s.store.Settings()
		settings.Posting = open
		if err := s.store.SaveSettings(ctx, storetest.Admin, settings); err != nil {
			t.Fatal(err)
		}
	}
	for _, c := range []struct {
		name  string
		room  int64
		link  string
		error string
		setUp func()
	}{
		{"playlist of a guest", ordinary, "https://www.youtube.com/playlist?list=PL1234567890abcdef", "Only the room host can load playlists.", nil},
		{"host only", hostOnly, link("eeeeeeeeeee"), "Only the host adds videos in this room.", nil},
		{"repeat", noRepeats, link("aaaaaaaaaaa"), "This video is already in the queue or played recently. The host limits repeats in this room.", nil},
		{"locked", locked, link("eeeeeeeeeee"), "This thread is locked.", nil},
		{"archived", archived, link("eeeeeeeeeee"), "This thread is archived. You cannot reply.", nil},
		{"full queue", full, link("eeeeeeeeeee"), "You have reached the queue limit. Wait until one of your videos starts.", nil},
		{"posting closed", ordinary, link("eeeeeeeeeee"), "Posting is temporarily closed.", func() { setPosting(false) }},
	} {
		if c.setUp != nil {
			c.setUp()
		}
		before := s.youtube.singles.Load() + s.youtube.playlists.Load()
		status, a := guest.post(fmt.Sprintf("/rooms/%d/videos", c.room), nil, "link", c.link)
		if want := view.Translate("ru", c.error); status != http.StatusUnprocessableEntity || a.Error != want {
			t.Errorf("%s: %d %q, want %q", c.name, status, a.Error, want)
		}
		if after := s.youtube.singles.Load() + s.youtube.playlists.Load(); after != before {
			t.Errorf("%s: reached YouTube %d times", c.name, after-before)
		}
	}
	setPosting(true)
	if status, a := guest.post(fmt.Sprintf("/rooms/%d/videos", ordinary), nil, "link", link("eeeeeeeeeee")); status != http.StatusCreated {
		t.Fatal(status, a)
	}
}

func TestWinningVideosGoToARoom(t *testing.T) {
	settings := storetest.Relaxed()
	settings.Rooms, settings.Kpopmaxxing = true, true
	s := newSite(t, settings)
	ctx := t.Context()
	if _, err := s.store.UpsertKpopMV(ctx, store.KpopMV{Day: time.Now().UTC(), Artist: "Artist", Kind: "mv", Title: "Song", YouTube: "https://youtu.be/wwwwwwwwwww"}); err != nil {
		t.Fatal(err)
	}
	if err := s.kpop.Reload(ctx); err != nil {
		t.Fatal(err)
	}
	schema, err := json.Marshal(kpopmaxxing.Build2026Schema())
	if err != nil {
		t.Fatal(err)
	}
	id, err := s.store.CreateSeason(ctx, store.KpopSeason{Title: json.RawMessage(`{"en":"Test"}`), Slug: "test", Status: "closed", Schema: schema})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.store.CreateBallot(ctx, store.KpopBallot{
		SeasonID: id, PublicID: "one", EditSecretHash: []byte("one"),
		State: json.RawMessage(`{"texts":{"avatar-cap":"nick","mvs-1-artist":"Artist","mvs-1-name":"Song"}}`),
	}, func(store.KpopSeason) error { return nil }); err != nil {
		t.Fatal(err)
	}
	se, err := s.store.SeasonByID(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := awards.Save(ctx, s.store, s.kpop, se, true); err != nil {
		t.Fatal(err)
	}

	b := s.browser()
	status, room := b.post("/rooms/", nil, "subject", "s", "link", "https://youtu.be/aaaaaaaaaaa", "max_seconds", "600")
	if status != http.StatusCreated {
		t.Fatalf("open a room: %d %+v", status, room)
	}
	if p := b.get("/kpopmaxxing/test"); !strings.Contains(p.body, `action="/kpopmaxxing/test/queue-mvs"`) {
		t.Fatal("no form to queue the videos", p.status)
	}
	if p := b.form("/kpopmaxxing/test/queue-mvs", "room", strconv.FormatInt(room.ID, 10)); p.status != http.StatusOK {
		t.Fatalf("queue the videos: %d", p.status)
	}
	queue, err := s.store.RoomVideos(ctx, room.ID)
	if err != nil || !slices.ContainsFunc(queue, func(v board.Video) bool { return v.Video == "wwwwwwwwwww" }) {
		t.Fatalf("queue %+v, %v", queue, err)
	}
}
