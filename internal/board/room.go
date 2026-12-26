package board

import "time"

const (
	RoomsSlug = "rooms"

	SharedRoomName    = "Общая"
	SharedRoomText    = "Общая комната: видео добавляют все по очереди, каждое до 15 минут."
	SharedRoomSeconds = 15 * 60
	RoomQueueLimit    = 3
)

var RoomLengths = []int{10 * 60, 60 * 60, 4 * 60 * 60}

var RoomsBoard = Board{
	Slug: RoomsSlug, Title: "Комнаты", Description: "Смотрим и слушаем YouTube вместе, без регистрации",
	Category: "Комнаты", Accent: "violet", BumpLimit: 5000, ThreadLimit: CatalogSize, MaxFiles: 5,
}

type Video struct {
	Video   string
	Title   string
	Seconds int
}

type Room struct {
	ID         int64
	Name       string
	Shared     bool
	HostPoster []byte
	HostOnly   bool
	MaxSeconds int
	Paused     bool
	Idle       bool
	ActiveAt   time.Time
	Host       string
	HostTrip   string
	Queued     int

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
	Queue    []QueuedVideo
	IsHost   bool
	Manages  bool
	CanSkip  bool
	Upped    bool
	Voted    bool
	NeedSkip int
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
	return max(2, (a.Viewers*2+4)/5)
}
