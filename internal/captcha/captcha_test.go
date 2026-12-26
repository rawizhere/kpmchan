package captcha

import (
	"io"
	"testing"
	"testing/synctest"
	"time"
)

func TestLifetime(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c := New()
		id := c.Issue()
		time.Sleep(lifetime)
		if c.WriteImage(io.Discard, id) == nil {
			t.Error("expired captcha still available")
		}
	})
}

func TestNewKeepsIssuedChallenges(t *testing.T) {
	c := New()
	id := c.Issue()
	New()
	if err := c.WriteImage(io.Discard, id); err != nil {
		t.Fatal(err)
	}
	c.Verify(id, "000000")
	if c.WriteImage(io.Discard, id) == nil {
		t.Fatal("reused a challenge")
	}
}
