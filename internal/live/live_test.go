package live

import (
	"strconv"
	"strings"
	"testing"

	"github.com/rawizhere/pabochan/internal/board"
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

func BenchmarkPosted(b *testing.B) {
	html := strings.Repeat("<article>reply</article>", 128)
	h := NewHub(func(board.Post, string) string { return html })
	defer h.Close()
	readers := make([]<-chan Event, 500)
	for i := range readers {
		readers[i], _ = h.Subscribe(1, strconv.Itoa(i), "ru")
	}
	b.ReportAllocs()
	for b.Loop() {
		h.Posted(board.Post{ThreadID: 1, ID: 5})
		for _, r := range readers {
			<-r
		}
	}
}

func BenchmarkAudience(b *testing.B) {
	for _, n := range []int{1, 500, 3000} {
		b.Run(strconv.Itoa(n), func(b *testing.B) {
			h := newHub()
			defer h.Close()
			for i := range n {
				h.Subscribe(1, strconv.Itoa(i), "ru")
			}
			b.ReportAllocs()
			for b.Loop() {
				if a := h.Audience(1, "0"); !a.Watching || a.Viewers != n {
					b.Fatal(a)
				}
			}
		})
	}
}

func TestAudienceTracksTabsAndSlowReaders(t *testing.T) {
	h := newHub()
	_, stop := h.Subscribe(1, "a", "ru")
	_, second := h.Subscribe(1, "a", "en")
	_, other := h.Subscribe(2, "a", "ru")
	defer other()
	_, slow := h.Subscribe(1, "b", "ru")
	check := func(id int64, visitor string, count int, watching bool) {
		t.Helper()
		if a := h.Audience(id, visitor); a.Viewers != count || a.Watching != watching {
			t.Fatalf("thread %d visitor %s: %+v", id, visitor, a)
		}
	}
	check(1, "a", 2, true)
	stop()
	stop()
	check(1, "a", 2, true)
	second()
	check(1, "a", 1, false)
	for range buffer + 1 {
		h.RoomChanged(1)
	}
	check(1, "b", 0, false)
	slow()
	check(2, "a", 1, true)
	h.Close()
	check(2, "a", 0, false)
}
