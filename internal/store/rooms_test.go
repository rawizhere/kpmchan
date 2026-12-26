package store_test

import (
	"errors"
	"fmt"
	"testing"

	"github.com/rawizhere/kpmchan/internal/board"
	"github.com/rawizhere/kpmchan/internal/store"
	"github.com/rawizhere/kpmchan/internal/store/storetest"
)

func openRooms(t *testing.T) (*store.Store, string, int64) {
	t.Helper()
	settings := storetest.Relaxed()
	settings.Rooms = true
	s, dsn := storetest.Open(t, settings)
	rooms, err := s.Rooms(ctx)
	if err != nil || len(rooms) != 1 || !rooms[0].Shared {
		t.Fatalf("no shared room: %+v %v", rooms, err)
	}
	return s, dsn, rooms[0].ID
}

func who(name string) store.RoomActor {
	return store.RoomActor{Actor: []byte(name), Poster: []byte(name)}
}

func add(s *store.Store, room int64, by store.RoomActor, video string, seconds int) error {
	return s.AddVideo(ctx, store.NewPost{
		Board: board.RoomsSlug, ThreadID: room, Actor: by.Actor, Poster: by.Poster, Author: string(by.Actor),
		Video: &board.Video{Video: video, Title: video, Seconds: seconds},
	})
}

func mustAdd(t *testing.T, s *store.Store, room int64, by store.RoomActor, videos ...string) {
	t.Helper()
	for _, v := range videos {
		if err := add(s, room, by, v, 60); err != nil {
			t.Fatalf("add %s: %v", v, err)
		}
	}
}

func newRoom(s *store.Store, by store.RoomActor, n store.NewRoom) (int64, error) {
	return s.CreatePost(ctx, store.NewPost{
		Board: board.RoomsSlug, Subject: "room", Body: "video", Actor: by.Actor, Poster: by.Poster, Tripcode: "!" + string(by.Poster),
		Room: &n, Video: &board.Video{Video: "first", Title: "first", Seconds: 60},
	})
}

func view(t *testing.T, s *store.Store, room int64, by store.RoomActor) board.RoomView {
	t.Helper()
	v, err := s.RoomView(ctx, room, by)
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func TestRoomQueueGoesRound(t *testing.T) {
	s, _, room := openRooms(t)
	a, b := who("alice"), who("bob")
	mustAdd(t, s, room, a, "a1", "a2", "a3", "a4")
	mustAdd(t, s, room, b, "b1")
	if err := add(s, room, a, "a5", 60); err == nil {
		t.Error("a fourth queued video was accepted")
	}
	if err := add(s, room, b, "a2", 60); err == nil {
		t.Error("a repeat was accepted")
	}
	if err := add(s, room, b, "long", board.SharedRoomSeconds+1); err == nil {
		t.Error("a long video was accepted")
	}
	var played []string
	for range 5 {
		v := view(t, s, room, a)
		played = append(played, v.Video)
		if err := s.EndVideo(ctx, v.Room); err != nil {
			t.Fatal(err)
		}
		if err := s.EndVideo(ctx, v.Room); err != nil {
			t.Fatal(err)
		}
	}
	if got := fmt.Sprint(played); got != "[a1 b1 a2 a3 a4]" {
		t.Errorf("played %s", got)
	}
	if v := view(t, s, room, a); v.PlayingID != 0 || v.Queued != 0 {
		t.Errorf("still plays %+v", v.Room)
	}
	if err := add(s, room, b, "a1", 60); err == nil {
		t.Error("a repeat within an hour was accepted")
	}
}

func TestMoveVideoKeepsOtherTurns(t *testing.T) {
	s, _, room := openRooms(t)
	a, b := who("alice"), who("bob")
	mustAdd(t, s, room, who("host"), "playing")
	mustAdd(t, s, room, a, "a1")
	mustAdd(t, s, room, b, "b1", "b2")
	mustAdd(t, s, room, a, "a2")
	q := view(t, s, room, a).Queue
	if err := s.MoveVideo(ctx, room, q[0].ID, b, "down"); !errors.Is(err, board.ErrForbidden) {
		t.Fatalf("moving another person's video: %v", err)
	}
	if err := s.MoveVideo(ctx, room, q[0].ID, a, "down"); err != nil {
		t.Fatal(err)
	}
	moved := view(t, s, room, a).Queue
	if got := fmt.Sprint(moved[0].Video, " ", moved[1].Video, " ", moved[2].Video, " ", moved[3].Video); got != "a2 b1 b2 a1" {
		t.Fatalf("queue after move: %s", got)
	}
	if err := s.MoveVideo(ctx, room, q[0].ID, a, "up"); err != nil {
		t.Fatal(err)
	}
	if got := view(t, s, room, a).Queue[0].Video; got != "a1" {
		t.Fatalf("first video after moving back: %s", got)
	}
}

func TestRoomVotes(t *testing.T) {
	s, _, room := openRooms(t)
	a, b, c := who("alice"), who("bob"), who("carol")
	alone, crowd := board.Audience{Viewers: 1, Watching: true}, board.Audience{Viewers: 3, Watching: true}
	mustAdd(t, s, room, a, "a1", "a2")
	mustAdd(t, s, room, b, "b1")
	v := view(t, s, room, b)
	if v.CanSkip || !view(t, s, room, a).CanSkip {
		t.Error("only the author may skip at once")
	}
	if err := s.UpVideo(ctx, room, v.PlayingID, a); err == nil {
		t.Error("a vote for the own video was accepted")
	}
	if err := s.UpVideo(ctx, room, v.PlayingID, b); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := s.SkipVideo(ctx, room, v.PlayingID, b, crowd); err != nil {
			t.Fatal(err)
		}
	}
	if got := view(t, s, room, b); got.PlayingID != v.PlayingID || got.Ups != 1 || !got.Upped || !got.Voted || got.Skips != 1 {
		t.Errorf("after one voter: %+v", got)
	}
	if err := s.SkipVideo(ctx, room, v.Queue[1].ID, b, alone); !errors.Is(err, board.ErrForbidden) {
		t.Errorf("somebody else's queued video: %v", err)
	}
	if err := s.SkipVideo(ctx, room, v.PlayingID, c, crowd); err != nil {
		t.Fatal(err)
	}
	if got := view(t, s, room, b); got.Video != "b1" || got.Skips != 0 {
		t.Errorf("after two voters: %+v", got)
	}
	if err := s.SkipVideo(ctx, room, v.PlayingID, c, alone); err == nil {
		t.Error("a late vote skipped the next video")
	}
	if err := s.SkipVideo(ctx, room, v.Queue[1].ID, a, alone); err != nil {
		t.Fatal(err)
	}
	if got := view(t, s, room, a); len(got.Queue) != 0 {
		t.Errorf("the own video stays in the queue: %+v", got.Queue)
	}
}

