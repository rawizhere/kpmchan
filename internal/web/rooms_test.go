package web_test

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/rawizhere/kpmchan/internal/board"
	"github.com/rawizhere/kpmchan/internal/store/storetest"
)

type videos struct{}

func (videos) Video(_ context.Context, id string) (board.Video, error) {
	return board.Video{Video: id, Title: "Video " + id, Seconds: 200}, nil
}

func (videos) Search(_ context.Context, query string) ([]board.Video, error) {
	return []board.Video{{Video: "aaaaaaaaaaa", Title: "Found " + query}}, nil
}

func roomSite(t *testing.T) site {
	settings := storetest.Relaxed()
	settings.Rooms = true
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

func TestRoomPasswordCannotBeGuessed(t *testing.T) {
	s := roomSite(t)
	status, a := s.browser().post("/rooms/", nil, "subject", "s", "link", "https://youtu.be/aaaaaaaaaaa", "max_seconds", "600", "name", "Mina#secret")
	if status != http.StatusCreated {
		t.Fatalf("open a room: %d %+v", status, a)
	}
	claim := fmt.Sprintf("/rooms/%d/claim", a.ID)
	thief := s.browser()
	for range 10 {
		thief.form(claim, "password", "wrong")
	}
	if p := thief.form(claim, "password", "secret"); p.status != http.StatusTooManyRequests {
		t.Errorf("guessing is not limited: %d", p.status)
	}
}
