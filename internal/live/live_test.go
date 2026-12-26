package live

import (
	"strconv"
	"testing"

	"github.com/rawizhere/kpmchan/internal/board"
)

func newHub() *Hub { return NewHub(func(board.Post, string) string { return "html" }) }

func TestDeliversOnlyToTheThread(t *testing.T) {
	h := newHub()
	first, stop := h.Subscribe(1, "a", "ru")
	defer stop()
	second, stopSecond := h.Subscribe(2, "a", "ru")
	defer stopSecond()
	h.Posted(board.Post{ID: 5, ThreadID: 1})
	if e := <-first; e != Posted(5, "html") {
		t.Errorf("got %+v", e)
	}
	if len(second) != 0 {
		t.Error("event leaked to another thread")
	}
}

func TestSlowReaderIsDisconnected(t *testing.T) {
	h := newHub()
	events, stop := h.Subscribe(1, "a", "ru")
	defer stop()
	for id := range int64(buffer + 1) {
		h.Removed(1, id)
	}
	n := 0
	for range events {
		n++
	}
	if n != buffer {
		t.Errorf("got %d events", n)
	}
}

func TestLimitAndClose(t *testing.T) {
	h := newHub()
	var last <-chan Event
	for range perVisitor {
		last, _ = h.Subscribe(1, "a", "ru")
	}
	if events, _ := h.Subscribe(1, "a", "ru"); events != nil {
		t.Error("limit is not applied")
	}
	h.Close()
	if _, open := <-last; open {
		t.Error("stream is still open")
	}
	if events, _ := h.Subscribe(1, "b", "ru"); events != nil {
		t.Error("closed hub accepts visitors")
	}
}

func TestTotalLimit(t *testing.T) {
	h := newHub()
	var stop func()
	for i := range maxStreams {
		_, stop = h.Subscribe(1, strconv.Itoa(i), "ru")
	}
	if events, _ := h.Subscribe(1, "late", "ru"); events != nil {
		t.Error("limit is not applied")
	}
	stop()
	stop()
	if events, _ := h.Subscribe(1, "late", "ru"); events == nil {
		t.Error("a closed stream still counts")
	}
}

func TestRenderOncePerLanguage(t *testing.T) {
	calls := 0
	h := NewHub(func(_ board.Post, lang string) string { calls++; return lang })
	defer h.Close()
	ru, _ := h.Subscribe(1, "a", "ru")
	en, _ := h.Subscribe(1, "b", "en")
	other, _ := h.Subscribe(1, "c", "en")
	h.Posted(board.Post{ID: 5, ThreadID: 1})
	if calls != 2 || <-ru != Posted(5, "ru") || <-en != Posted(5, "en") || <-other != Posted(5, "en") {
		t.Fatal("incorrect language fan-out")
	}
}
