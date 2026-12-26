package web

import (
	"context"
	"errors"
	"net/http"
	"testing"
	"testing/synctest"
	"time"

	"github.com/a-h/templ"
)

func TestBusyServerRefusesNewPages(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c := fragments{builds: newGate(1, time.Second)}
		release := make(chan struct{})
		go func() {
			_, _ = c.get(t.Context(), "slow", 1, func(context.Context) (fragment, templ.Component, error) {
				<-release
				return fragment{}, templ.Raw("slow"), nil
			})
		}()
		synctest.Wait()
		quick := func(context.Context) (fragment, templ.Component, error) { return fragment{}, templ.Raw("quick"), nil }
		start := time.Now()
		_, err := c.get(t.Context(), "quick", 1, quick)
		if !errors.Is(err, errBusy) || time.Since(start) != time.Second {
			t.Fatalf("after %v: %v", time.Since(start), err)
		}
		if status, _ := explain(t.Context(), err); status != http.StatusServiceUnavailable {
			t.Errorf("status %d", status)
		}
		close(release)
		synctest.Wait()
		if _, err := c.get(t.Context(), "quick", 1, quick); err != nil {
			t.Errorf("a free server: %v", err)
		}
	})
}
