package rooms

import (
	"cmp"
	"context"
	"log/slog"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/rawizhere/pabochan/internal/board"
	"github.com/rawizhere/pabochan/internal/live"
	"github.com/rawizhere/pabochan/internal/store"
)

const (
	tick       = time.Second
	grace      = 30 * time.Second
	touchEvery = time.Minute
	playerLag  = 1
)

type Service struct {
	store  *store.Store
	hub    *live.Hub
	lookup Lookup

	rooms atomic.Pointer[[]board.Room]

	mu      sync.Mutex
	changed map[int64]bool

	seen    map[int64]board.Room
	empty   map[int64]time.Time
	touched time.Time
	watched int
}

func New(db *store.Store, hub *live.Hub, lookup Lookup) *Service {
	return &Service{store: db, hub: hub, lookup: lookup, changed: map[int64]bool{}, seen: map[int64]board.Room{}, empty: map[int64]time.Time{}}
}

func (s *Service) Ready() bool { return s.lookup != nil }

func (s *Service) Search(ctx context.Context, query string) ([]board.Video, error) {
	query = board.CutQuery(query)
	if len([]rune(query)) < 2 {
		return nil, searchTooShort
	}
	if s.lookup == nil {
		return nil, ErrYouTubeDown
	}
	return s.lookup.Search(ctx, query)
}

func (s *Service) All() []board.Room {
	if rooms := s.rooms.Load(); rooms != nil {
		return *rooms
	}
	return nil
}

func activeViewers(rooms []board.Room) int {
	n := 0
	for _, r := range rooms {
		if r.Active() {
			n += r.Viewers
		}
	}
	return n
}

func (s *Service) Watched() int { return activeViewers(s.All()) }

// List returns the open and the archived rooms. The memory can still hold a room that was archived a moment ago.
func (s *Service) List(ctx context.Context) (open, archived []board.Room, err error) {
	if archived, err = s.store.ArchivedRooms(ctx); err != nil {
		return nil, nil, err
	}
	open = slices.DeleteFunc(slices.Clone(s.All()), func(room board.Room) bool {
		return slices.ContainsFunc(archived, func(a board.Room) bool { return a.ID == room.ID })
	})
	return open, archived, nil
}

func (s *Service) takeChanged() map[int64]bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	changed := s.changed
	s.changed = map[int64]bool{}
	return changed
}

func (s *Service) View(ctx context.Context, id int64, by store.RoomActor, rows int) (board.RoomView, error) {
	room, err := s.store.RoomView(ctx, id, by, rows)
	audience := s.audience(id, by)
	room.Viewers, room.NeedSkip = audience.Viewers, audience.SkipsNeeded()
	return room, err
}

func (s *Service) audience(id int64, by store.RoomActor) board.Audience {
	return s.hub.Audience(id, string(by.Actor))
}

func (s *Service) Run(ctx context.Context) {
	clock := time.NewTicker(tick)
	defer clock.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case now := <-clock.C:
			if err := s.Tick(ctx, now); err != nil && ctx.Err() == nil {
				slog.ErrorContext(ctx, "rooms", "err", err)
			}
		}
	}
}

func (s *Service) Tick(ctx context.Context, now time.Time) error {
	var rooms []board.Room
	if s.store.Settings().Rooms {
		var err error
		if rooms, err = s.store.Rooms(ctx); err != nil {
			return err
		}
	}
	changed := s.takeChanged()
	defer func() {
		for id := range changed {
			s.hub.RoomChanged(id)
		}
	}()
	seen := make(map[int64]board.Room, len(rooms))
	var playing []int64
	for i := range rooms {
		r := &rooms[i]
		r.Viewers = s.hub.Viewers(r.ID)
		seen[r.ID] = *r
		if r.Active() && !r.Paused {
			playing = append(playing, r.ID)
		}
		if s.announce(*r) {
			changed[r.ID] = true
		}
		if err := s.move(ctx, *r, now); err != nil {
			return err
		}
	}
	if watched := activeViewers(rooms); watched != s.watched {
		s.watched = watched
		s.hub.ActiveRooms(watched)
	}
	s.seen = seen
	for id := range s.empty {
		if _, ok := seen[id]; !ok {
			delete(s.empty, id)
		}
	}
	slices.SortStableFunc(rooms, func(a, b board.Room) int {
		if a.Shared != b.Shared {
			if a.Shared {
				return -1
			}
			return 1
		}
		return cmp.Compare(b.Viewers, a.Viewers)
	})
	s.rooms.Store(&rooms)
	if len(playing) > 0 && now.Sub(s.touched) >= touchEvery {
		s.touched = now
		return s.store.TouchRooms(ctx, playing)
	}
	return nil
}

func (s *Service) announce(r board.Room) bool {
	old, ok := s.seen[r.ID]
	if !ok || old.Viewers != r.Viewers {
		s.hub.RoomViewers(r.ID, r.Viewers)
	}
	return ok && (old.PlayingID != r.PlayingID || old.PlaysFrom != r.PlaysFrom || old.Paused != r.Paused ||
		old.Queued != r.Queued || old.NewestQueued != r.NewestQueued || old.Ups != r.Ups || old.Skips != r.Skips)
}

func (s *Service) move(ctx context.Context, r board.Room, now time.Time) error {
	if r.PlayingID != 0 && !r.Paused && r.Elapsed >= float64(r.Seconds+playerLag) {
		return s.store.EndVideo(ctx, r)
	}
	if r.Viewers > 0 {
		delete(s.empty, r.ID)
		if r.Idle {
			return s.store.WakeRoom(ctx, r.ID)
		}
		return nil
	}
	since, ok := s.empty[r.ID]
	if !ok {
		s.empty[r.ID] = now
		return nil
	}
	if !r.Paused && now.Sub(since) >= grace {
		return s.store.RestRoom(ctx, r.ID)
	}
	return nil
}
