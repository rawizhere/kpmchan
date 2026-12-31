package web

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"maps"
	"math/rand/v2"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/a-h/templ"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/rawizhere/pabochan/internal/board"
	"github.com/rawizhere/pabochan/internal/media"
	"github.com/rawizhere/pabochan/internal/store"
	"github.com/rawizhere/pabochan/internal/store/storetest"
	"github.com/rawizhere/pabochan/internal/web/view"
)

const randomChat = -100

var langs = []string{"en", "ru"}

// cacheWorld compares the cached pages with pages rendered straight from the database.
type cacheWorld struct {
	db     *store.Store
	sql    *pgxpool.Pool
	lib    *media.Library
	server Server
	known  map[int64]bool
	checks int
}

type cacheWriter struct {
	*cacheWorld
	*rand.Rand
	name  string
	alone bool
}

func newCacheWorld(t *testing.T) *cacheWorld {
	t.Helper()
	settings := storetest.Relaxed()
	settings.Reactions, settings.ChatReactions, settings.Polls, settings.Rooms, settings.Releases = true, true, true, true, true
	settings.SimilarBans = false
	db, dsn := storetest.Open(t, settings)
	sql, err := pgxpool.New(t.Context(), dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(sql.Close)
	lib, err := media.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for _, slug := range []string{"kpop", "alt"} {
		storetest.Board(t, db, slug, func(b *board.Board) { b.ThreadLimit = 10 })
	}
	w := &cacheWorld{db: db, sql: sql, lib: lib, known: map[int64]bool{}, server: Server{Deps: Deps{Store: db}}}
	w.server.cache.pageChanges, w.server.cache.builds = db.PageChanges, newGate(parallelBuilds, buildQueue)
	return w
}

func (w *cacheWorld) writer(seed uint64) *cacheWriter {
	return &cacheWriter{cacheWorld: w, Rand: rand.New(rand.NewPCG(seed, 1)), name: fmt.Sprint("w", seed)}
}

func (w *cacheWorld) threadPage(id int64) func(context.Context) (fragment, templ.Component, error) {
	return func(ctx context.Context) (fragment, templ.Component, error) {
		th, err := w.db.ThreadPage(ctx, id, 0, 100)
		return threadFragment(th), view.Posts(th, 0, 100, time.UTC), err
	}
}

func (w *cacheWorld) sharedPages() map[string]func(context.Context) (fragment, templ.Component, error) {
	pages := map[string]func(context.Context) (fragment, templ.Component, error){
		"releases": func(ctx context.Context) (fragment, templ.Component, error) {
			today := board.KoreanToday()
			found, err := w.db.NextReleases(ctx, today, homeReleases)
			return fragment{pages: len(found)}, view.ReleaseCards(found, today, false), err
		},
	}
	for _, slug := range []string{"kpop", "alt", board.All} {
		pages["board/"+slug] = func(ctx context.Context) (fragment, templ.Component, error) {
			page, err := w.db.BoardPage(ctx, slug, 1)
			return fragment{pages: page.Total}, view.Previews(page.Threads, time.UTC), err
		}
		pages["catalog/"+slug] = func(ctx context.Context) (fragment, templ.Component, error) {
			cards, err := w.db.Catalog(ctx, slug, board.CatalogSize)
			return fragment{}, view.Cards(cards, w.db.Boards(), slug == board.All), err
		}
	}
	return pages
}

func pageText(f fragment, html string, err error) string {
	if err != nil {
		return "error: " + err.Error()
	}
	meta, err := json.Marshal([]any{f.thread, f.description, f.image, f.pages})
	if err != nil {
		panic(err)
	}
	return string(meta) + html
}

func (w *cacheWorld) compare(ctx context.Context, key string, build func(context.Context) (fragment, templ.Component, error)) error {
	fresh, content, freshErr := build(ctx)
	for _, lang := range langs {
		ctx := view.WithLang(ctx, lang)
		var want, got strings.Builder
		if freshErr == nil {
			if err := content.Render(ctx, &want); err != nil {
				return err
			}
		}
		cached, err := w.server.fragment(ctx, key, build)
		if err == nil {
			if err := cached.html.Render(ctx, &got); err != nil {
				return err
			}
		}
		w.checks++
		if a, b := pageText(cached, got.String(), err), pageText(fresh, want.String(), freshErr); a != b {
			at := 0
			for at < min(len(a), len(b)) && a[at] == b[at] {
				at++
			}
			from := max(0, at-80)
			return fmt.Errorf("stale %s (%s)\ncached: %.200s\nfresh:  %.200s", key, lang, a[from:], b[from:])
		}
	}
	return nil
}

// check also reads the threads that are gone, their pages must be gone too.
func (w *cacheWorld) check(ctx context.Context) error {
	ids, err := w.ids(ctx, `SELECT id FROM threads`)
	if err != nil {
		return err
	}
	live := map[int64]bool{}
	for _, id := range ids {
		live[id], w.known[id] = true, true
	}
	for id := range w.known {
		if err := w.compare(ctx, fmt.Sprintf("thread/%d", id), w.threadPage(id)); err != nil {
			return err
		}
		if !live[id] {
			delete(w.known, id)
		}
	}
	for key, build := range w.sharedPages() {
		if err := w.compare(ctx, key, build); err != nil {
			return err
		}
	}
	return nil
}

func (w *cacheWorld) ids(ctx context.Context, sql string, args ...any) ([]int64, error) {
	rows, err := w.sql.Query(ctx, sql, args...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[int64])
}

func (w *cacheWorld) exec(ctx context.Context, sql string, args ...any) error {
	_, err := w.sql.Exec(ctx, sql, args...)
	return err
}

// some returns up to n ids in an order that depends only on the seed.
func (w *cacheWriter) some(ctx context.Context, n int, from string) ([]int64, error) {
	ids, err := w.ids(ctx, `SELECT id FROM (SELECT `+from+`) AS found(id) ORDER BY md5(id::text || $1) LIMIT $2`, strconv.Itoa(w.Int()), n)
	if err == nil && len(ids) == 0 {
		err = board.ErrNotFound
	}
	return ids, err
}

func (w *cacheWriter) one(ctx context.Context, from string) (int64, error) {
	ids, err := w.some(ctx, 1, from)
	if err != nil {
		return 0, err
	}
	return ids[0], nil
}

const (
	openThreads = `id FROM threads WHERE archived_at IS NULL AND NOT locked AND board IN ('kpop','alt')`
	openPosts   = `p.id FROM posts p JOIN threads t ON t.id=p.thread_id WHERE t.archived_at IS NULL AND NOT t.locked`
)

func (w *cacheWriter) quotes(ctx context.Context) string {
	body := fmt.Sprintf("text %d", w.IntN(1000))
	ids, _ := w.some(ctx, w.IntN(4), `id FROM posts`)
	for _, id := range ids {
		body += fmt.Sprintf(" >>%d", id)
	}
	return body
}

func (w *cacheWriter) boardOf(ctx context.Context, id int64) (slug string, err error) {
	err = w.sql.QueryRow(ctx, `SELECT board FROM threads WHERE id=$1`, id).Scan(&slug)
	return slug, err
}

func (w *cacheWriter) post(ctx context.Context, n store.NewPost) (int64, error) {
	n.Actor, n.Poster = []byte(fmt.Sprint(w.name, w.IntN(12))), []byte(w.name)
	if n.Body == "" {
		n.Body = w.quotes(ctx)
	}
	if n.ThreadID != 0 {
		slug, err := w.boardOf(ctx, n.ThreadID)
		if err != nil {
			return 0, err
		}
		n.Board = slug
	}
	return w.db.CreatePost(ctx, n)
}

func (w *cacheWriter) reply(ctx context.Context, files ...int64) (int64, error) {
	thread, err := w.one(ctx, openThreads)
	if err != nil {
		return 0, err
	}
	n := store.NewPost{ThreadID: thread}
	for _, id := range files {
		n.Files = append(n.Files, store.Attachment{FileID: id, Name: "x.jpg"})
	}
	return w.post(ctx, n)
}

// newFile is shared by two posts, usually in different threads.
func (w *cacheWriter) newFile(ctx context.Context) (board.File, error) {
	f := board.File{
		SHA256: fmt.Sprintf("%x", sha256.Sum256([]byte(fmt.Sprint(w.name, w.Int())))),
		Kind:   board.KindImage, Ext: "jpg", Size: 1, Width: 10, Height: 10, ThumbExt: "jpg", ThumbWidth: 5, ThumbHeight: 5,
	}
	id, err := w.db.SaveFile(ctx, f, func() error { return nil })
	for range 2 {
		if err == nil {
			_, err = w.reply(ctx, id)
		}
	}
	return f, err
}

// cleanMedia moves posts from a legacy file to its clean copy, which another thread already shows.
func (w *cacheWriter) cleanMedia(ctx context.Context, banned bool) error {
	img := image.NewGray(image.Rect(0, 0, 40, 40))
	for i := range img.Pix {
		img.Pix[i] = uint8(w.IntN(256))
	}
	img.SetGray(0, 0, color.Gray{Y: 1})
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, nil); err != nil {
		return err
	}
	staged, err := w.lib.Stage(ctx, bytes.NewReader(buf.Bytes()), "x.jpg", storetest.Relaxed())
	if err != nil {
		return err
	}
	defer staged.Discard()
	clean, dirty := staged.File, append(buf.Bytes(), "GPS"...)
	clean.Width = 7
	old := clean
	old.SHA256 = fmt.Sprintf("%x", sha256.Sum256(dirty))
	path, err := w.lib.Source(old.SourceName())
	if err != nil {
		return err
	}
	if err = os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	for _, f := range []struct {
		file board.File
		keep func() error
	}{{clean, staged.Keep}, {old, func() error { return os.WriteFile(path, dirty, 0o600) }}} {
		id, err := w.db.SaveFile(ctx, f.file, f.keep)
		if err != nil {
			return err
		}
		if _, err = w.reply(ctx, id); err != nil {
			return err
		}
	}
	if banned {
		if err = w.exec(ctx, `INSERT INTO banned_files (sha256, created_by, fingerprint) VALUES ($1,'root',0)`, old.SHA256); err != nil {
			return err
		}
	}
	if err = w.exec(ctx, `UPDATE files SET clean_after=now() WHERE sha256=$1`, old.SHA256); err != nil {
		return err
	}
	if err = w.warm(ctx); err != nil {
		return err
	}
	return w.db.CleanMedia(ctx, w.lib)
}

