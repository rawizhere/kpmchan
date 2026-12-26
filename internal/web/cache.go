package web

import (
	"context"
	"strings"
	"sync"
	"time"

	"github.com/a-h/templ"
	"golang.org/x/sync/singleflight"

	"github.com/rawizhere/kpmchan/internal/board"
	"github.com/rawizhere/kpmchan/internal/web/view"
)

const (
	maxCachedHTML = 64 << 20
	buildTimeout  = 10 * time.Second
)

// fragment is the part of a page that is the same for every visitor.
type fragment struct {
	html   templ.Component
	thread board.Thread
	pages  int
	size   int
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

// fragments keeps rendered HTML until Store.Changes grows. Readers of a busy thread share one query.
type fragments struct {
	builds  *gate
	mu      sync.Mutex
	version uint64
	size    int
	byKey   map[string]fragment
	loading *singleflight.Group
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
		c.version, c.size, c.byKey, c.loading = now, 0, map[string]fragment{}, &singleflight.Group{}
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
	// shortcut: clear all cached HTML above 64 MB, switch to LRU if hit rate drops
	if c.size+f.size > maxCachedHTML {
		clear(c.byKey)
		c.size = 0
	}
	c.byKey[key] = f
	c.size += f.size
}

func (s *Server) fragment(ctx context.Context, key string, build func(context.Context) (fragment, templ.Component, error)) (fragment, error) {
	return s.cache.get(ctx, view.LangOf(ctx)+"/"+key, s.Store.Changes(), build)
}
