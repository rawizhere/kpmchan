package media

import (
	"bytes"
	"context"
	"errors"
	"testing"
	"time"

	"github.com/rawizhere/kpmchan/internal/board"
)

func TestImageBudget(t *testing.T) {
	settings := small
	settings.MaxFileMB = 2000
	src := bytes.NewReader(append([]byte(pngMagic), make([]byte, 91<<20)...))
	_, err := open(t).Stage(t.Context(), src, "large.png", settings)
	if _, ok := errors.AsType[board.Invalid](err); !ok || src.Len() == 0 {
		t.Errorf("read entire oversized image: %v", err)
	}
}

func TestQueueFull(t *testing.T) {
	l := open(t)
	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()
	if err := l.jobs.Acquire(ctx, parallelJobs); err != nil {
		t.Fatal(err)
	}
	defer l.jobs.Release(parallelJobs)
	data := jpegBytes(t, 2, 2)
	done := make(chan error, 12)
	for range cap(done) {
		go func() { _, err := l.Stage(ctx, bytes.NewReader(data), "a.jpg", small); done <- err }()
	}
	busy := 0
	for range cap(done) {
		if err := <-done; err != nil && !errors.Is(err, context.DeadlineExceeded) {
			busy++
		}
	}
	if busy == 0 {
		t.Fatal("all jobs queued")
	}
}