// warm fills the cache in the middle of an operation. Writers that share a world only read.
func (w *cacheWriter) warm(ctx context.Context) error {
	ids, err := w.ids(ctx, `SELECT id FROM threads`)
	for _, id := range ids {
		for _, lang := range langs {
			if _, err := w.server.fragment(view.WithLang(ctx, lang), fmt.Sprintf("thread/%d", id), w.threadPage(id)); err != nil && !errors.Is(err, board.ErrNotFound) {
				return err
			}
		}
	}
	return err
}

func (w *cacheWriter) moderate(ctx context.Context, from string, v store.Verdict) error {
	id, err := w.one(ctx, from)
	if err != nil {
		return err
	}
	v.Reason = "test"
	_, err = w.db.Moderate(ctx, storetest.Admin, id, v)
	return err
}

func (w *cacheWriter) link(ctx context.Context, thread *int64) error {
	bridge, err := w.db.Bridge(ctx, "kpop")
	if err == nil && bridge.ChatID != nil {
		if err = w.db.Unlink(ctx, storetest.Admin, "kpop"); err == nil {
			err = w.warm(ctx)
		}
	}
	if err != nil && !errors.Is(err, board.ErrNotFound) {
		return err
	}
	code, err := w.db.NewLinkCode(ctx, storetest.Admin, "kpop", thread)
	if err != nil {
		return err
	}
	if err = w.warm(ctx); err != nil {
		return err
	}
	_, err = w.db.LinkChat(ctx, code, randomChat, 0, "chat")
	return err
}

