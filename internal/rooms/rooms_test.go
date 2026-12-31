package rooms

import (
	"slices"
	"strconv"
	"testing"
	"time"

	"github.com/rawizhere/pabochan/internal/board"
	"github.com/rawizhere/pabochan/internal/live"
	"github.com/rawizhere/pabochan/internal/store"
	"github.com/rawizhere/pabochan/internal/store/storetest"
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
		err := db.AddVideo(t.Context(), store.NewPost{
			Board: board.RoomsSlug, ThreadID: id, Actor: []byte("a"), Poster: []byte("a"),
			Video: &board.Video{Video: video, Title: video, Seconds: 1},
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	events, stop := hub.Subscribe(id, "a", "ru")
	_, stopSecondTab := hub.Subscribe(id, "a", "ru")
	_, stopSecondVisitor := hub.Subscribe(id, "b", "ru")
	if r := tick(time.Second); r.Video != "a1" || r.Paused {
		t.Errorf("at first: %+v", r)
	}
	if e := <-events; e.Name != "viewers" || e.Data != "2" {
		t.Errorf("no viewer count: %+v", e)
	}
	if e := <-events; e.Name != "active-rooms" || e.Data != "2" {
		t.Errorf("no active room count: %+v", e)
	}
	if e := <-events; e.Name != "room" {
		t.Errorf("no news about the video: %+v", e)
	}
	time.Sleep(2100 * time.Millisecond)
	if r := tick(time.Second); r.Video != "a2" {
		t.Errorf("the ended video stays: %+v", r)
	}
	if all := s.All(); len(all) != 1 || all[0].Viewers != 2 {
		t.Errorf("the list: %+v", all)
	}
	stop()
	stopSecondTab()
	stopSecondVisitor()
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

func TestCommandsTellTheViewers(t *testing.T) {
	settings := storetest.Relaxed()
	settings.Rooms = true
	db := storetest.New(t, settings)
	hub := live.NewHub(func(board.Post, string) string { return "" })
	s := New(db, hub, nil)
	host := store.RoomActor{Actor: []byte("host"), Poster: []byte("host")}
	video := func(id string) *board.Video { return &board.Video{Video: id, Title: id, Seconds: 600} }
	id, err := db.CreatePost(t.Context(), store.NewPost{
		Board: board.RoomsSlug, Subject: "s", Body: "b", Actor: host.Actor, Poster: host.Poster,
		Video: video("a1"), Room: &store.NewRoom{MaxSeconds: 600},
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"a2", "a3"} {
		err := db.AddVideo(t.Context(), store.NewPost{
			Board: board.RoomsSlug, ThreadID: id, Actor: host.Actor, Poster: host.Poster, Video: video(name),
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	events, stop := hub.Subscribe(id, "host", "ru")
	defer stop()
	now := time.Now()
	news := func() (names []string) {
		t.Helper()
		now = now.Add(time.Second)
		if err := s.Tick(t.Context(), now); err != nil {
			t.Fatal(err)
		}
		for len(events) > 0 {
			names = append(names, (<-events).Name)
		}
		return names
	}
	news()
	news()
	if names := news(); len(names) != 0 {
		t.Fatalf("news without a change: %v", names)
	}
	view, err := s.View(t.Context(), id, host, 0)
	if err != nil || len(view.Queue) != 2 {
		t.Fatalf("%+v %v", view, err)
	}
	for name, command := range map[string]func() error{
		"move":   func() error { return s.Move(t.Context(), id, view.Queue[1].ID, host, "up", false) },
		"update": func() error { return s.Update(t.Context(), id, host, "new", store.NewRoom{MaxSeconds: 3600}) },
	} {
		if err := command(); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if names := news(); !slices.Equal(names, []string{"room"}) {
			t.Errorf("%s: %v", name, names)
		}
	}
}

func BenchmarkRoom(b *testing.B) {
	settings := storetest.Relaxed()
	settings.Rooms = true
	db := storetest.New(b, settings)
	hub := live.NewHub(nil)
	defer hub.Close()
	s := New(db, hub, nil)
	ctx := b.Context()
	host := store.RoomActor{Actor: []byte("host"), Poster: []byte("host")}
	n := store.NewPost{Board: board.RoomsSlug, Subject: "test", Body: "test", Actor: host.Actor, Poster: host.Poster, Room: &store.NewRoom{MaxSeconds: 600}, Video: &board.Video{Video: "a1", Title: "a1", Seconds: 600}}
	id, err := db.CreatePost(ctx, n)
	if err != nil {
		b.Fatal(err)
	}
	for _, name := range []string{"a2", "a3"} {
		if err := db.AddVideo(ctx, store.NewPost{Board: board.RoomsSlug, ThreadID: id, Actor: host.Actor, Poster: host.Poster, Video: &board.Video{Video: name, Title: name, Seconds: 600}}); err != nil {
			b.Fatal(err)
		}
	}
	readers := make([]<-chan live.Event, 500)
	for i := range readers {
		readers[i], _ = hub.Subscribe(id, strconv.Itoa(i), "ru")
	}
	tick := func() {
		if err := s.Tick(ctx, time.Now()); err != nil {
			b.Fatal(err)
		}
	}
	tick()
	tick()
	for _, r := range readers {
		for len(r) > 0 {
			<-r
		}
	}
	view, err := s.View(ctx, id, host, 0)
	if err != nil || len(view.Queue) != 2 || view.Viewers != len(readers) {
		b.Fatal(view, err)
	}
	b.Run("Tick500", func(b *testing.B) {
		for b.Loop() {
			tick()
		}
	})
	b.Run("View500", func(b *testing.B) {
		for b.Loop() {
			if _, err := s.View(ctx, id, host, 0); err != nil {
				b.Fatal(err)
			}
		}
	})
	dir := "up"
	b.Run("MoveAndNotify500", func(b *testing.B) {
		for b.Loop() {
			if err := s.Move(ctx, id, view.Queue[1].ID, host, dir, false); err != nil {
				b.Fatal(err)
			}
			if dir == "up" {
				dir = "down"
			} else {
				dir = "up"
			}
			tick()
			for _, r := range readers {
				if len(r) != 1 || (<-r).Name != "room" {
					b.Fatal("missing room update")
				}
			}
		}
	})
}
