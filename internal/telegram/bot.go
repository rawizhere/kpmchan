// Package telegram bridges boards and Telegram chats via durable inbox and outbox tables.
package telegram

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"net/http"
	"sync"
	"sync/atomic"
	"time"

	"github.com/rawizhere/kpmchan/internal/board"
	"github.com/rawizhere/kpmchan/internal/identity"
	"github.com/rawizhere/kpmchan/internal/media"
	"github.com/rawizhere/kpmchan/internal/posting"
	"github.com/rawizhere/kpmchan/internal/store"
)

const (
	pollSeconds = 50
	maxAttempts = 10
	maxBackoff  = 5 * time.Minute
	chatsAtOnce = 4
)

// Deps holds every dependency a running Bot needs.
type Deps struct {
	API     string
	Token   string
	Store   *store.Store
	Posting *posting.Service
	Library *media.Library
	Hasher  identity.Hasher
	SiteURL string
}

type Bot struct {
	Deps
	api  client
	me   atomic.Pointer[user]
	tick time.Duration
	// inbox and outbox are separate, so an upload does not delay incoming messages of the same chat.
	inbox, outbox *lanes
}

// New builds a Bot with all required dependencies.
func New(d Deps) *Bot {
	return &Bot{
		Deps:  d,
		api:   client{api: d.API, token: d.Token, http: &http.Client{}},
		tick:  500 * time.Millisecond,
		inbox: newLanes(), outbox: newLanes(),
	}
}

// Name is empty until Telegram has accepted the token.
func (b *Bot) Name() string {
	if me := b.me.Load(); me != nil {
		return me.Username
	}
	return ""
}

// Run works until ctx ends.
func (b *Bot) Run(ctx context.Context) {
	b.waitFor(ctx, b.mayListen)
	b.untilDone(ctx, "connect", b.connect)
	var wg sync.WaitGroup
	wg.Go(func() { b.poll(ctx) })
	wg.Go(func() { b.work(ctx, "inbox", b.inbox, b.receiveDue) })
	wg.Go(func() { b.work(ctx, "outbox", b.outbox, b.sendDue) })
	wg.Go(func() { b.syncInitialStickers(ctx) })
	wg.Wait()
}

func (b *Bot) mode() board.TelegramMode { return b.Store.Settings().Telegram }

// mayListen covers a pause too: messages are still saved, so a long pause loses nothing.
func (b *Bot) mayListen() bool { return b.mode() != board.TelegramOff }

func (b *Bot) mayDeliver() bool { return b.mode() == board.TelegramOn }

// waitFor blocks while the site settings keep this part switched off.
func (b *Bot) waitFor(ctx context.Context, allowed func() bool) {
	for ctx.Err() == nil && !allowed() {
		pause(ctx, b.tick)
	}
}

func (b *Bot) connect(ctx context.Context) error {
	var me user
	if err := b.api.call(ctx, "getMe", nil, &me); err != nil {
		return err
	}
	if err := b.api.call(ctx, "deleteWebhook", nil, nil); err != nil {
		return err
	}
	err := b.api.call(ctx, "setMyCommands", map[string]any{"commands": []map[string]string{
		{"command": "thread", "description": "Создать тред на доске: тема в первой строке, текст ниже"},
		{"command": "nick", "description": "Ник на доске: /nick Имя. С трипкодом: Имя#пароль, только в личке"},
		{"command": "icon", "description": "Иконка группы на доске: /icon название или эмодзи из пака"},
	}}, nil)
	if err != nil {
		return err
	}
	b.me.Store(&me)
	return nil
}

func (b *Bot) untilDone(ctx context.Context, what string, fn func(context.Context) error) {
	for attempt := 0; ctx.Err() == nil; attempt++ {
		err := fn(ctx)
		if err == nil || ctx.Err() != nil {
			return
		}
		slog.ErrorContext(ctx, "telegram: "+what, "err", err)
		pause(ctx, retryDelay(err, attempt))
	}
}

func pause(ctx context.Context, d time.Duration) {
	select {
	case <-ctx.Done():
	case <-time.After(d):
	}
}

// retryDelay follows Telegram when it names a time and doubles from two seconds otherwise.
func retryDelay(err error, attempt int) time.Duration {
	if api, ok := errors.AsType[*APIError](err); ok && api.Parameters.RetryAfter > 0 {
		return time.Duration(api.Parameters.RetryAfter) * time.Second
	}
	return min(maxBackoff, 2*time.Second<<min(attempt, 10))
}