// chat links the board to a chat unless it already is.
func (w *cacheWriter) chat(ctx context.Context) (store.Bridge, error) {
	bridge, err := w.db.Bridge(ctx, "kpop")
	if errors.Is(err, board.ErrNotFound) || err == nil && bridge.ChatID == nil {
		if err = w.link(ctx, nil); err == nil {
			bridge, err = w.db.Bridge(ctx, "kpop")
		}
	}
	return bridge, err
}

func (w *cacheWriter) options(ctx context.Context, topics bool) error {
	bridge, err := w.chat(ctx)
	if err != nil {
		return err
	}
	bridge.ThreadTopics, bridge.RoomTopics = topics, topics
	return w.db.SetBridgeOptions(ctx, storetest.Admin, "kpop", bridge.BridgeOptions)
}

// topic makes sure that threads may have topics, then links one.
func (w *cacheWriter) topic(ctx context.Context) (store.Topic, error) {
	if err := w.options(ctx, true); err != nil {
		return store.Topic{}, err
	}
	id, err := w.post(ctx, store.NewPost{Board: "kpop"})
	if err != nil {
		return store.Topic{}, err
	}
	if err = w.warm(ctx); err != nil {
		return store.Topic{}, err
	}
	topic := store.Topic{ThreadID: id, Board: "kpop", ChatID: randomChat, TopicID: int64(w.IntN(1 << 30))}
	return topic, w.db.SetTopic(ctx, storetest.Admin, topic, true)
}

