package posting

import (
	"errors"
	"io"
	"testing"

	"github.com/rawizhere/kpmchan/internal/board"
	"github.com/rawizhere/kpmchan/internal/media"
	"github.com/rawizhere/kpmchan/internal/store"
	"github.com/rawizhere/kpmchan/internal/store/storetest"
)

func TestMediaPressure(t *testing.T) {
	db := storetest.New(t, storetest.Relaxed())
	storetest.Board(t, db, "kpop", nil)
	s := New(db, nil, nil)
	uploads := []Upload{{Open: func() (io.ReadCloser, error) { return nil, media.ErrBusy }}}
	n := store.NewPost{Board: "kpop", Subject: "s"}
	_, err := s.Create(t.Context(), n, uploads)
	if _, ok := errors.AsType[board.Invalid](err); !ok {
		t.Fatalf("web: %v", err)
	}
	n.Telegram = &store.TelegramOrigin{}
	_, err = s.CreateFromChat(t.Context(), n, uploads, func(string, error) (string, bool) { t.Fatal("busy message converted to a note"); return "", false })
	if !errors.Is(err, media.ErrBusy) {
		t.Fatalf("chat: %v", err)
	}
}
