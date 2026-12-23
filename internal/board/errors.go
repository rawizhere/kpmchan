package board

import (
	"errors"
	"fmt"
	"time"
)

var (
	ErrNotFound      = errors.New("not found")
	ErrForbidden     = errors.New("forbidden")
	ErrCaptchaNeeded = errors.New("captcha needed")
	ErrDuplicate     = errors.New("already processed")
)

// Invalid is a broken rule. Its text is shown to the visitor.
type Invalid string

func (e Invalid) Error() string { return string(e) }

// TooFast tells the visitor how long to wait.
type TooFast struct{ Wait time.Duration }

func (e TooFast) Error() string {
	return fmt.Sprintf("Слишком часто. Подождите %d с.", int(e.Wait.Seconds())+1)
}

// Banned carries the active ban of the author.
type Banned struct{ Ban Ban }

func (e Banned) Error() string {
	return fmt.Sprintf("Вы забанены до %s UTC. Причина: %s", e.Ban.ExpiresAt.UTC().Format("02.01.2006 15:04"), e.Ban.Reason)
}