func (w *cacheWriter) room(ctx context.Context) (int64, error) {
	return w.post(ctx, store.NewPost{Board: board.RoomsSlug, Subject: "room", Room: &store.NewRoom{MaxSeconds: 600}})
}

// kinds lists every kind of write that changes, or could seem to change, a cached page.
func (w *cacheWriter) kinds() map[string]func(context.Context) error {
	db, admin, host := w.db, storetest.Admin, store.RoomActor{Poster: []byte(w.name)}
	return map[string]func(context.Context) error{
		"reply": func(ctx context.Context) error { _, err := w.reply(ctx); return err },
		"sage": func(ctx context.Context) error {
			id, err := w.one(ctx, openThreads)
			if err != nil {
				return err
			}
			_, err = w.post(ctx, store.NewPost{ThreadID: id, Sage: true})
			return err
		},
		"new thread": func(ctx context.Context) error {
			for range 4 {
				if _, err := w.post(ctx, store.NewPost{Board: []string{"kpop", "alt"}[w.IntN(2)], Subject: "s"}); err != nil {
					return err
				}
			}
			return nil
		},
		"poll thread": func(ctx context.Context) error {
			_, err := w.post(ctx, store.NewPost{Board: "alt", Subject: "poll", Poll: &board.NewPoll{Question: "q", Options: []string{"x", "y"}}})
			return err
		},
		"vote": func(ctx context.Context) error {
			id, err := w.one(ctx, openPosts+` AND EXISTS(SELECT FROM polls WHERE post_id=p.id)`)
			if err != nil {
				return err
			}
			poll, err := db.Poll(ctx, id)
			if err != nil {
				return err
			}
			return db.VotePoll(ctx, id, poll.Options[w.IntN(2)].ID, []byte(fmt.Sprint(w.Int())))
		},
		"react": func(ctx context.Context) error {
			id, err := w.one(ctx, openPosts)
			if err != nil {
				return err
			}
			return db.React(ctx, id, []byte(fmt.Sprint(w.IntN(3))), board.ReactionChoices[w.IntN(3)])
		},
		"delete post": func(ctx context.Context) error {
			return w.moderate(ctx, `id FROM posts WHERE id<>thread_id AND (EXISTS(SELECT FROM post_links WHERE source=id OR target=id) OR random()<0.1)`, store.Verdict{Delete: true})
		},
		"delete thread": func(ctx context.Context) error {
			return w.moderate(ctx, `id FROM threads WHERE board<>'rooms'`, store.Verdict{Delete: true})
		},
		"delete all": func(ctx context.Context) error {
			return w.moderate(ctx, `id FROM posts WHERE actor IS NOT NULL`, store.Verdict{DeleteAll: true, Global: w.IntN(2) == 0})
		},
		"delete own": func(ctx context.Context) error {
			id, err := w.reply(ctx)
			if err != nil {
				return err
			}
			if err = w.warm(ctx); err != nil {
				return err
			}
			_, err = db.DeleteOwn(ctx, id, []byte(w.name))
			return err
		},
		"ban files": func(ctx context.Context) error {
			return w.moderate(ctx, `post_id FROM post_files`, store.Verdict{BanFiles: true})
		},
		"ban and unban": func(ctx context.Context) error {
			if err := w.moderate(ctx, `id FROM posts WHERE actor IS NOT NULL`, store.Verdict{BanFor: time.Hour}); err != nil {
				return err
			}
			bans, err := db.Bans(ctx, []string{"kpop", "alt", board.RoomsSlug})
			for _, b := range bans {
				if err := db.Unban(ctx, admin, b.ID); err != nil {
					return err
				}
			}
			return err
		},
		"report": func(ctx context.Context) error {
			id, err := w.one(ctx, `id FROM posts`)
			if err != nil {
				return err
			}
			if err = db.Report(ctx, id, []byte("r"), "spam"); err != nil {
				return err
			}
			return db.DismissReports(ctx, admin, id)
		},
		"flags": func(ctx context.Context) error {
			id, err := w.one(ctx, `id FROM threads`)
			if err != nil {
				return err
			}
			return db.SetThreadFlags(ctx, admin, id, w.IntN(4) == 0, w.IntN(4) == 0)
		},
		"edit thread": func(ctx context.Context) error {
			id, err := w.one(ctx, `id FROM threads WHERE board<>'rooms'`)
			if err != nil {
				return err
			}
			slug, err := w.boardOf(ctx, id)
			if err != nil {
				return err
			}
			return db.UpdateThreadOP(ctx, admin, slug, id, fmt.Sprint("subject ", w.IntN(1000)), w.quotes(ctx), nil, w.IntN(2) == 0)
		},
		"new file": func(ctx context.Context) error { _, err := w.newFile(ctx); return err },
		"file metadata": func(ctx context.Context) error {
			f, err := w.newFile(ctx)
			if err != nil {
				return err
			}
			if err = w.warm(ctx); err != nil {
				return err
			}
			f.Width = 11
			_, err = db.SaveFile(ctx, f, func() error { return nil })
			return err
		},
		"clean media":        func(ctx context.Context) error { return w.cleanMedia(ctx, false) },
		"clean banned media": func(ctx context.Context) error { return w.cleanMedia(ctx, true) },
		"link chat":          func(ctx context.Context) error { return w.link(ctx, nil) },
		"link chat to thread": func(ctx context.Context) error {
			id, err := w.one(ctx, `id FROM threads WHERE board='kpop' AND archived_at IS NULL AND NOT sticky`)
			if err != nil {
				return err
			}
			return w.link(ctx, &id)
		},
		"link code": func(ctx context.Context) error {
			if _, err := w.chat(ctx); err != nil {
				return err
			}
			if err := db.Unlink(ctx, admin, "kpop"); err != nil {
				return err
			}
			id, err := w.post(ctx, store.NewPost{Board: "kpop"})
			if err != nil {
				return err
			}
			if err = w.warm(ctx); err != nil {
				return err
			}
			_, err = db.NewLinkCode(ctx, admin, "kpop", &id)
			return err
		},
		"unlink": func(ctx context.Context) error {
			if _, err := w.topic(ctx); err != nil {
				return err
			}
			if err := w.warm(ctx); err != nil {
				return err
			}
			return db.Unlink(ctx, admin, "kpop")
		},
		"bridge options": func(ctx context.Context) error { return w.options(ctx, w.IntN(2) == 0) },
		"chat thread": func(ctx context.Context) error {
			bridge, err := w.chat(ctx)
			if err != nil {
				return err
			}
			if bridge.ThreadID != nil {
				if _, err = db.Moderate(ctx, admin, *bridge.ThreadID, store.Verdict{Delete: true, Reason: "test"}); err != nil {
					return err
				}
			}
			// A lower limit lets the new chat thread push others out.
			if err = w.limit(ctx, 11); err != nil {
				return err
			}
			for range 11 {
				if _, err = w.post(ctx, store.NewPost{Board: "kpop"}); err != nil {
					return err
				}
			}
			if err = w.limit(ctx, 10); err != nil {
				return err
			}
			if err = w.warm(ctx); err != nil {
				return err
			}
			_, err = db.ChatThread(ctx, "kpop")
			return err
		},
		"chat post": func(ctx context.Context) error {
			if _, err := w.chat(ctx); err != nil {
				return err
			}
			id, err := db.ChatThread(ctx, "kpop")
			if err != nil {
				return err
			}
			message := int64(1 + w.IntN(1<<30))
			if _, err = w.post(ctx, store.NewPost{ThreadID: id, Telegram: &store.TelegramOrigin{ChatID: randomChat, MessageIDs: []int64{message}}}); err != nil {
				return err
			}
			if err = w.warm(ctx); err != nil {
				return err
			}
			link, err := db.ChatReactions(ctx, randomChat, message, []byte("tg"), map[string]int{board.ReactionChoices[0]: 1})
			if err == nil && link.PostID == 0 {
				return board.ErrNotFound
			}
			return err
		},
		"topic": func(ctx context.Context) error { _, err := w.topic(ctx); return err },
		"break topic": func(ctx context.Context) error {
			topic, err := w.topic(ctx)
			if err != nil {
				return err
			}
			if err = w.warm(ctx); err != nil {
				return err
			}
			_, err = db.BreakTopic(ctx, store.Delivery{ChatID: topic.ChatID, TopicID: topic.TopicID})
			return err
		},
		"room": func(ctx context.Context) error { _, err := w.room(ctx); return err },
		"rename room": func(ctx context.Context) error {
			id, err := w.room(ctx)
			if err != nil {
				return err
			}
			if err = w.warm(ctx); err != nil {
				return err
			}
			return db.UpdateRoom(ctx, id, host, fmt.Sprint("room ", w.IntN(1000)), store.NewRoom{MaxSeconds: 600})
		},
		"archive room": func(ctx context.Context) error {
			id, err := w.room(ctx)
			if err != nil {
				return err
			}
			if err = w.warm(ctx); err != nil {
				return err
			}
			return db.ArchiveRoom(ctx, id, host)
		},
		"idle room": func(ctx context.Context) error {
			id, err := w.room(ctx)
			if err != nil {
				return err
			}
			if err = w.exec(ctx, `WITH old AS (UPDATE rooms SET active_at=now()-interval '90 days' WHERE id=$1)
				UPDATE threads SET bumped_at=now()-interval '90 days' WHERE id=$1`, id); err != nil {
				return err
			}
			if err = w.warm(ctx); err != nil {
				return err
			}
			return db.Expire(ctx)
		},
		"expire": func(ctx context.Context) error {
			ids, err := w.some(ctx, 2, `id FROM threads t WHERE archived_at IS NOT NULL AND board<>'rooms'`)
			if err != nil {
				return err
			}
			if err = w.exec(ctx, `UPDATE threads SET archived_at=now()-interval '8 days' WHERE id=ANY($1)`, ids); err != nil {
				return err
			}
			return db.Expire(ctx)
		},
		"forget authors": func(ctx context.Context) error {
			ids, err := w.some(ctx, 3, `id FROM posts WHERE actor IS NOT NULL`)
			if err != nil {
				return err
			}
			if err = w.exec(ctx, `UPDATE posts SET created_at=now()-interval '8 days' WHERE id=ANY($1)`, ids); err != nil {
				return err
			}
			// New settings drop the pages with the old date, so only Expire is under test.
			if err = w.settings(ctx); err != nil {
				return err
			}
			if err = w.warm(ctx); err != nil {
				return err
			}
			return db.Expire(ctx)
		},
		"settings": w.settings,
		"board": func(ctx context.Context) error {
			b, err := db.Board(ctx, "alt")
			if err != nil {
				return err
			}
			b.Title = fmt.Sprint("alt ", w.IntN(1000))
			return db.UpdateBoard(ctx, admin, b)
		},
		"staff": func(ctx context.Context) error {
			name := fmt.Sprint("s", w.name, w.IntN(1<<30))
			if err := db.CreateAccount(ctx, admin, name, "long password", false); err != nil {
				return err
			}
			staff, err := db.AllStaff(ctx)
			if err != nil {
				return err
			}
			for _, s := range staff {
				if s.Name == name {
					if err = db.SetRole(ctx, admin, s.ID, "kpop", board.Janitor); err == nil {
						err = db.SetPassword(ctx, name, "other password")
					}
					if err == nil {
						err = db.DeleteAccount(ctx, admin, s.ID)
					}
				}
			}
			return err
		},
		"stickers": func(ctx context.Context) error {
			return db.ReplaceStickers(ctx, "pack", []board.Sticker{{ID: fmt.Sprintf("%032x", w.IntN(5)), Pack: "pack", Emoji: "x", TelegramFileID: "f", Width: 1, Height: 1}})
		},
		"releases": w.releases,
	}
}

