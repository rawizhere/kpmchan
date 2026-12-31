//go:build unix

package web

import (
	"context"
	"fmt"
	"slices"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/a-h/templ"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/rawizhere/pabochan/internal/board"
	"github.com/rawizhere/pabochan/internal/store"
	"github.com/rawizhere/pabochan/internal/store/storetest"
	"github.com/rawizhere/pabochan/internal/web/view"
)

type queryCounter struct{ count atomic.Int64 }

func (q *queryCounter) TraceQueryStart(ctx context.Context, _ *pgx.Conn, _ pgx.TraceQueryStartData) context.Context {
	q.count.Add(1)
	return ctx
}

func (*queryCounter) TraceQueryEnd(context.Context, *pgx.Conn, pgx.TraceQueryEndData) {}

func processCPU() int64 {
	var r syscall.Rusage
	if err := syscall.Getrusage(syscall.RUSAGE_SELF, &r); err != nil {
		panic(err)
	}
	return r.Utime.Nano() + r.Stime.Nano()
}

type workload struct {
	threads, writes int
	quote           bool
	reaction        bool
	bilingual       bool
	boardPage       bool
	cold            bool
	newThread       bool
}

func BenchmarkBusyThread(b *testing.B) {
	benchmarkPages(b, workload{threads: 100, writes: 1})
}

func BenchmarkCacheScenarios(b *testing.B) {
	for _, tc := range []struct {
		name string
		work workload
	}{
		{"Warm100", workload{threads: 100}},
		{"Cold1", workload{threads: 1, cold: true}},
		{"Hot1", workload{threads: 1, writes: 1}},
		{"WriteOnly", workload{writes: 1}},
		{"Quote20", workload{threads: 20, writes: 1, quote: true}},
		{"React20", workload{threads: 20, reaction: true}},
		{"Write10Read20", workload{threads: 20, writes: 10}},
		{"Write20Read20", workload{threads: 20, writes: 20}},
		{"NewThread100", workload{threads: 100, newThread: true}},
		{"Board", workload{writes: 1, boardPage: true}},
		{"Overflow240", workload{threads: 120, writes: 1, bilingual: true}},
	} {
		b.Run(tc.name, func(b *testing.B) { benchmarkPages(b, tc.work) })
	}
}

func benchmarkPages(b *testing.B, w workload) {
	ctx := b.Context()
	var queries queryCounter
	db, dsn := storetest.Open(b, storetest.Relaxed(), func(cfg *pgxpool.Config) { cfg.ConnConfig.Tracer = &queries })
	storetest.Board(b, db, "kpop", func(v *board.Board) { v.ThreadLimit = 120 })
	storetest.SeedThreads(b, dsn)
	newCache := func() fragments {
		return fragments{pageChanges: db.PageChanges, builds: newGate(parallelBuilds, buildQueue)}
	}
	s := Server{Deps: Deps{Store: db}, cache: newCache()}
	size := db.Settings().ThreadTail
	builds := 0
	read := func(ctx context.Context) {
		if w.boardPage {
			_, err := s.fragment(ctx, "board/kpop/1", func(ctx context.Context) (fragment, templ.Component, error) {
				builds++
				page, err := db.BoardPage(ctx, "kpop", 1)
				return fragment{pages: page.Total}, view.Previews(page.Threads, time.UTC), err
			})
			if err != nil {
				b.Fatal(err)
			}
		}
		for i := range w.threads {
			id := int64(1 + 101*i)
			_, err := s.fragment(ctx, fmt.Sprintf("thread/%d/0/%d", id, size), func(ctx context.Context) (fragment, templ.Component, error) {
				builds++
				t, err := db.ThreadPage(ctx, id, 0, size)
				content := view.Posts(t, 0, size, time.UTC)
				return threadFragment(t), content, err
			})
			if err != nil {
				b.Fatal(err)
			}
		}
	}
	en, ru := view.WithLang(ctx, "en"), view.WithLang(ctx, "ru")
	scan := func() {
		read(en)
		if w.bilingual {
			read(ru)
		}
	}
	scan()
	builds = 0
	queries.count.Store(0)
	body := "Привет **мир**!"
	if w.quote {
		body = ">>102 " + body
	}
	var samples []time.Duration
	b.ReportAllocs()
	cpu := processCPU()
	for b.Loop() {
		start := time.Now()
		if w.cold {
			s.cache = newCache()
		}
		for i := range w.writes {
			if _, err := db.CreatePost(ctx, store.NewPost{Board: "kpop", ThreadID: int64(1 + 101*i), Body: body, Actor: []byte("alice"), Poster: []byte("alice")}); err != nil {
				b.Fatal(err)
			}
		}
		if w.newThread {
			if _, err := db.CreatePost(ctx, store.NewPost{Board: "kpop", Body: body, Actor: []byte("alice"), Poster: []byte("alice")}); err != nil {
				b.Fatal(err)
			}
		}
		if w.reaction {
			if err := db.React(ctx, 1, []byte("alice"), board.ReactionChoices[0]); err != nil {
				b.Fatal(err)
			}
		}
		scan()
		samples = append(samples, time.Since(start))
	}
	b.ReportMetric(float64(processCPU()-cpu)/1e6/float64(b.N), "msCPU/op")
	slices.Sort(samples)
	for _, p := range []int{50, 95, 99} {
		b.ReportMetric(float64(samples[(len(samples)*p-1)/100])/1e6, fmt.Sprintf("ms-p%d", p))
	}
	b.ReportMetric(float64(builds)/float64(b.N), "renders/op")
	b.ReportMetric(float64(queries.count.Load())/float64(b.N), "sql/op")
}