// poll saves updates first and confirms them with the next request.
func (b *Bot) poll(ctx context.Context) {
	var offset int64
	for ctx.Err() == nil {
		b.waitFor(ctx, b.mayListen)
		b.untilDone(ctx, "poll", func(ctx context.Context) error {
			next, err := b.fetch(ctx, offset)
			if err == nil {
				offset = next
			}
			return err
		})
	}
}

// fetch returns 0 after a quiet request. Ids restart from a random number after a quiet week, so an old offset is unsafe.
func (b *Bot) fetch(ctx context.Context, offset int64) (int64, error) {
	var raw []json.RawMessage
	err := b.api.call(ctx, "getUpdates", map[string]any{
		"offset": offset, "timeout": pollSeconds, "allowed_updates": []string{"message", "message_reaction", "message_reaction_count"},
	}, &raw)
	if err != nil || len(raw) == 0 {
		return 0, err
	}
	var next int64
	batch := make([]store.Update, 0, len(raw))
	for _, payload := range raw {
		var u update
		if err := json.Unmarshal(payload, &u); err != nil {
			// A field of the wrong type still leaves the id readable. Asking again would stop the bridge on this update.
			if u.ID == 0 {
				return offset, fmt.Errorf("update: %w", err)
			}
			slog.ErrorContext(ctx, "telegram: skip an unreadable update", "update", u.ID, "err", err)
			next = max(next, u.ID+1)
			continue
		}
		next = max(next, u.ID+1)
		reaction := u.Reaction
		if reaction == nil {
			reaction = u.Counts
		}
		if reaction != nil {
			batch = append(batch, store.Update{UpdateID: u.ID, ChatID: reaction.Chat.ID, Payload: payload})
			continue
		}
		if u.Message == nil {
			continue
		}
		if u.Message.MigrateTo != 0 {
			if err := b.Store.MoveChat(ctx, u.Message.Chat.ID, u.Message.MigrateTo); err != nil {
				return offset, err
			}
			continue
		}
		batch = append(batch, store.Update{UpdateID: u.ID, ChatID: u.Message.Chat.ID, Album: u.Message.Album, Payload: payload})
	}
	if err := b.Store.SaveUpdates(ctx, batch); err != nil {
		return offset, err
	}
	b.inbox.signal()
	return next, nil
}

// work starts what is due and looks again when a chat gets free, when something arrives or after a tick.
func (b *Bot) work(ctx context.Context, what string, l *lanes, round func(context.Context, *lanes) error) {
	defer l.running.Wait()
	for ctx.Err() == nil {
		b.waitFor(ctx, b.mayDeliver)
		if err := round(ctx, l); err != nil && ctx.Err() == nil {
			slog.ErrorContext(ctx, "telegram: "+what, "err", err)
			pause(ctx, retryDelay(err, 0))
		}
		select {
		case <-ctx.Done():
		case <-l.wake:
		case <-time.After(b.tick):
		}
	}
}

// lanes handles one item per chat at a time, so a slow chat keeps its order and does not hold the others.
type lanes struct {
	wake    chan struct{}
	slots   chan struct{}
	running sync.WaitGroup
	mu      sync.Mutex
	busy    map[int64]bool
}

func newLanes() *lanes {
	return &lanes{wake: make(chan struct{}, 1), slots: make(chan struct{}, chatsAtOnce), busy: map[int64]bool{}}
}

func (l *lanes) signal() {
	select {
	case l.wake <- struct{}{}:
	default:
	}
}

// taken must be read before the queue. A chat that gets free in between would repeat its finished item.
func (l *lanes) taken() map[int64]bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	return maps.Clone(l.busy)
}

func (l *lanes) start(chatID int64, fn func()) {
	l.mu.Lock()
	l.busy[chatID] = true
	l.mu.Unlock()
	l.running.Go(func() {
		l.slots <- struct{}{}
		fn()
		<-l.slots
		l.mu.Lock()
		delete(l.busy, chatID)
		l.mu.Unlock()
		l.signal()
	})
}

// plan decides what to do with a failed row.
func plan(err error, attempts int) store.Delay {
	api, _ := errors.AsType[*APIError](err)
	d := store.Delay{Cause: err.Error(), For: retryDelay(err, attempts)}
	switch {
	case api != nil && (api.Parameters.RetryAfter > 0 || api.Parameters.MigrateTo != 0):
		d.Free = true
	case errors.Is(err, media.ErrBusy):
		d.Free = true
	case api != nil && api.Code == http.StatusForbidden:
		d.GiveUp = true
	default:
		d.GiveUp = attempts+1 >= maxAttempts
	}
	return d
}

func (b *Bot) postURL(l board.Link) string {
	return b.SiteURL + l.Path()
}