func (w *cacheWriter) settings(ctx context.Context) error {
	s := w.db.Settings()
	s.MaskMentions = !s.MaskMentions
	return w.db.SaveSettings(ctx, storetest.Admin, s)
}

func (w *cacheWriter) limit(ctx context.Context, threads int) error {
	b, err := w.db.Board(ctx, "kpop")
	if err != nil {
		return err
	}
	b.ThreadLimit = threads
	return w.db.UpdateBoard(ctx, storetest.Admin, b)
}

func (w *cacheWriter) releases(ctx context.Context) error {
	today, id := board.KoreanToday(), int64(1+w.IntN(1<<30))
	steps := []func() error{
		func() error {
			return w.db.SaveReleaseArtists(ctx, []board.ReleaseArtist{{ID: 1, Name: fmt.Sprint("artist ", id)}}, true)
		},
		func() error {
			return w.db.SaveReleasePosts(ctx, []board.ReleasePost{{
				ID: id, Modified: today, SourceURL: "https://example.com", CoverURL: "https://example.com/c", ArtistIDs: []int64{1},
				Releases: []board.Release{{Day: today, Artist: "artist", Kind: "album", Title: fmt.Sprint("title ", id)}},
			}})
		},
		func() error { return w.db.SetReleaseCovers(ctx, []int64{id}, []string{"x"}, []string{"cover.jpg"}) },
		func() error { return w.db.SetReleaseArtists(ctx, storetest.Admin, []int64{1}, nil) },
		func() error { return w.db.SetReleaseArtists(ctx, storetest.Admin, []int64{1}, []int64{1}) },
		func() error { return w.db.DropCancelledReleases(ctx, []int64{}, today) },
	}
	for _, step := range steps {
		if err := step(); err != nil {
			return err
		}
		// Writers that run in parallel compare only at the end.
		if w.alone {
			if err := w.check(ctx); err != nil {
				return err
			}
		}
	}
	return nil
}

