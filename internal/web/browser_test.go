//go:build browser

package web_test

import (
	"fmt"
	"net/http"
	"os/exec"
	"testing"

	"github.com/rawizhere/kpmchan/internal/store/storetest"
)

func TestBrowser(t *testing.T) {
	s := newSite(t, storetest.Relaxed())
	status, op := s.browser().post("/kpop/", nil, "subject", "Thread", "body", "First post")
	if status != http.StatusCreated {
		t.Fatalf("create thread: %d %+v", status, op)
	}
	cmd := exec.CommandContext(t.Context(), "node", "browser/thread.mjs", fmt.Sprintf("%s/kpop/%d", s.url, op.ID))
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%s\n%v", output, err)
	}
}
