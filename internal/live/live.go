// Package live delivers new and removed posts to open thread pages.
package live

import (
	"sync"

	"github.com/rawizhere/kpmchan/internal/board"
)

const (
	buffer     = 32
	perVisitor = 20
	maxStreams = 3000
)

type Event struct {
	PostID    int64
	HTML      string
	Reactions []board.Reaction
	Room      bool
	Viewers   *int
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
			h.offer(p.ThreadID, sub, Event{PostID: p.ID, HTML: html})
		}
	}
}

func (h *Hub) Reacted(p board.Post) {
	counts := p.Reactions
	if counts == nil {
		counts = []board.Reaction{}
	}
	h.send(p.ThreadID, Event{PostID: p.ID, Reactions: counts})
}

func (h *Hub) Removed(threadID, postID int64) { h.send(threadID, Event{PostID: postID}) }

func (h *Hub) RoomChanged(id int64) { h.send(id, Event{Room: true}) }

func (h *Hub) RoomViewers(id int64, n int) { h.send(id, Event{Viewers: &n}) }

func (h *Hub) Viewers(threadID int64) int {
	h.mu.Lock()
	defer h.mu.Unlock()
	people := map[string]struct{}{}
	for sub := range h.threads[threadID] {
		people[sub.visitor] = struct{}{}
	}
	return len(people)
}

func (h *Hub) Watching(threadID int64, visitor string) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	for sub := range h.threads[threadID] {
		if sub.visitor == visitor {
			return true
		}
	}
	return false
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
