// Package live delivers new and removed posts to open thread pages.
package live

import (
	"encoding/json"
	"strconv"
	"sync"

	"github.com/rawizhere/kpmchan/internal/board"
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
}

func NewHub(render func(board.Post, string) string) *Hub {
	return &Hub{render: render, threads: map[int64]map[*subscriber]struct{}{}, visitors: map[string]int{}}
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
	}
	h.threads[threadID][sub] = struct{}{}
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
	if len(h.threads[threadID]) == 0 {
		delete(h.threads, threadID)
	}
	if h.visitors[sub.visitor]--; h.visitors[sub.visitor] == 0 {
		delete(h.visitors, sub.visitor)
	}
	h.open--
	close(sub.events)
}

// Posted shares one render among readers of each language.
func (h *Hub) Posted(p board.Post) {
	h.mu.Lock()
	languages := map[string]string{}
	for sub := range h.threads[p.ThreadID] {
		languages[sub.lang] = ""
	}
	h.mu.Unlock()
	for lang := range languages {
		languages[lang] = h.render(p, lang)
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	for sub := range h.threads[p.ThreadID] {
		if html := languages[sub.lang]; html != "" {
			h.offer(p.ThreadID, sub, Posted(p.ID, html))
		}
	}
}

func (h *Hub) Reacted(p board.Post) {
	counts := p.Reactions
	if counts == nil {
		counts = []board.Reaction{}
	}
	data, _ := json.Marshal(map[string]any{"id": p.ID, "counts": counts})
	h.send(p.ThreadID, Event{Name: "reactions", Data: string(data)})
}

func (h *Hub) Removed(threadID, postID int64) {
	h.send(threadID, Event{Name: "removed", Data: strconv.FormatInt(postID, 10)})
}

func (h *Hub) RoomChanged(id int64) { h.send(id, Event{Name: "room", Data: "1"}) }

func (h *Hub) RoomViewers(id int64, n int) {
	h.send(id, Event{Name: "viewers", Data: strconv.Itoa(n)})
}

func (h *Hub) Viewers(threadID int64) int { return h.Audience(threadID, "").Viewers }

// Audience counts a visitor with several tabs once.
func (h *Hub) Audience(threadID int64, visitor string) board.Audience {
	h.mu.Lock()
	defer h.mu.Unlock()
	people := map[string]struct{}{}
	for sub := range h.threads[threadID] {
		people[sub.visitor] = struct{}{}
	}
	_, watching := people[visitor]
	return board.Audience{Viewers: len(people), Watching: watching}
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