func TestRoomHost(t *testing.T) {
	s, dsn, shared := openRooms(t)
	host, guest := who("alice"), who("bob")
	room, err := newRoom(s, host, store.NewRoom{HostOnly: true, MaxSeconds: 600})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := newRoom(s, host, store.NewRoom{MaxSeconds: 600}); err == nil {
		t.Error("a second room was accepted")
	}
	if err := add(s, room, guest, "g", 60); err == nil {
		t.Error("a guest added a video")
	}
	if err := s.ControlRoom(ctx, room, guest, "pause", 0); !errors.Is(err, board.ErrForbidden) {
		t.Errorf("a guest paused: %v", err)
	}
	if err := s.ControlRoom(ctx, shared, store.RoomActor{}, "pause", 0); !errors.Is(err, board.ErrForbidden) {
		t.Errorf("the shared room has a host: %v", err)
	}
	for _, action := range []string{"pause", "forward", "forward", "back"} {
		if err := s.ControlRoom(ctx, room, host, action, 0); err != nil {
			t.Fatal(err)
		}
	}
	if v := view(t, s, room, host); !v.IsHost || !v.Paused || v.Elapsed < 15 || v.Elapsed > 17 {
		t.Errorf("paused: %+v", v.Room)
	}
	if err := s.ControlRoom(ctx, room, host, "seek", 40); err != nil {
		t.Fatal(err)
	}
	if v := view(t, s, room, host); v.Elapsed < 39 || v.Elapsed > 41 {
		t.Errorf("seek: %+v", v.Room)
	}
	if err := s.ControlRoom(ctx, room, host, "seek", 15); err != nil {
		t.Fatal(err)
	}
	sqlExec(t, dsn, `UPDATE rooms SET paused_at = paused_at - interval '1 minute' WHERE id = $1`, room)
	sqlExec(t, dsn, `UPDATE room_videos SET plays_from = plays_from - interval '1 minute' WHERE room_id = $1`, room)
	if err := s.WakeRoom(ctx, room); err != nil {
		t.Fatal(err)
	}
	if v := view(t, s, room, host); !v.Paused {
		t.Error("a viewer resumed the pause of the host")
	}
	if err := s.ControlRoom(ctx, room, host, "resume", 0); err != nil {
		t.Fatal(err)
	}
	if v := view(t, s, room, host); v.Paused || v.Elapsed < 15 || v.Elapsed > 17 {
		t.Errorf("resumed: %+v", v.Room)
	}
	if err := s.ClaimRoom(ctx, room, "!wrong", guest.Poster); err == nil {
		t.Error("a wrong password took the room")
	}
	if err := s.ClaimRoom(ctx, room, "!alice", guest.Poster); err != nil {
		t.Fatal(err)
	}
	if !view(t, s, room, guest).IsHost || view(t, s, room, host).IsHost {
		t.Error("the room did not move to the new browser")
	}
	if err := s.ClaimRoom(ctx, shared, "", guest.Poster); err == nil {
		t.Error("a room without a tripcode was taken")
	}
}

