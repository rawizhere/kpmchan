package rooms

import (
	"cmp"
	"context"
	"log/slog"
	"slices"
	"sync"
	"time"

	"github.com/rawizhere/kpmchan/internal/board"
	"github.com/rawizhere/kpmchan/internal/live"
	"github.com/rawizhere/kpmchan/internal/store"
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

	mu    sync.Mutex
	rooms []board.Room

	seen    map[int64]board.Room
	empty   map[int64]time.Time
	touched time.Time
}

func New(db *store.Store, hub *live.Hub, lookup Lookup) *Service {
	return &Service{store: db, hub: hub, lookup: lookup, seen: map[int64]board.Room{}, empty: map[int64]time.Time{}}
}

func (s *Service) Ready() bool { return s.lookup != nil }

func (s *Service) Video(ctx context.Context, id string) (board.Video, error) {
	if s.lookup == nil {
		return board.Video{}, youtubeDown
	}
	return s.lookup.Video(ctx, id)
}

func (s *Service) All() []board.Room {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.rooms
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
	seen := make(map[int64]board.Room, len(rooms))
	var playing []int64
	for i := range rooms {
		r := &rooms[i]
		r.Viewers = s.hub.Viewers(r.ID)
		seen[r.ID] = *r
		if r.Viewers > 0 && r.PlayingID != 0 && !r.Paused {
			playing = append(playing, r.ID)
		}
		s.announce(*r)
		if err := s.move(ctx, *r, now); err != nil {
			return err
		}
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
	s.mu.Lock()
	s.rooms = rooms
	s.mu.Unlock()
	if len(playing) > 0 && now.Sub(s.touched) >= touchEvery {
		s.touched = now
		return s.store.TouchRooms(ctx, playing)
	}
	return nil
}

func (s *Service) announce(r board.Room) {
	old, ok := s.seen[r.ID]
	if !ok || old.Viewers != r.Viewers {
		s.hub.RoomViewers(r.ID, r.Viewers)
	}
	if ok && (old.PlayingID != r.PlayingID || old.PlaysFrom != r.PlaysFrom || old.Paused != r.Paused ||
		old.Queued != r.Queued || old.Ups != r.Ups || old.Skips != r.Skips) {
		s.hub.RoomChanged(r.ID)
	}
}

func (s *Service) move(ctx context.Context, r board.Room, now time.Time) error {
	if r.PlayingID != 0 && (r.Gone || !r.Paused && r.Elapsed >= float64(r.Seconds+playerLag)) {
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
