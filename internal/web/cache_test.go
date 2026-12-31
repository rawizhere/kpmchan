package web

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/rawizhere/pabochan/internal/board"
	"github.com/rawizhere/pabochan/internal/store"
	"github.com/rawizhere/pabochan/internal/store/storetest"
	"github.com/rawizhere/pabochan/internal/web/view"

	"github.com/a-h/templ"
)

func TestFragments(t *testing.T) {
	c := fragments{builds: newGate(parallelBuilds, buildQueue)}
	var builds atomic.Int32
	var failure error
	build := func(context.Context) (fragment, templ.Component, error) {
		builds.Add(1)
		return fragment{pages: 3}, templ.Raw("x"), failure
	}
	read := func(changes uint64) {
		if f, err := c.get(t.Context(), "k", changes, build); err != nil || f.pages != 3 || f.size < 1 {
			t.Errorf("fragment %+v, %v", f, err)
		}
	}
	var readers sync.WaitGroup
	for range 50 {
		readers.Go(func() { read(1) })
	}
	readers.Wait()
	if n := builds.Swap(0); n != 1 {
		t.Errorf("%d builds for one version", n)
	}

	// A write in the middle of a build must not leave the old page in the cache.
	_, err := c.get(t.Context(), "slow", 1, func(ctx context.Context) (fragment, templ.Component, error) {
		read(2)
		return build(ctx)
	})
	if err != nil {
		t.Fatal(err)
	}
	builds.Store(0)
	read(2)
	if builds.Load() != 0 {
		t.Error("the late build evicted the new version")
	}
	if _, err := c.get(t.Context(), "slow", 2, build); err != nil || builds.Load() != 1 {
		t.Fatal("the old result survived", err)
	}
	builds.Store(0)

	failure = errors.New("database")
	for range 2 {
		if _, err := c.get(t.Context(), "bad", 2, build); !errors.Is(err, failure) {
			t.Errorf("error %v", err)
		}
	}
	if n := builds.Load(); n != 2 {
		t.Errorf("%d builds, want 2: errors are not cached", n)
	}
}

func TestLateReaderKeepsNewVersion(t *testing.T) {
	c := fragments{builds: newGate(parallelBuilds, buildQueue)}
	for _, version := range []uint64{2, 1, 2} {
		f, err := c.get(t.Context(), "key", version, func(context.Context) (fragment, templ.Component, error) {
			return fragment{pages: int(version)}, templ.Raw("post"), nil
		})
		if err != nil || f.pages != int(version) || c.version != 2 {
			t.Fatalf("read %d, cache %d, pages %d: %v", version, c.version, f.pages, err)
		}
	}
}

func BenchmarkThreadFragment(b *testing.B) {
	thread := board.Thread{ID: 1, Board: "kpop", PostCount: 1000, Posts: make([]board.Post, 1000)}
	for i := range thread.Posts {
		thread.Posts[i] = board.Post{ID: int64(i + 1), ThreadID: 1, Board: "kpop", Body: "Привет **мир**!", ReactionsEnabled: true}
	}
	for _, tc := range []struct {
		name    string
		reserve bool
	}{{"unreserved", false}, {"reserved", true}} {
		b.Run(tc.name, func(b *testing.B) {
			c := fragments{builds: newGate(parallelBuilds, buildQueue)}
			build := func(context.Context) (fragment, templ.Component, error) {
				var f fragment
				if tc.reserve {
					f.size = postsSizeHint(thread.Posts)
				}
				return f, view.Posts(thread, 0, 1000, time.UTC), nil
			}
			b.ReportAllocs()
			var version uint64
			for b.Loop() {
				version++
				if _, err := c.get(b.Context(), "thread", version, build); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

func TestThreadInvalidation(t *testing.T) {
	ctx := t.Context()
	db := storetest.New(t, storetest.Relaxed())
	storetest.Board(t, db, "kpop", nil)
	s := Server{Deps: Deps{Store: db}, cache: fragments{pageChanges: db.PageChanges, builds: newGate(parallelBuilds, buildQueue)}}
	post := func(thread int64, body string) int64 {
		t.Helper()
		id, err := db.CreatePost(ctx, store.NewPost{Board: "kpop", ThreadID: thread, Body: body, Actor: []byte("alice"), Poster: []byte("alice")})
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	a, b, c := post(0, "first"), post(0, "second"), post(0, "third")
	check := func(want ...int64) {
		t.Helper()
		for _, id := range []int64{0, a, b, c} {
			for _, lang := range []string{"en", "ru"} {
				built := false
				_, err := s.fragment(view.WithLang(ctx, lang), fmt.Sprint(id), func(context.Context) (fragment, templ.Component, error) {
					built = true
					var f fragment
					if id != 0 {
						f.thread = &board.Thread{ID: id}
					}
					return f, templ.Raw("page"), nil
				})
				if err != nil || built != slices.Contains(want, id) {
					t.Fatalf("thread %d (%s) built=%v, expected rebuilds %v, error %v", id, lang, built, want, err)
				}
			}
		}
		size := 0
		for _, f := range s.cache.byKey {
			size += f.size
		}
		if s.cache.size != size {
			t.Fatalf("cache counts %d bytes, holds %d", s.cache.size, size)
		}
	}
	check(0, a, b, c)
	reply := post(a, "reply")
	check(0, a)
	post(b, fmt.Sprintf(">>%d", reply))
	check(0, a, b)
	if err := db.React(ctx, reply, []byte("bob"), board.ReactionChoices[0]); err != nil {
		t.Fatal(err)
	}
	post(c, "another reply")
	check(0, a, c)
	post(0, "new thread")
	post(b, "reply after opening")
	check(0, a, b, c)
	for range 65 {
		post(a, "burst")
	}
	check(0, a, b, c)
}

func TestCacheEvictsOnlyEnoughToFit(t *testing.T) {
	c := fragments{byKey: map[string]fragment{}}
	for _, key := range []string{"a", "b", "c", "d", "e"} {
		c.put(key, 0, fragment{size: maxCachedHTML / 4})
	}
	if len(c.byKey) != 4 || c.byKey["e"].size == 0 || c.size != maxCachedHTML {
		t.Fatalf("entries %d, size %d", len(c.byKey), c.size)
	}
	c.put("huge", 0, fragment{size: maxCachedHTML + 1})
	if len(c.byKey) != 4 || c.size != maxCachedHTML {
		t.Fatal("oversized page displaced cached pages")
	}
	c.put("big", 0, fragment{size: maxCachedHTML * 3 / 4})
	if len(c.byKey) != 2 || c.size != maxCachedHTML {
		t.Fatalf("entries %d, size %d", len(c.byKey), c.size)
	}
}

func TestThreadFragmentKeepsPreviewWithoutPosts(t *testing.T) {
	op := board.Post{Body: "Original", Files: []board.File{{ThumbExt: "jpg"}}}
	thread := board.Thread{ID: 1, Posts: []board.Post{op}}
	f := threadFragment(thread)
	if f.thread.Posts != nil || f.description != "Original" || f.image != "/thumb/"+op.Files[0].ThumbName() || len(thread.Posts) != 1 {
		t.Fatalf("cached thread preview: %+v", f)
	}
}
