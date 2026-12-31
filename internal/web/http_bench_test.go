package web_test

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/rawizhere/pabochan/internal/board"
	"github.com/rawizhere/pabochan/internal/config"
	"github.com/rawizhere/pabochan/internal/live"
	"github.com/rawizhere/pabochan/internal/media"
	"github.com/rawizhere/pabochan/internal/posting"
	"github.com/rawizhere/pabochan/internal/releases"
	"github.com/rawizhere/pabochan/internal/rooms"
	"github.com/rawizhere/pabochan/internal/store"
	"github.com/rawizhere/pabochan/internal/store/storetest"
	"github.com/rawizhere/pabochan/internal/web"
	"github.com/rawizhere/pabochan/internal/web/view"
)

type sqlCounter struct{ all, renders atomic.Int64 }

func (q *sqlCounter) TraceQueryStart(ctx context.Context, _ *pgx.Conn, d pgx.TraceQueryStartData) context.Context {
	q.all.Add(1)
	if strings.Contains(d.SQL, "CROSS JOIN LATERAL") && strings.Contains(d.SQL, "p.rolls") {
		q.renders.Add(1)
	}
	return ctx
}

func (*sqlCounter) TraceQueryEnd(context.Context, *pgx.Conn, pgx.TraceQueryEndData) {}

func BenchmarkHTTPAfterWrite(b *testing.B) {
	const threads, readers = 100, 8
	thread := func(i int) int64 { return int64(1 + 101*(20+i%threads)) }
	reply := func(i int) int64 { return thread(i) + 1 + int64(i/threads)%100 }
	author := []byte("alice")
	for _, tc := range []struct {
		name  string
		write func(ctx context.Context, db *store.Store, i int) error
	}{
		{"Read", func(context.Context, *store.Store, int) error { return nil }},
		{"Reply", func(ctx context.Context, db *store.Store, i int) error {
			_, err := db.CreatePost(ctx, store.NewPost{Board: "kpop", ThreadID: thread(i), Body: "reply", Actor: author, Poster: author})
			return err
		}},
		{"NewThread", func(ctx context.Context, db *store.Store, _ int) error {
			_, err := db.CreatePost(ctx, store.NewPost{Board: "kpop", Body: "opening", Actor: author, Poster: author})
			return err
		}},
		{"DeletePost", func(ctx context.Context, db *store.Store, i int) error {
			_, err := db.Moderate(ctx, storetest.Admin, reply(i), store.Verdict{Delete: true})
			return err
		}},
		{"LockThread", func(ctx context.Context, db *store.Store, i int) error {
			return db.SetThreadFlags(ctx, storetest.Admin, thread(i), false, i/threads%2 == 0)
		}},
		{"TelegramTopic", func(ctx context.Context, db *store.Store, i int) error {
			return db.SetTopic(ctx, storetest.Admin, store.Topic{ThreadID: thread(i), Board: "kpop", ChatID: -1, TopicID: 1000 + thread(i)}, i/threads%2 == 0)
		}},
		{"DismissReport", func(ctx context.Context, db *store.Store, i int) error {
			return db.DismissReports(ctx, storetest.Admin, reply(i))
		}},
		{"BoardTitle", func(ctx context.Context, db *store.Store, i int) error {
			v, err := db.Board(ctx, "kpop")
			if err != nil {
				return err
			}
			v.Title = fmt.Sprint("title ", i)
			return db.UpdateBoard(ctx, storetest.Admin, v)
		}},
		{"BridgeOptions", func(ctx context.Context, db *store.Store, _ int) error {
			bridge, err := db.Bridge(ctx, "kpop")
			if err != nil {
				return err
			}
			bridge.ShowNames = !bridge.ShowNames
			return db.SetBridgeOptions(ctx, storetest.Admin, "kpop", bridge.BridgeOptions)
		}},
		{"RoomTopics", func(ctx context.Context, db *store.Store, _ int) error {
			bridge, err := db.Bridge(ctx, "kpop")
			if err != nil {
				return err
			}
			bridge.RoomTopics = !bridge.RoomTopics
			return db.SetBridgeOptions(ctx, storetest.Admin, "kpop", bridge.BridgeOptions)
		}},
		{"UploadLimit", func(ctx context.Context, db *store.Store, i int) error {
			settings := db.Settings()
			settings.MaxFileMB = 1 + i%2
			return db.SaveSettings(ctx, storetest.Admin, settings)
		}},
		{"MaskMentions", func(ctx context.Context, db *store.Store, _ int) error {
			settings := db.Settings()
			settings.MaskMentions = !settings.MaskMentions
			return db.SaveSettings(ctx, storetest.Admin, settings)
		}},
	} {
		b.Run(tc.name, func(b *testing.B) {
			ctx := b.Context()
			var queries sqlCounter
			db, dsn := storetest.Open(b, storetest.Relaxed(), func(cfg *pgxpool.Config) { cfg.ConnConfig.Tracer = &queries })
			storetest.Board(b, db, "kpop", func(v *board.Board) { v.ThreadLimit = 200 })
			storetest.SeedThreads(b, dsn)
			linkTopics(b, db)
			page := benchmarkHandler(b, db)
			samples := make([]time.Duration, 0, b.N)
			scan := func() {
				var next atomic.Int64
				var wg sync.WaitGroup
				for range readers {
					wg.Go(func() {
						for i := int(next.Add(1)) - 1; i < threads; i = int(next.Add(1)) - 1 {
							w := httptest.NewRecorder()
							page.ServeHTTP(w, httptest.NewRequest(http.MethodGet, fmt.Sprintf("http://bench.test/kpop/%d", thread(i)), nil))
							if w.Code != http.StatusOK {
								b.Errorf("thread %d: status %d", thread(i), w.Code)
							}
						}
					})
				}
				wg.Wait()
			}
			scan()
			if n := queries.renders.Load(); n != threads {
				b.Fatalf("the first scan counted %d renders of %d threads, check TraceQueryStart", n, threads)
			}
			queries.all.Store(0)
			queries.renders.Store(0)
			b.ReportAllocs()
			i := 0
			for b.Loop() {
				start := time.Now()
				if err := tc.write(ctx, db, i); err != nil {
					b.Fatal(err)
				}
				scan()
				samples = append(samples, time.Since(start))
				i++
			}
			slices.Sort(samples)
			for _, p := range []int{50, 95, 99} {
				b.ReportMetric(float64(samples[(len(samples)*p-1)/100])/1e6, fmt.Sprintf("ms-p%d", p))
			}
			b.ReportMetric(float64(queries.renders.Load())/float64(b.N), "renders/op")
			b.ReportMetric(float64(queries.all.Load())/float64(b.N), "sql/op")
		})
	}
}

