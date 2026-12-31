package store_test

import (
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/rawizhere/pabochan/internal/board"
	"github.com/rawizhere/pabochan/internal/store"
	"github.com/rawizhere/pabochan/internal/store/storetest"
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
	v, err := s.RoomView(ctx, room, by, 0)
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
}

func TestMoveVideoKeepsOtherTurns(t *testing.T) {
	s, _, room := openRooms(t)
	a, b := who("alice"), who("bob")
	mustAdd(t, s, room, who("host"), "playing")
	mustAdd(t, s, room, a, "a1")
	mustAdd(t, s, room, b, "b1", "b2")
	mustAdd(t, s, room, a, "a2")
	q := view(t, s, room, a).Queue
	if err := s.MoveVideo(ctx, room, q[0].ID, b, "down", false); !errors.Is(err, board.ErrForbidden) {
		t.Fatalf("moving another person's video: %v", err)
	}
	if err := s.MoveVideo(ctx, room, q[0].ID, a, "down", false); err != nil {
		t.Fatal(err)
	}
	moved := view(t, s, room, a).Queue
	if got := fmt.Sprint(moved[0].Video, " ", moved[1].Video, " ", moved[2].Video, " ", moved[3].Video); got != "a2 b1 b2 a1" {
		t.Fatalf("queue after move: %s", got)
	}
	if err := s.MoveVideo(ctx, room, q[0].ID, a, "up", false); err != nil {
		t.Fatal(err)
	}
	if got := view(t, s, room, a).Queue[0].Video; got != "a1" {
		t.Fatalf("first video after moving back: %s", got)
	}
}

