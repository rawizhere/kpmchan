// Package captcha serves digit captchas without third parties and without JavaScript.
package captcha

import (
	"io"
	"maps"
	"sync"
	"time"

	"github.com/dchest/captcha"
)

const (
	digits   = 6
	lifetime = 10 * time.Minute

	width  = 220
	height = 80
)

type Captcha struct{}

// The library uses one process-wide store for verification and rendering.
var installStore = sync.OnceFunc(func() {
	captcha.SetCustomStore(&store{items: make(map[string]challenge)})
})

func New() Captcha {
	installStore()
	return Captcha{}
}

type challenge struct {
	digits  []byte
	expires time.Time
}

type store struct {
	mu    sync.Mutex
	items map[string]challenge
	sweep time.Time
}

func (s *store) Set(id string, answer []byte) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now()
	if !now.Before(s.sweep) {
		maps.DeleteFunc(s.items, func(_ string, c challenge) bool { return !now.Before(c.expires) })
		s.sweep = now.Add(time.Minute)
	}
	s.items[id] = challenge{answer, now.Add(lifetime)}
}

// The library's memory store checks age only during periodic collection.
func (s *store) Get(id string, clear bool) []byte {
	s.mu.Lock()
	defer s.mu.Unlock()
	c := s.items[id]
	expired := !time.Now().Before(c.expires)
	if clear || expired {
		delete(s.items, id)
	}
	if expired {
		return nil
	}
	return c.digits
}

func (Captcha) Issue() string { return captcha.NewLen(digits) }

// Verify accepts each captcha once.
func (Captcha) Verify(id, answer string) bool { return captcha.VerifyString(id, answer) }

func (Captcha) WriteImage(w io.Writer, id string) error {
	return captcha.WriteImage(w, id, width, height)
}

func (Captcha) WriteAudio(w io.Writer, id string) error { return captcha.WriteAudio(w, id, "ru") }