func linkTopics(tb testing.TB, db *store.Store) {
	tb.Helper()
	ctx := tb.Context()
	code, err := db.NewLinkCode(ctx, storetest.Admin, "kpop", nil)
	if err != nil {
		tb.Fatal(err)
	}
	if _, err = db.LinkChat(ctx, code, -1, 0, "chat"); err != nil {
		tb.Fatal(err)
	}
	bridge, err := db.Bridge(ctx, "kpop")
	if err != nil {
		tb.Fatal(err)
	}
	bridge.ThreadTopics = true
	if err = db.SetBridgeOptions(ctx, storetest.Admin, "kpop", bridge.BridgeOptions); err != nil {
		tb.Fatal(err)
	}
}

func benchmarkHandler(tb testing.TB, db *store.Store) http.Handler {
	tb.Helper()
	library, err := media.Open(tb.TempDir())
	if err != nil {
		tb.Fatal(err)
	}
	base := &url.URL{Scheme: "http", Host: "bench.test"}
	hub := live.NewHub(view.RenderPost(time.UTC, base.String()))
	tb.Cleanup(hub.Close)
	handler, err := web.New(web.Deps{
		Config: config.Config{SiteName: "bench", BaseURL: base, Secret: strings.Repeat("s", 32), Location: time.UTC},
		Store:  db, Library: library, Hub: hub, Captcha: solved{}, Rooms: rooms.New(db, hub, new(videos)),
		Posting: posting.New(db, library, hub), Releases: releases.New(db, library),
		BotName: func() string { return "" },
	})
	if err != nil {
		tb.Fatal(err)
	}
	return handler
}
