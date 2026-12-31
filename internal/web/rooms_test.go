package web_test

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/rawizhere/pabochan/internal/board"
	"github.com/rawizhere/pabochan/internal/store/storetest"
)

const longVideo = "lllllllllll"

type videos struct{ playlists atomic.Int32 }

func (*videos) Video(_ context.Context, id string) (board.Video, error) {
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
