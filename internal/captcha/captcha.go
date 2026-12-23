// Package captcha serves digit captchas without third parties and without JavaScript.
package captcha

import (
	"io"
	"time"

	"github.com/dchest/captcha"
)

const (
	digits    = 6
	lifetime  = 10 * time.Minute
	collectAt = 5000
	width     = 220
	height    = 80
)

type Captcha struct{}

func New() Captcha {
	captcha.SetCustomStore(captcha.NewMemoryStore(collectAt, lifetime))
	return Captcha{}
}

func (Captcha) Issue() string { return captcha.NewLen(digits) }

// Verify accepts each captcha once.
func (Captcha) Verify(id, answer string) bool { return captcha.VerifyString(id, answer) }

func (Captcha) WriteImage(w io.Writer, id string) error {
	return captcha.WriteImage(w, id, width, height)
}

func (Captcha) WriteAudio(w io.Writer, id string) error { return captcha.WriteAudio(w, id, "ru") }
