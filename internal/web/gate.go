package web

import (
	"context"
	"errors"
	"time"

	"golang.org/x/sync/semaphore"
)

const (
	parallelBuilds = 8
	buildQueue     = 2 * time.Second
)

var errBusy = errors.New("too much work is waiting")

// gate bounds database work. Under a flood a quick refusal keeps cached pages fast for everybody else.
type gate struct {
	slots *semaphore.Weighted
	wait  time.Duration
}

func newGate(slots int64, wait time.Duration) *gate {
	return &gate{slots: semaphore.NewWeighted(slots), wait: wait}
}

func (g *gate) enter(ctx context.Context) (leave func(), err error) {
	waiting, cancel := context.WithTimeout(ctx, g.wait)
	defer cancel()
	if err := g.slots.Acquire(waiting, 1); err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, errBusy
	}
	return func() { g.slots.Release(1) }, nil
}
