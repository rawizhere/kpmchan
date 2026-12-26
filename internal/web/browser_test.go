//go:build browser

package web_test

import (
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"testing"

	"github.com/rawizhere/kpmchan/internal/store/storetest"
)

func TestBrowser(t *testing.T) {
	settings := storetest.Relaxed()
	settings.ThreadTail = 10
	s := newSite(t, settings)
	status, op := s.browser().post("/kpop/", nil, "subject", "Thread", "body", "First post")
	if status != http.StatusCreated {
		t.Fatalf("create thread: %d %+v", status, op)
	}
	status, longOP := s.browser().post("/kpop/", nil, "subject", "Long thread", "body", "Long OP")
	if status != http.StatusCreated {
		t.Fatalf("create long thread: %d %+v", status, longOP)
	}
	for i := range 12 {
		status, reply := s.browser().post(fmt.Sprintf("/kpop/%d", longOP.ID), nil, "body", fmt.Sprintf("Reply %d", i+1))
		if status != http.StatusCreated {
			t.Fatalf("create reply %d: %d %+v", i+1, status, reply)
		}
	}
	cmd := exec.CommandContext(
		t.Context(),
		"node",
		"browser/thread.mjs",
		fmt.Sprintf("%s/kpop/%d", s.url, op.ID),
		fmt.Sprintf("%s/kpop/%d", s.url, longOP.ID),
	)
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%s\n%v", output, err)
	}
}

func TestRoomsInBrowser(t *testing.T) {
	s := roomSite(t)
	go s.rooms.Run(t.Context())
	cmd := exec.CommandContext(t.Context(), "node", "browser/rooms.mjs", s.url, os.Getenv("SCREENSHOTS"))
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%s\n%v", output, err)
	}
}
