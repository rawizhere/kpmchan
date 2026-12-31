// Package live delivers new and removed posts to open thread pages.
package live

import (
	"encoding/json"
	"strconv"
	"sync"

	"github.com/rawizhere/pabochan/internal/board"
)

const (
	buffer     = 32
	perVisitor = 20
	maxStreams = 3000
)

// Event is one message as the browser gets it. Only new posts have an ID, the place a reconnecting browser continues from.
type Event struct {
	ID   int64
	Name string
	Data string
}

func Posted(id int64, html string) Event {
	data, _ := json.Marshal(html)
	return Event{ID: id, Name: "post", Data: string(data)}
}

type subscriber struct {
	events  chan Event
	visitor string
	lang    string
}

// shortcut: single-process Hub; multiple instances need a shared channel such as LISTEN/NOTIFY.
type Hub struct {
	render   func(board.Post, string) string
	mu       sync.Mutex
	closed   bool
	open     int
	threads  map[int64]map[*subscriber]struct{}
	visitors map[string]int
	tabs     map[int64]map[string]int
}

func NewHub(render func(board.Post, string) string) *Hub {
	return &Hub{
		render:   render,
		threads:  map[int64]map[*subscriber]struct{}{},
		visitors: map[string]int{},
		tabs:     map[int64]map[string]int{},
	}
}

// Subscribe returns nil when the visitor or the whole site has too many open streams. A closed channel means "reconnect".
func (h *Hub) Subscribe(threadID int64, visitor, lang string) (<-chan Event, func()) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.closed || h.open >= maxStreams || h.visitors[visitor] >= perVisitor {
		return nil, func() {}
	}
	sub := &subscriber{events: make(chan Event, buffer), visitor: visitor, lang: lang}
	if h.threads[threadID] == nil {
		h.threads[threadID] = map[*subscriber]struct{}{}
		h.tabs[threadID] = map[string]int{}
	}
	h.threads[threadID][sub] = struct{}{}
	h.tabs[threadID][visitor]++
	h.visitors[visitor]++
	h.open++
	return sub.events, func() {
		h.mu.Lock()
		defer h.mu.Unlock()
		h.drop(threadID, sub)
	}
}

func (h *Hub) drop(threadID int64, sub *subscriber) {
	if _, ok := h.threads[threadID][sub]; !ok {
		return
	}
	delete(h.threads[threadID], sub)
	tabs := h.tabs[threadID]
	if tabs[sub.visitor]--; tabs[sub.visitor] == 0 {
		delete(tabs, sub.visitor)
	}
	if len(h.threads[threadID]) == 0 {
		delete(h.threads, threadID)
		delete(h.tabs, threadID)
	}
	if h.visitors[sub.visitor]--; h.visitors[sub.visitor] == 0 {
		delete(h.visitors, sub.visitor)
	}
	h.open--
	close(sub.events)
}

func (h *Hub) HasSubscribers(threadID int64) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	return len(h.threads[threadID]) != 0
}

// Posted shares one render among readers of each language.
func (h *Hub) Posted(p board.Post) {
	h.mu.Lock()
	languages := map[string]Event{}
	for sub := range h.threads[p.ThreadID] {
		languages[sub.lang] = Event{}
	}
	h.mu.Unlock()
	for lang := range languages {
		if html := h.render(p, lang); html != "" {
			languages[lang] = Posted(p.ID, html)
		}
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	for sub := range h.threads[p.ThreadID] {
		if event := languages[sub.lang]; event.Name != "" {
			h.offer(p.ThreadID, sub, event)
		}
	}
}

func (h *Hub) Reacted(p board.Link, counts []board.Reaction) {
	if counts == nil {
		counts = []board.Reaction{}
	}
	data, _ := json.Marshal(map[string]any{"id": p.PostID, "counts": counts})
	h.send(p.ThreadID, Event{Name: "reactions", Data: string(data)})
}

func (h *Hub) PollVoted(p board.Link, poll *board.Poll) {
	if poll == nil {
		return
	}
	data, _ := json.Marshal(map[string]any{"id": p.PostID, "poll": poll})
	h.send(p.ThreadID, Event{Name: "poll", Data: string(data)})
}

func (h *Hub) Removed(threadID, postID int64) {
	h.send(threadID, Event{Name: "removed", Data: strconv.FormatInt(postID, 10)})
}

func (h *Hub) RoomChanged(id int64) { h.send(id, Event{Name: "room", Data: "1"}) }

func (h *Hub) RoomViewers(id int64, n int) {
	h.send(id, Event{Name: "viewers", Data: strconv.Itoa(n)})
}

func ActiveRoomsEvent(n int) Event {
	return Event{Name: "active-rooms", Data: strconv.Itoa(n)}
}

func (h *Hub) ActiveRooms(n int) {
	e := ActiveRoomsEvent(n)
	h.mu.Lock()
	defer h.mu.Unlock()
	for id, subs := range h.threads {
		for sub := range subs {
			h.offer(id, sub, e)
		}
	}
}

func (h *Hub) Viewers(threadID int64) int { return h.Audience(threadID, "").Viewers }

// Audience counts a visitor with several tabs once.
func (h *Hub) Audience(threadID int64, visitor string) board.Audience {
	h.mu.Lock()
	defer h.mu.Unlock()
	tabs := h.tabs[threadID]
	return board.Audience{Viewers: len(tabs), Watching: tabs[visitor] > 0}
}

func (h *Hub) send(threadID int64, e Event) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for sub := range h.threads[threadID] {
		h.offer(threadID, sub, e)
	}
}

func (h *Hub) offer(threadID int64, sub *subscriber, e Event) {
	select {
	case sub.events <- e:
	default:
		h.drop(threadID, sub)
	}
}

// Close ends every stream so the server can shut down.
func (h *Hub) Close() {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.closed = true
	for id, subs := range h.threads {
		for sub := range subs {
			h.drop(id, sub)
		}
	}
}
