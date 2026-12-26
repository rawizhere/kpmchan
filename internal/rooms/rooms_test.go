package rooms

import (
	"testing"
	"time"

	"github.com/rawizhere/kpmchan/internal/board"
	"github.com/rawizhere/kpmchan/internal/live"
	"github.com/rawizhere/kpmchan/internal/store"
	"github.com/rawizhere/kpmchan/internal/store/storetest"
)

func TestTickMovesTheRoom(t *testing.T) {
	settings := storetest.Relaxed()
	settings.Rooms = true
	db := storetest.New(t, settings)
	hub := live.NewHub(func(board.Post, string) string { return "" })
	s := New(db, hub, nil)
	now := time.Now()
	tick := func(after time.Duration) board.Room {
		t.Helper()
		now = now.Add(after)
		if err := s.Tick(t.Context(), now); err != nil {
			t.Fatal(err)
		}
		rooms, err := db.Rooms(t.Context())
		if err != nil || len(rooms) != 1 {
			t.Fatalf("%+v %v", rooms, err)
		}
		return rooms[0]
	}
	id := tick(0).ID
	for _, video := range []string{"a1", "a2"} {
		_, err := db.CreatePost(t.Context(), store.NewPost{
			Board: board.RoomsSlug, ThreadID: id, Body: video, Actor: []byte("a"), Poster: []byte("a"),
			Video: &board.Video{Video: video, Title: video, Seconds: 1},
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	events, stop := hub.Subscribe(id, "a", "ru")
	_, stopSecondTab := hub.Subscribe(id, "a", "ru")
	if r := tick(time.Second); r.Video != "a1" || r.Paused {
		t.Errorf("at first: %+v", r)
	}
	if e := <-events; e.Name != "viewers" || e.Data != "1" {
		t.Errorf("no viewer count: %+v", e)
	}
	if e := <-events; e.Name != "room" {
		t.Errorf("no news about the video: %+v", e)
	}
	time.Sleep(2100 * time.Millisecond)
	if r := tick(time.Second); r.Video != "a2" {
		t.Errorf("the ended video stays: %+v", r)
	}
	if all := s.All(); len(all) != 1 || all[0].Viewers != 1 {
		t.Errorf("the list: %+v", all)
	}
	stop()
	stopSecondTab()
	tick(time.Second)
	if r := tick(grace); !r.Paused || !r.Idle {
		t.Errorf("plays for nobody: %+v", r)
	}
	_, stop = hub.Subscribe(id, "a", "ru")
	defer stop()
	if r := tick(time.Second); r.Paused || r.Idle {
		t.Errorf("does not wake: %+v", r)
	}
}