func expectedRefusal(err error) bool {
	_, invalid := errors.AsType[board.Invalid](err)
	return invalid || errors.Is(err, board.ErrNotFound) || errors.Is(err, board.ErrForbidden)
}

// PAGE_CACHE_ROUNDS=6 makes over 100 000 comparisons, the default is for CI.
func cacheRounds(t *testing.T, short int) int {
	t.Helper()
	rounds, err := strconv.Atoi(os.Getenv("PAGE_CACHE_ROUNDS"))
	if err != nil {
		return short
	}
	return rounds
}

// Every round runs every kind of write once in a random order and compares all pages after each.
func TestRandomWritesLeaveNoStalePages(t *testing.T) {
	for seed := range uint64(4) {
		t.Run(fmt.Sprint(seed), func(t *testing.T) {
			t.Parallel()
			ctx := t.Context()
			world := newCacheWorld(t)
			w := world.writer(seed)
			w.alone = true
			kinds, done := w.kinds(), map[string]int{}
			names := slices.Sorted(maps.Keys(kinds))
			for range 6 {
				if err := kinds["new thread"](ctx); err != nil {
					t.Fatal(err)
				}
			}
			for round := range cacheRounds(t, 2) {
				w.Shuffle(len(names), func(i, j int) { names[i], names[j] = names[j], names[i] })
				for _, name := range names {
					err := kinds[name](ctx)
					if err == nil {
						done[name]++
					} else if !expectedRefusal(err) {
						t.Fatalf("round %d, %s: %v", round, name, err)
					}
					if err := world.check(ctx); err != nil {
						t.Fatalf("round %d, after %s: %v", round, name, err)
					}
				}
			}
			for _, name := range names {
				if done[name] == 0 {
					t.Errorf("%q never succeeded", name)
				}
			}
			t.Logf("%d comparisons, writes %v", world.checks, done)
		})
	}
}

