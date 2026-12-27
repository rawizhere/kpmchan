package board

import (
	"fmt"
	"time"
)

const (
	RoomsSlug = "rooms"

	SharedRoomName     = "Shared room"
	SharedRoomText     = "In the shared room everyone takes turns adding videos, up to 15 minutes each."
	SharedRoomSeconds  = 15 * 60
	RoomPlaylistLimit  = 1000
	RoomQueuePage      = 50
	RoomQueueMaxRows   = 2000
	RoomHistorySeconds = 24 * 60 * 60
)

var RoomLengths = []int{10 * 60, 60 * 60, 4 * 60 * 60}

var RoomRepeats = []int{0, 30 * 60, 60 * 60, 3 * 60 * 60, 12 * 60 * 60, RoomHistorySeconds}

var RoomsBoard = Board{
	Slug: RoomsSlug, Title: "Rooms", Description: "Watch YouTube together and chat",
	Accent: "violet", BumpLimit: 5000, ThreadLimit: CatalogSize, MaxFiles: 5,
}

// Clock formats a length as 2:58 or 1:02:58.
func Clock(seconds int) string {
	if seconds >= 3600 {
		return fmt.Sprintf("%d:%02d:%02d", seconds/3600, seconds/60%60, seconds%60)
	}
	return fmt.Sprintf("%d:%02d", seconds/60, seconds%60)
}

type Video struct {
	Video   string
	Title   string
	Channel string
	Seconds int
}

type Room struct {
	ID            int64
	Name          string
	Shared        bool
	HostPoster    []byte
	HostOnly      bool
	MaxSeconds    int
	RepeatSeconds int
	Paused        bool
	Idle          bool
	ActiveAt      time.Time
	Host          string
	HostTrip      string
	Queued        int
	NewestQueued  int64

	PlayingID int64
	Video     string
	Title     string
	Seconds   int
	Elapsed   float64
	Author    string
	Tripcode  string
	Ups       int
	Skips     int
	PlaysFrom float64
	Gone      bool

	Viewers int `db:"-"`
}

func (r Room) Active() bool { return r.Viewers > 0 && r.PlayingID != 0 }

type QueuedVideo struct {
	ID       int64
	Video    string
	Title    string
	Seconds  int
	Author   string
	Tripcode string
	Mine     bool
	PrevID   int64 `db:"prev_id"`
	NextID   int64 `db:"next_id"`
}

type RoomView struct {
	Room
	Queue     []QueuedVideo
	OwnQueued int
	IsHost    bool
	Manages   bool
	CanSkip   bool
	Upped     bool
	Voted     bool
	NeedSkip  int
}

func (v RoomView) OwnShown() int {
	own := 0
	for _, q := range v.Queue {
		if q.Mine {
			own++
		}
	}
	return own
}

// Audience is who has the room open, seen by one visitor.
type Audience struct {
	Viewers  int
	Watching bool
}

func (a Audience) SkipsNeeded() int {
	if a.Viewers <= 1 {
		return 1
	}
	return min(5, max(2, (a.Viewers+1)/2))
}
