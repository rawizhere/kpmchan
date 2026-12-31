package web

import (
	"context"
	"strings"
	"sync"
	"time"

	"github.com/a-h/templ"
	"golang.org/x/sync/singleflight"

	"github.com/rawizhere/pabochan/internal/board"
	"github.com/rawizhere/pabochan/internal/store"
	"github.com/rawizhere/pabochan/internal/web/view"
)

const (
	maxCachedHTML = 64 << 20
	buildTimeout  = 10 * time.Second
)

// fragment is the part of a page that is the same for every visitor.
type fragment struct {
	html        templ.Component
	thread      *board.Thread
	description string
	image       string
	pages       int
	size        int
}

// Reserve the repeated markup up front to avoid copying large threads as the buffer grows.
func postsSizeHint(posts []board.Post) int {
	size := 0
	for _, post := range posts {
		size += 1400 + len(post.Body)
		if post.ReactionsEnabled {
			size += 1800
		}
	}
	return size
}

type fragments struct {
	pageChanges func(uint64, uint64) store.PageChanges
	builds      *gate
	mu          sync.Mutex
	version     uint64
	size        int
	byKey       map[string]fragment
	loading     *singleflight.Group
}

// get calls build at most once per key and version. The caller reads the version before it calls get.
func (c *fragments) get(ctx context.Context, key string, now uint64, build func(context.Context) (fragment, templ.Component, error)) (fragment, error) {
	c.mu.Lock()
	if now < c.version {
		c.mu.Unlock()
		stale := fragments{builds: c.builds}
		return stale.get(ctx, key, now, build)
	}
	if c.version != now || c.byKey == nil {
		// A new group keeps readers of the new version away from queries that started before the change.
		c.invalidate(now)
		c.version, c.loading = now, &singleflight.Group{}
	}
	found, ok := c.byKey[key]
	loading := c.loading
	c.mu.Unlock()
	if ok {
		return found, nil
	}
	built, err, _ := loading.Do(key, func() (any, error) {
		// The page may have been finished between the check above and this call.
		if f, ok := c.find(key, now); ok {
			return f, nil
		}
		// Other readers wait for this result too, so it must survive the first one leaving.
		ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), buildTimeout)
		defer cancel()
		leave, err := c.builds.enter(ctx)
		if err != nil {
			return fragment{}, err
		}
		defer leave()
		f, content, err := build(ctx)
		if err != nil {
			return f, err
		}
		var html strings.Builder
		html.Grow(f.size)
		if err := content.Render(ctx, &html); err != nil {
			return f, err
		}
		f.html, f.size = templ.Raw(html.String()), html.Cap()
		c.put(key, now, f)
		return f, nil
	})
	f, _ := built.(fragment)
	return f, err
}

func (c *fragments) invalidate(now uint64) {
	changed := store.PageChanges{AllPages: true}
	if c.pageChanges != nil && len(c.byKey) > 0 {
		changed = c.pageChanges(c.version, now)
	}
	if changed.AllPages {
		c.size, c.byKey = 0, map[string]fragment{}
		return
	}
	for key, f := range c.byKey {
		if f.thread == nil || changed.Threads[f.thread.ID] || changed.Boards[f.thread.Board] {
			c.size -= f.size
			delete(c.byKey, key)
		}
	}
}

func (c *fragments) find(key string, now uint64) (fragment, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	f, ok := c.byKey[key]
	return f, ok && c.version == now
}

func (c *fragments) put(key string, built uint64, f fragment) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.version != built || f.size > maxCachedHTML {
		return
	}
	if c.size+f.size > maxCachedHTML {
		c.evictInMapOrder(f.size)
	}
	c.byKey[key] = f
	c.size += f.size
}

func (c *fragments) evictInMapOrder(size int) {
	for key, old := range c.byKey {
		delete(c.byKey, key)
		c.size -= old.size
		if c.size+size <= maxCachedHTML {
			break
		}
	}
}

func (s *Server) fragment(ctx context.Context, key string, build func(context.Context) (fragment, templ.Component, error)) (fragment, error) {
	return s.cache.get(ctx, view.LangOf(ctx)+"/"+key, s.Store.Changes(), build)
}