func TestUnusedRoomIsDeleted(t *testing.T) {
	s, dsn, room := openRooms(t)
	mustAdd(t, s, room, who("alice"), "a1", "a2")
	if err := s.RestRoom(ctx, room); err != nil {
		t.Fatal(err)
	}
	if err := s.EndVideo(ctx, view(t, s, room, who("x")).Room); err != nil {
		t.Fatal(err)
	}
	if v := view(t, s, room, who("x")); v.Video != "a2" || !v.Paused || !v.Idle {
		t.Errorf("a resting room plays: %+v", v.Room)
	}
	mine, err := newRoom(s, who("bob"), store.NewRoom{MaxSeconds: 600})
	if err != nil {
		t.Fatal(err)
	}
	sqlExec(t, dsn, `UPDATE rooms SET active_at = now() - interval '3 hours'`)
	expire := func() {
		t.Helper()
		if err := s.Expire(ctx); err != nil {
			t.Fatal(err)
		}
	}
	expire()
	if rooms, _ := s.Rooms(ctx); len(rooms) != 2 {
		t.Errorf("a room with fresh messages closed: %+v", rooms)
	}
	sqlExec(t, dsn, `UPDATE threads SET bumped_at = now() - interval '3 hours'`)
	expire()
	if rooms, _ := s.Rooms(ctx); len(rooms) != 2 {
		t.Errorf("a room closed before its time: %+v", rooms)
	}
	settings := s.Settings()
	settings.RoomHours = 2
	if err := s.SaveSettings(ctx, storetest.Admin, settings); err != nil {
		t.Fatal(err)
	}
	expire()
	rooms, err := s.Rooms(ctx)
	if err != nil || len(rooms) != 1 || rooms[0].ID == mine {
		t.Errorf("after its time without viewers: %+v %v", rooms, err)
	}
	sqlExec(t, dsn, `UPDATE room_videos SET plays_from = now() - interval '2 days' WHERE state = 'played'`)
	expire()
	if _, err := s.Post(ctx, mine); !errors.Is(err, board.ErrNotFound) {
		t.Errorf("the closed room is still there: %v", err)
	}
	if v := view(t, s, room, who("x")); v.Video != "a2" {
		t.Errorf("the playing video is gone: %+v", v.Room)
	}
	sqlExec(t, dsn, `DO $$ BEGIN IF (SELECT count(*) FROM room_videos WHERE tripcode = '') <> 1 THEN RAISE 'old videos stay'; END IF; END $$`)
}

func TestQueueDoesNotPostToChat(t *testing.T) {
	s, _, room := openRooms(t)
	a := who("alice")
	mustAdd(t, s, room, a, "a1", "a2")
	if posts := thread(t, s, room).Posts; len(posts) != 1 {
		t.Fatalf("expected only the opening post, got %d posts", len(posts))
	}
	v := view(t, s, room, a)
	if v.Gone || v.Video != "a1" || v.Queued != 1 || len(v.Queue) != 1 || !v.Queue[0].Mine {
		t.Fatalf("unexpected queue: %+v", v)
	}
}

func TestDeletedLegacyPostTakesVideoOut(t *testing.T) {
	s, dsn, room := openRooms(t)
	a := who("alice")
	id, err := s.CreatePost(ctx, store.NewPost{
		Board: board.RoomsSlug, ThreadID: room, Body: "video", Actor: a.Actor, Poster: a.Poster,
	})
	if err != nil {
		t.Fatal(err)
	}
	mustAdd(t, s, room, a, "legacy", "next")
	sqlExec(t, dsn, `UPDATE room_videos SET post_id = $1, requires_post = true WHERE video = 'legacy'`, id)
	if _, err := s.DeleteOwn(ctx, id, a.Poster); err != nil {
		t.Fatal(err)
	}
	v := view(t, s, room, a)
	if !v.Gone || v.Queued != 1 {
		t.Fatalf("unexpected queue after deletion: %+v", v)
	}
	if err := s.EndVideo(ctx, v.Room); err != nil {
		t.Fatal(err)
	}
	if v := view(t, s, room, a); v.Gone || v.Video != "next" {
		t.Fatalf("next video did not start: %+v", v)
	}
}

func TestRoomsStayApart(t *testing.T) {
	s, _, room := openRooms(t)
	mustAdd(t, s, room, who("alice"), "a1")
	for _, b := range s.Boards() {
		if b.Slug == board.RoomsSlug {
			t.Error("the board list shows the rooms")
		}
	}
	threads, err := s.Catalog(ctx, board.All, 50)
	if err != nil || len(threads) != 0 {
		t.Errorf("the common feed shows a room: %+v %v", threads, err)
	}
	if _, err := s.NewLinkCode(ctx, storetest.Admin, board.RoomsSlug, nil); err == nil {
		t.Error("a room was linked to Telegram")
	}
	settings := s.Settings()
	settings.Rooms = false
	if err := s.SaveSettings(ctx, storetest.Admin, settings); err != nil {
		t.Fatal(err)
	}
	settings.Rooms = true
	if err := s.SaveSettings(ctx, storetest.Admin, settings); err != nil {
		t.Fatal(err)
	}
	rooms, err := s.Rooms(ctx)
	if err != nil || len(rooms) != 1 || rooms[0].ID != room || rooms[0].Video != "a1" {
		t.Errorf("after off and on: %+v %v", rooms, err)
	}
}