// Writers and readers race, then the quiet cache must match the database.
func TestParallelWritesLeaveNoStalePages(t *testing.T) {
	ctx := t.Context()
	world := newCacheWorld(t)
	var writers []*cacheWriter
	for seed := range uint64(3) {
		writers = append(writers, world.writer(100+seed))
	}
	for range 5 {
		if err := writers[0].kinds()["new thread"](ctx); err != nil {
			t.Fatal(err)
		}
	}
	names := slices.Sorted(maps.Keys(writers[0].kinds()))
	for round := range cacheRounds(t, 10) {
		var writing, reading sync.WaitGroup
		stop := make(chan struct{})
		for i, w := range writers {
			writing.Go(func() {
				kinds := w.kinds()
				for range 6 {
					name := names[w.IntN(len(names))]
					if err := kinds[name](ctx); err != nil && !expectedRefusal(err) {
						t.Logf("round %d, writer %d, %s: %v", round, i, name, err)
					}
				}
			})
			reading.Go(func() {
				reader := world.writer(uint64(200 + i))
				for {
					select {
					case <-stop:
						return
					default:
						if err := reader.warm(ctx); err != nil {
							t.Error(err)
							return
						}
					}
				}
			})
		}
		writing.Wait()
		close(stop)
		reading.Wait()
		if err := world.check(ctx); err != nil {
			t.Fatalf("round %d: %v", round, err)
		}
	}
}