func TestHostOrdersWholeQueue(t *testing.T) {
	s, _, _ := openRooms(t)
	host, a, b := who("host"), who("alice"), who("bob")
	room, err := newRoom(s, host, store.NewRoom{MaxSeconds: 600})
	if err != nil {
		t.Fatal(err)
	}
	mustAdd(t, s, room, a, "a1", "a2")
	mustAdd(t, s, room, b, "b1", "b2")
	for _, step := range []struct {
		video, dir string
		by         store.RoomActor
		want       string
	}{
		{"a1", "bottom", host, "[a2 b1 b2 a1]"},
		{"a1", "top", host, "[a1 b1 a2 b2]"},
		{"b2", "top", host, "[b2 a1 b1 a2]"},
		{"b1", "up", host, "[b2 b1 a1 a2]"},
		{"b2", "bottom", host, "[b1 a1 a2 b2]"},
		{"a2", "top", a, "[b1 a2 a1 b2]"},
		{"b2", "up", host, "[b1 a2 b2 a1]"},
		{"b1", "down", host, "[a2 b1 b2 a1]"},
		{"b1", "bottom", b, "[a2 b2 b1 a1]"},
	} {
		queue := view(t, s, room, step.by).Queue
		i := slices.IndexFunc(queue, func(v board.QueuedVideo) bool { return v.Video == step.video })
		if err := s.MoveVideo(ctx, room, queue[i].ID, step.by, step.dir, false); err != nil {
			t.Fatal(err)
		}
		var got []string
		for _, v := range view(t, s, room, host).Queue {
			got = append(got, v.Video)
		}
		if fmt.Sprint(got) != step.want {
			t.Fatalf("%s %s: %v, want %s", step.video, step.dir, got, step.want)
		}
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
	if err := s.UpdateRoom(ctx, room, guest, "x", store.NewRoom{MaxSeconds: 600}); !errors.Is(err, board.ErrForbidden) {
		t.Errorf("a guest changed the room: %v", err)
	}
	if err := s.UpdateRoom(ctx, room, host, "новое имя", store.NewRoom{MaxSeconds: 600, HostOnly: true}); err != nil {
		t.Fatal(err)
	}
	if v := view(t, s, room, host); v.Name != "новое имя" || v.MaxSeconds != 600 || !v.HostOnly {
		t.Errorf("settings: %+v", v.Room)
	}
	if err := s.ArchiveRoom(ctx, room, guest); !errors.Is(err, board.ErrForbidden) {
		t.Errorf("a guest archived the room: %v", err)
	}
	if err := s.ArchiveRoom(ctx, room, host); err != nil {
		t.Fatal(err)
	}
	if err := add(s, room, host, "late", 60); err == nil {
		t.Error("an archived room takes videos")
	}
	sqlExec(t, dsn, `UPDATE threads SET archived_at = now() - interval '30 days', bumped_at = now() - interval '30 days' WHERE id = $1`, room)
	sqlExec(t, dsn, `UPDATE rooms SET active_at = now() - interval '30 days' WHERE id = $1`, room)
	if err := s.Expire(ctx); err != nil {
		t.Fatal(err)
	}
	if rooms, err := s.ArchivedRooms(ctx); err != nil || len(rooms) != 1 || rooms[0].ID != room {
		t.Errorf("the archive: %+v %v", rooms, err)
	}
	if _, err := newRoom(s, host, store.NewRoom{MaxSeconds: 300}); err != nil {
		t.Errorf("the host cannot open another room: %v", err)
	}
}

func TestRoomPlaylistHostOnly(t *testing.T) {
	s, _, shared := openRooms(t)
	host, guest := who("alice"), who("bob")
	room, err := newRoom(s, host, store.NewRoom{MaxSeconds: 300, RepeatSeconds: 3600})
	if err != nil {
		t.Fatal(err)
	}
	batch := []board.Video{
		{Video: "p1", Title: "Track 1", Seconds: 180},
		{Video: "p2", Title: "Too long", Seconds: 400},
		{Video: "p3", Title: "Track 3", Seconds: 200},
		{Video: "p1", Title: "Duplicate", Seconds: 180},
		{Video: "p4", Title: "Track 4", Seconds: 120},
		{Video: "p5", Title: "Track 5", Seconds: 120},
	}
	if _, err := s.AddPlaylist(ctx, store.NewPost{Board: board.RoomsSlug, ThreadID: room, Actor: guest.Actor, Poster: guest.Poster}, batch); err == nil {
		t.Error("guest was allowed to load a playlist")
	}
	if _, err := s.AddPlaylist(ctx, store.NewPost{Board: board.RoomsSlug, ThreadID: shared, Actor: host.Actor, Poster: host.Poster}, batch); err == nil {
		t.Error("playlist was allowed in shared room")
	}
	added, err := s.AddPlaylist(ctx, store.NewPost{Board: board.RoomsSlug, ThreadID: room, Actor: host.Actor, Poster: host.Poster}, batch)
	if err != nil {
		t.Fatalf("host playlist: %v", err)
	}
	if added != 4 {
		t.Fatalf("added %d, want 4", added)
	}
	q := view(t, s, room, host).Queue
	if len(q) != 4 || q[0].Video != "p1" || q[1].Video != "p3" || q[2].Video != "p4" || q[3].Video != "p5" {
		t.Fatalf("unexpected queue: %+v", q)
	}
	if _, err := s.AddPlaylist(ctx, store.NewPost{Board: board.RoomsSlug, ThreadID: room, Actor: host.Actor, Poster: host.Poster}, batch); err == nil {
		t.Error("re-adding same playlist succeeded with 0 new videos")
	}
	mustAdd(t, s, room, host, "single1")
	if v := view(t, s, room, host); v.Queued != 5 || v.OwnQueued != 5 {
		t.Fatalf("after single add: queued=%d own=%d", v.Queued, v.OwnQueued)
	}
	if err := s.ClearQueue(ctx, room, guest); !errors.Is(err, board.ErrForbidden) {
		t.Errorf("guest clear queue: %v", err)
	}
	if err := s.ClearQueue(ctx, room, host); err != nil {
		t.Fatalf("host clear queue: %v", err)
	}
	if v := view(t, s, room, host); v.Queued != 0 || v.OwnQueued != 0 {
		t.Fatalf("after clear: queued=%d own=%d", v.Queued, v.OwnQueued)
	}
}

func TestShuffleKeepsTurnsAndOtherVideos(t *testing.T) {
	s, _, _ := openRooms(t)
	host, guest := who("alice"), who("bob")
	room, err := newRoom(s, host, store.NewRoom{MaxSeconds: 600})
	if err != nil {
		t.Fatal(err)
	}
	mustAdd(t, s, room, host, "a1", "a2", "a3", "a4", "a5", "a6")
	mustAdd(t, s, room, guest, "b1", "b2", "b3")
	queue := func() (all, hosts, guests []string) {
		for _, q := range view(t, s, room, host).Queue {
			all = append(all, q.Video)
			if q.Mine {
				hosts = append(hosts, q.Video)
			} else {
				guests = append(guests, q.Video)
			}
		}
		return all, hosts, guests
	}
	q := view(t, s, room, host).Queue
	if err := s.MoveVideo(ctx, room, q[len(q)-1].ID, host, "top", false); err != nil {
		t.Fatal(err)
	}
	before, hosts, guests := queue()
	changed := false
	for range 20 {
		if err := s.ShuffleOwnVideos(ctx, room, host); err != nil {
			t.Fatal(err)
		}
		after, nowHosts, nowGuests := queue()
		if !slices.Equal(nowGuests, guests) {
			t.Fatalf("the guest's order changed: %v, want %v", nowGuests, guests)
		}
		for i := range before {
			if before[i][0] != after[i][0] {
				t.Fatalf("turns changed: %v, want the owners of %v", after, before)
			}
		}
		changed = changed || !slices.Equal(nowHosts, hosts)
		slices.Sort(nowHosts)
		if !slices.Equal(nowHosts, slices.Sorted(slices.Values(hosts))) {
			t.Fatalf("videos lost or repeated: %v", nowHosts)
		}
	}
	if !changed {
		t.Error("the order never changed")
	}
	if v := view(t, s, room, host); v.Video != "first" {
		t.Errorf("the playing video changed to %s", v.Video)
	}
	_, hosts, _ = queue()
	if err := s.ShuffleOwnVideos(ctx, room, guest); err != nil {
		t.Fatal(err)
	}
	if _, after, _ := queue(); !slices.Equal(after, hosts) {
		t.Errorf("a guest changed the host's order: %v, want %v", after, hosts)
	}
}

func TestShuffleKeepsTurnsOfOnePersonOnTwoAddresses(t *testing.T) {
	s, _, _ := openRooms(t)
	host := who("alice")
	home := store.RoomActor{Actor: []byte("home"), Poster: host.Poster}
	phone := store.RoomActor{Actor: []byte("phone"), Poster: host.Poster}
	room, err := newRoom(s, host, store.NewRoom{MaxSeconds: 600})
	if err != nil {
		t.Fatal(err)
	}
	mustAdd(t, s, room, home, "h1", "h2", "h3")
	mustAdd(t, s, room, phone, "p1", "p2", "p3")
	addresses := func() (all string) {
		for _, q := range view(t, s, room, home).Queue {
			all += q.Video[:1]
		}
		return all
	}
	want := addresses()
	for range 20 {
		if err := s.ShuffleOwnVideos(ctx, room, home); err != nil {
			t.Fatal(err)
		}
		if got := addresses(); got != want {
			t.Fatalf("turns changed: %s, want %s", got, want)
		}
	}
}

func TestPlaylistStopsAtTheLimit(t *testing.T) {
	s, _, _ := openRooms(t)
	host := who("alice")
	room, err := newRoom(s, host, store.NewRoom{MaxSeconds: 600})
	if err != nil {
		t.Fatal(err)
	}
	videos := make([]board.Video, 1001)
	for i := range videos {
		videos[i] = board.Video{Video: fmt.Sprint("p", i), Title: "p", Seconds: 60}
	}
	added, err := s.AddPlaylist(ctx, store.NewPost{Board: board.RoomsSlug, ThreadID: room, Actor: host.Actor, Poster: host.Poster}, videos)
	if err != nil || added != 1000 {
		t.Fatalf("added %d, %v; want 1000", added, err)
	}
}

func TestIdleRoomIsArchived(t *testing.T) {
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
	mustAdd(t, s, mine, who("bob"), "b1", "b2")
	for range 2 {
		if err := s.EndVideo(ctx, view(t, s, mine, who("x")).Room); err != nil {
			t.Fatal(err)
		}
	}
	sqlExec(t, dsn, `UPDATE room_videos SET plays_from = now() - interval '2 days' WHERE state = 'played'`)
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
	if videos, err := s.RoomVideos(ctx, mine); err != nil || len(videos) != 3 {
		t.Errorf("the archived room lost its history or queue: %+v %v", videos, err)
	}
	if v := view(t, s, room, who("x")); v.Video != "a2" {
		t.Errorf("the playing video is gone: %+v", v.Room)
	}
	sqlExec(t, dsn, `DO $$ BEGIN IF (SELECT count(*) FROM room_videos WHERE tripcode = '') <> 3 THEN RAISE 'old videos stay'; END IF; END $$`)
}

func TestQueueDoesNotPostToChat(t *testing.T) {
	s, _, room := openRooms(t)
	a := who("alice")
	mustAdd(t, s, room, a, "a1", "a2")
	if posts := thread(t, s, room).Posts; len(posts) != 1 {
		t.Fatalf("expected only the opening post, got %d posts", len(posts))
	}
	v := view(t, s, room, a)
	if v.Video != "a1" || v.Queued != 1 || len(v.Queue) != 1 || !v.Queue[0].Mine {
		t.Fatalf("unexpected queue: %+v", v)
	}
}

func TestMigrationTakesOutVideosOfDeletedPosts(t *testing.T) {
	s, dsn, room := openRooms(t)
	a := who("alice")
	mustAdd(t, s, room, a, "playing", "gone", "kept", "new")
	sqlExec(t, dsn, `UPDATE room_videos SET requires_post = true WHERE video IN ('playing', 'gone', 'kept')`)
	sqlExec(t, dsn, `UPDATE room_videos SET post_id = $1 WHERE video = 'kept'`, room)
	migration, err := os.ReadFile("migrations/00030_room_videos_without_posts.sql")
	if err != nil {
		t.Fatal(err)
	}
	up, _, _ := strings.Cut(string(migration), "-- +goose Down")
	sqlExec(t, dsn, up)
	v := view(t, s, room, a)
	if v.Video != "playing" || v.Queued != 2 || len(v.Queue) != 2 || v.Queue[0].Video != "kept" || v.Queue[1].Video != "new" {
		t.Fatalf("unexpected queue after the migration: %+v", v)
	}
	if err := s.EndVideo(ctx, v.Room); err != nil {
		t.Fatal(err)
	}
	if v := view(t, s, room, a); v.Video != "kept" {
		t.Fatalf("next video did not start: %+v", v)
	}
	sqlExec(t, dsn, `DO $$ BEGIN IF EXISTS (SELECT FROM room_videos WHERE requires_post) THEN RAISE 'the previous image would hide a video'; END IF; END $$`)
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

func TestRoomQueueDoesNotInvalidatePages(t *testing.T) {
	s, _, _ := openRooms(t)
	host := who("host")
	mine, err := s.CreatePost(ctx, store.NewPost{
		Board: board.RoomsSlug, Subject: "Room", Body: "https://youtu.be/a1",
		Actor: host.Actor, Poster: host.Poster,
		Room:  &store.NewRoom{MaxSeconds: 3600},
		Video: &board.Video{Video: "a1", Title: "a1", Seconds: 60},
	})
	if err != nil {
		t.Fatal(err)
	}
	before := s.Changes()
	mustAdd(t, s, mine, host, "a2", "a3")
	q := view(t, s, mine, host).Queue
	if err := s.MoveVideo(ctx, mine, q[1].ID, host, "up", false); err != nil {
		t.Fatal(err)
	}
	if err := s.ClearQueue(ctx, mine, host); err != nil {
		t.Fatal(err)
	}
	if got := s.Changes(); got != before {
		t.Fatalf("queue edits bumped changes from %d to %d", before, got)
	}
}
