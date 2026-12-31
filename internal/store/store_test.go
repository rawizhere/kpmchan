package store_test

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/rawizhere/pabochan/internal/board"
	"github.com/rawizhere/pabochan/internal/store"
	"github.com/rawizhere/pabochan/internal/store/storetest"
)

var (
	ctx   = context.Background()
	alice = []byte("alice")
	bob   = []byte("bob")
)

func post(t *testing.T, s *store.Store, n store.NewPost) int64 {
	t.Helper()
	if n.Actor == nil {
		n.Actor = alice
	}
	if n.Poster == nil {
		n.Poster = n.Actor
	}
	if n.Board == "" {
		n.Board = "kpop"
	}
	if n.ThreadID == 0 && n.Subject == "" {
		n.Subject = "subject"
	}
	if err := s.GrantPass(ctx, n.Poster); err != nil {
		t.Fatal(err)
	}
	id, err := s.CreatePost(ctx, n)
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func thread(t *testing.T, s *store.Store, id int64) board.Thread {
	t.Helper()
	th, err := s.ThreadPage(ctx, id, 0, 1000)
	if err != nil {
		t.Fatal(err)
	}
	return th
}

func sqlExec(t *testing.T, dsn, sql string, args ...any) {
	t.Helper()
	conn, err := pgx.Connect(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.Close(ctx) }()
	if _, err := conn.Exec(ctx, sql, args...); err != nil {
		t.Fatal(err)
	}
}

func saveFile(t *testing.T, s *store.Store, letter string) int64 {
	t.Helper()
	id, err := s.SaveFile(ctx, testFile(letter), func() error { return nil })
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func testFile(letter string) board.File {
	return board.File{SHA256: strings.Repeat(letter, 64), Kind: board.KindImage, Ext: "jpg", Size: 1, Width: 1, Height: 1, ThumbExt: "jpg", ThumbWidth: 1, ThumbHeight: 1}
}

func TestThreadWithLinks(t *testing.T) {
	s := storetest.New(t, storetest.Relaxed())
	storetest.Board(t, s, "kpop", nil)
	op := post(t, s, store.NewPost{Body: "hello", Files: []store.Attachment{{FileID: saveFile(t, s, "a"), Name: "a.jpg", Spoiler: true}}})
	own := post(t, s, store.NewPost{ThreadID: op, Body: ">>1 >>999\n/roll 1-6"})
	other := post(t, s, store.NewPost{ThreadID: op, Body: "hi", Actor: bob})

	th := thread(t, s, op)
	if len(th.Posts) != 3 || th.PostCount != 3 || th.FileCount != 1 {
		t.Fatalf("thread: %+v", th)
	}
	first, reply := th.Posts[0], th.Posts[1]
	if len(first.Files) != 1 || !first.Files[0].Spoiler || first.Files[0].Name != "a.jpg" {
		t.Errorf("files: %+v", first.Files)
	}
	if len(first.Replies) != 1 || first.Replies[0].PostID != own {
		t.Errorf("replies: %+v", first.Replies)
	}
	if len(reply.Links) != 1 || len(reply.Rolls) != 1 || !reply.ByOP {
		t.Errorf("reply: %+v", reply)
	}
	if th.Posts[2].ByOP || th.Posts[2].ID != other {
		t.Errorf("other: %+v", th.Posts[2])
	}
	page, err := s.BoardPage(ctx, board.All, 1)
	if err != nil || len(page.Threads) != 1 || len(page.Threads[0].Posts) != 3 {
		t.Errorf("page: %+v, %v", page, err)
	}
	if _, err := s.BoardPage(ctx, "kpop", 2); !errors.Is(err, board.ErrNotFound) {
		t.Errorf("page 2: %v", err)
	}
}

func TestRatesAndCredits(t *testing.T) {
	settings := board.DefaultSettings()
	settings.PassCredits = 20
	s := storetest.New(t, settings)
	storetest.Board(t, s, "kpop", nil)
	n := store.NewPost{Board: "kpop", Subject: "s", Body: "b", Actor: alice, Poster: alice}
	if _, err := s.CreatePost(ctx, n); !errors.Is(err, board.ErrCaptchaNeeded) {
		t.Fatalf("without a captcha: %v", err)
	}
	id := post(t, s, n)
	_, err := s.CreatePost(ctx, n)
	if fast, ok := errors.AsType[board.TooFast](err); !ok || fast.Wait > time.Minute || fast.Wait < 30*time.Second {
		t.Errorf("second thread: %v", err)
	}
	n.ThreadID = id
	if _, err := s.CreatePost(ctx, n); err != nil {
		t.Errorf("a reply has its own timer: %v", err)
	}
	if ok, err := s.HasPass(ctx, alice, true); ok || err != nil {
		t.Errorf("9 credits must not pay for a thread: %v %v", ok, err)
	}
	if ok, _ := s.HasPass(ctx, alice, false); !ok {
		t.Error("9 credits must pay for a reply")
	}
}

func TestBumpAndSage(t *testing.T) {
	s := storetest.New(t, storetest.Relaxed())
	storetest.Board(t, s, "kpop", func(b *board.Board) { b.BumpLimit = 10 })
	order := func() []int64 {
		page, err := s.BoardPage(ctx, "kpop", 1)
		if err != nil {
			t.Fatal(err)
		}
		var ids []int64
		for _, th := range page.Threads {
			ids = append(ids, th.ID)
		}
		return ids
	}
	first, second := post(t, s, store.NewPost{Body: "1"}), post(t, s, store.NewPost{Body: "2"})
	post(t, s, store.NewPost{ThreadID: first, Body: "x", Sage: true})
	if got := order(); !slices.Equal(got, []int64{second, first}) {
		t.Errorf("sage bumped: %v", got)
	}
	bump := post(t, s, store.NewPost{ThreadID: first, Body: "x"})
	if got := order(); !slices.Equal(got, []int64{first, second}) {
		t.Errorf("reply did not bump: %v", got)
	}
	if _, err := s.DeleteOwn(ctx, bump, alice); err != nil {
		t.Fatal(err)
	}
	if got := order(); !slices.Equal(got, []int64{second, first}) {
		t.Errorf("a deleted reply keeps its bump: %v", got)
	}
	for range 10 {
		post(t, s, store.NewPost{ThreadID: first, Body: "x"})
	}
	post(t, s, store.NewPost{ThreadID: second, Body: "x"})
	post(t, s, store.NewPost{ThreadID: first, Body: "over the limit"})
	if got := order(); !slices.Equal(got, []int64{second, first}) {
		t.Errorf("bump limit: %v", got)
	}
	if err := s.SetThreadFlags(ctx, storetest.Admin, first, true, false); err != nil {
		t.Fatal(err)
	}
	if got := order(); !slices.Equal(got, []int64{first, second}) {
		t.Errorf("sticky: %v", got)
	}
	code, err := s.NewLinkCode(ctx, storetest.Admin, "kpop", &first)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.LinkChat(ctx, code, -1, 0, "chat"); err != nil {
		t.Fatal(err)
	}
	if err := s.SetThreadFlags(ctx, storetest.Admin, first, false, false); err != nil {
		t.Fatal(err)
	}
	post(t, s, store.NewPost{ThreadID: second, Body: "x"})
	post(t, s, store.NewPost{ThreadID: first, Body: "chat thread over the limit 1"})
	last := post(t, s, store.NewPost{ThreadID: first, Body: "chat thread over the limit 2"})
	if got := order(); !slices.Equal(got, []int64{first, second}) {
		t.Errorf("linked thread stopped bumping at limit: %v", got)
	}
	if _, err := s.DeleteOwn(ctx, last, alice); err != nil {
		t.Fatal(err)
	}
	if got := order(); !slices.Equal(got, []int64{first, second}) {
		t.Errorf("linked thread recount after delete: %v", got)
	}
	post(t, s, store.NewPost{ThreadID: second, Body: "x"})
	post(t, s, store.NewPost{ThreadID: first, Body: "sage over the limit", Sage: true})
	if got := order(); !slices.Equal(got, []int64{second, first}) {
		t.Errorf("linked thread sage bumped: %v", got)
	}
}

func TestOverflowGoesToArchive(t *testing.T) {
	s, dsn := storetest.Open(t, storetest.Relaxed())
	storetest.Board(t, s, "kpop", func(b *board.Board) { b.ThreadLimit = 10 })
	linked, first := post(t, s, store.NewPost{Body: "0"}), post(t, s, store.NewPost{Body: "1"})
	code, err := s.NewLinkCode(ctx, storetest.Admin, "kpop", &linked)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.LinkChat(ctx, code, -1, 0, "chat"); err != nil {
		t.Fatal(err)
	}
	if err := s.SetThreadFlags(ctx, storetest.Admin, linked, false, false); err != nil {
		t.Fatal(err)
	}
	for range 10 {
		post(t, s, store.NewPost{Body: "x"})
	}
	if thread(t, s, linked).ArchivedAt != nil {
		t.Error("the thread of the chat is archived")
	}
	if thread(t, s, first).ArchivedAt == nil {
		t.Fatal("the oldest thread is not archived")
	}
	_, err = s.CreatePost(ctx, store.NewPost{Board: "kpop", ThreadID: first, Body: "x", Actor: alice, Poster: alice})
	if _, ok := errors.AsType[board.Invalid](err); !ok {
		t.Errorf("reply to the archive: %v", err)
	}
	sqlExec(t, dsn, `UPDATE threads SET archived_at = now() - interval '8 days' WHERE id = $1`, first)
	sqlExec(t, dsn, `UPDATE posts SET created_at = now() - interval '8 days'`)
	if err := s.Expire(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ThreadInfo(ctx, first); !errors.Is(err, board.ErrNotFound) {
		t.Errorf("old archive: %v", err)
	}
	_, err = s.Moderate(ctx, storetest.Admin, first+1, store.Verdict{BanFor: time.Hour, Reason: "x"})
	if _, ok := errors.AsType[board.Invalid](err); !ok {
		t.Errorf("author data must be erased: %v", err)
	}
}

func TestThreadPages(t *testing.T) {
	const size = 3
	s := storetest.New(t, storetest.Relaxed())
	storetest.Board(t, s, "kpop", nil)
	ids := []int64{post(t, s, store.NewPost{Body: "op"})}
	for range 8 {
		ids = append(ids, post(t, s, store.NewPost{ThreadID: ids[0], Body: "x"}))
	}
	for number, want := range [][]int64{{0, 6, 7, 8}, {0, 1, 2, 3}, {0, 4, 5, 6}, {0, 7, 8}} {
		th, err := s.ThreadPage(ctx, ids[0], number, size)
		if err != nil || th.Pages(size) != 3 || th.Replies() != 8 {
			t.Fatalf("page %d: %+v, %v", number, th, err)
		}
		var got []int64
		for _, p := range th.Posts {
			got = append(got, p.ID-ids[0])
		}
		if !slices.Equal(got, want) {
			t.Errorf("page %d: %v, want %v", number, got, want)
		}
	}
	for _, number := range []int{-1, 4} {
		if _, err := s.ThreadPage(ctx, ids[0], number, size); !errors.Is(err, board.ErrNotFound) {
			t.Errorf("page %d: %v", number, err)
		}
	}
	for i, id := range ids {
		number, err := s.PageOf(ctx, ids[0], id, size)
		if err != nil {
			t.Fatal(err)
		}
		th, err := s.ThreadPage(ctx, ids[0], number, size)
		if err != nil || !slices.ContainsFunc(th.Posts, func(p board.Post) bool { return p.ID == id }) {
			t.Errorf("reply %d is not on page %d: %v", i, number, err)
		}
	}
	if _, err := s.PageOf(ctx, ids[0], 999, size); !errors.Is(err, board.ErrNotFound) {
		t.Errorf("a missing post: %v", err)
	}
	next, err := s.PostsAfter(ctx, ids[0], ids[2], 2)
	if err != nil || len(next) != 2 || next[0].ID != ids[3] || next[1].ID != ids[4] {
		t.Errorf("posts after: %+v, %v", next, err)
	}
}

func TestBans(t *testing.T) {
	s := storetest.New(t, storetest.Relaxed())
	storetest.Board(t, s, "kpop", nil)
	storetest.Board(t, s, "talk", nil)
	moderator := &board.Staff{ID: 1, Name: "mod", Roles: map[string]board.Role{"kpop": board.Moderator}}
	janitor := &board.Staff{ID: 2, Name: "jan", Roles: map[string]board.Role{"kpop": board.Janitor}}
	op := post(t, s, store.NewPost{Body: "1", Actor: bob})
	spam := post(t, s, store.NewPost{ThreadID: op, Body: "spam"})
	elsewhere := post(t, s, store.NewPost{Board: "talk", Body: "spam"})
	verdict := store.Verdict{DeleteAll: true, BanFor: time.Hour, Reason: "спам"}

	if _, err := s.Moderate(ctx, janitor, spam, verdict); !errors.Is(err, board.ErrForbidden) {
		t.Errorf("janitor bans: %v", err)
	}
	removed, err := s.Moderate(ctx, moderator, spam, verdict)
	if err != nil || !slices.Equal(removed, []store.Removed{{PostID: spam, ThreadID: op}}) {
		t.Fatalf("removed %v, %v", removed, err)
	}
	if got := thread(t, s, op).PostCount; got != 1 {
		t.Errorf("post count %d", got)
	}
	if banned, ok := errors.AsType[board.Banned](s.CheckBan(ctx, alice, "kpop")); !ok || banned.Ban.Reason != "спам" {
		t.Error("the ban does not work")
	}
	if err := s.CheckBan(ctx, alice, "talk"); err != nil {
		t.Errorf("a board ban leaked: %v", err)
	}
	if _, err := s.Moderate(ctx, moderator, elsewhere, store.Verdict{Delete: true}); !errors.Is(err, board.ErrForbidden) {
		t.Errorf("moderator of another board: %v", err)
	}
	if _, err := s.Moderate(ctx, storetest.Admin, elsewhere, store.Verdict{BanFor: time.Hour, Global: true, Reason: "x"}); err != nil {
		t.Fatal(err)
	}
	if err := s.CheckBan(ctx, alice, "talk"); err == nil {
		t.Error("the global ban does not work")
	}
	bans, err := s.Bans(ctx, moderator.BoardsWith(board.Moderator))
	if err != nil || len(bans) != 1 {
		t.Fatalf("moderator sees %v, %v", bans, err)
	}
	if err := s.Unban(ctx, moderator, bans[0].ID); err != nil {
		t.Error(err)
	}
	all, err := s.Bans(ctx, storetest.Admin.BoardsWith(board.Moderator))
	if err != nil || len(all) != 1 {
		t.Fatalf("admin sees %v, %v", all, err)
	}
	if err := s.Unban(ctx, moderator, all[0].ID); !errors.Is(err, board.ErrForbidden) {
		t.Errorf("moderator lifts a global ban: %v", err)
	}
}

func TestCatalogUsesFirstRemainingFile(t *testing.T) {
	s := storetest.New(t, storetest.Relaxed())
	storetest.Board(t, s, "kpop", nil)
	files := []store.Attachment{
		{FileID: saveFile(t, s, "a"), Name: "first.jpg", Spoiler: true},
		{FileID: saveFile(t, s, "b"), Name: "second.jpg"},
	}
	duplicate := post(t, s, store.NewPost{Body: "copy", Files: files[:1]})
	id := post(t, s, store.NewPost{Body: "album", Files: files})
	check := func(want store.Attachment) {
		t.Helper()
		cards, err := s.Catalog(ctx, "kpop", 1)
		if err != nil || len(cards) != 1 || cards[0].ID != id {
			t.Fatalf("catalog: %+v, %v", cards, err)
		}
		cover := cards[0].Cover
		if cover == nil || cover.ID != want.FileID || cover.Spoiler != want.Spoiler {
			t.Fatalf("cover: %+v, want %+v", cover, want)
		}
	}
	check(files[0])
	if _, err := s.Moderate(ctx, storetest.Admin, duplicate, store.Verdict{Delete: true, BanFiles: true}); err != nil {
		t.Fatal(err)
	}
	check(files[1])
}

func TestBannedFileDisappears(t *testing.T) {
	s := storetest.New(t, storetest.Relaxed())
	storetest.Board(t, s, "kpop", nil)
	file := []store.Attachment{{FileID: saveFile(t, s, "a"), Name: "a.jpg"}}
	first := post(t, s, store.NewPost{Body: "1", Files: file})
	second := post(t, s, store.NewPost{Body: "2", Files: file})
	if _, err := s.Moderate(ctx, storetest.Admin, first, store.Verdict{Delete: true, BanFiles: true}); err != nil {
		t.Fatal(err)
	}
	if th := thread(t, s, second); th.FileCount != 0 || len(th.Posts[0].Files) != 0 {
		t.Errorf("the copy is still there: %+v", th)
	}
	if _, err := s.CreatePost(ctx, store.NewPost{Board: "kpop", Subject: "s", Files: file, Staff: storetest.Admin}); err == nil {
		t.Fatal("reattached banned file")
	}
	if err := s.UpdateThreadOP(ctx, storetest.Admin, "kpop", second, "s", "2", &file[0], false); err == nil {
		t.Fatal("banned cover accepted")
	}
	var dropped []string
	err := s.DropUnusedFiles(ctx, func(f board.File) error { dropped = append(dropped, f.SHA256[:1]); return nil })
	if err != nil || !slices.Equal(dropped, []string{"a"}) {
		t.Errorf("dropped %v, %v", dropped, err)
	}
	if _, err := s.SaveFile(ctx, testFile("a"), func() error { return nil }); err == nil {
		t.Error("the file came back")
	}
}

func TestUnusedFilesWaitAnHour(t *testing.T) {
	s, dsn := storetest.Open(t, storetest.Relaxed())
	storetest.Board(t, s, "kpop", nil)
	used, unused := saveFile(t, s, "a"), saveFile(t, s, "b")
	saveFile(t, s, "c")
	post(t, s, store.NewPost{Body: "1", Files: []store.Attachment{{FileID: used, Name: "a.jpg"}}})
	sqlExec(t, dsn, `UPDATE files SET touched_at = now() - interval '2 hours' WHERE id IN ($1, $2)`, used, unused)
	var dropped []int64
	if err := s.DropUnusedFiles(ctx, func(f board.File) error { dropped = append(dropped, f.ID); return nil }); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(dropped, []int64{unused}) {
		t.Errorf("dropped %v", dropped)
	}
}

func TestDeleteOwn(t *testing.T) {
	s, dsn := storetest.Open(t, storetest.Relaxed())
	storetest.Board(t, s, "kpop", nil)
	op := post(t, s, store.NewPost{Body: "1"})
	reply := post(t, s, store.NewPost{ThreadID: op, Body: "2", Actor: bob})
	refuse := func(id int64, who []byte) {
		t.Helper()
		if _, err := s.DeleteOwn(ctx, id, who); err == nil {
			t.Errorf("%s deleted %d", who, id)
		}
	}
	refuse(reply, alice)
	refuse(reply, nil)
	refuse(op, alice)
	sqlExec(t, dsn, `UPDATE posts SET created_at = now() - interval '2 hours' WHERE id = $1`, reply)
	refuse(reply, bob)
}

func TestStaffAccounts(t *testing.T) {
	s := storetest.New(t, storetest.Relaxed())
	storetest.Board(t, s, "kpop", nil)
	const password = "correct horse battery"
	if err := s.CreateAccount(ctx, nil, "mina", password, false); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Login(ctx, "mina", "wrong"); !errors.Is(err, board.ErrForbidden) {
		t.Errorf("wrong password: %v", err)
	}
	if _, err := s.Login(ctx, "nobody", password); !errors.Is(err, board.ErrForbidden) {
		t.Errorf("unknown name: %v", err)
	}
	token, err := s.Login(ctx, "mina", password)
	if err != nil {
		t.Fatal(err)
	}
	mina, err := s.StaffByToken(ctx, token)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.SetRole(ctx, storetest.Admin, mina.ID, "kpop", board.Moderator); err != nil {
		t.Fatal(err)
	}
	if mina, err = s.StaffByToken(ctx, token); err != nil || mina.RoleOn("kpop") != board.Moderator {
		t.Errorf("role: %+v, %v", mina, err)
	}
	if err := s.SetPassword(ctx, "mina", password+"!"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.StaffByToken(ctx, token); !errors.Is(err, board.ErrNotFound) {
		t.Errorf("a session outlived the password: %v", err)
	}
}

func TestStaffOnlyBoardIsHidden(t *testing.T) {
	s := storetest.New(t, storetest.Relaxed())
	storetest.Board(t, s, "kpop", nil)
	storetest.Board(t, s, "mods", func(b *board.Board) { b.StaffOnly = true })
	open := post(t, s, store.NewPost{Body: "1"})
	secret := post(t, s, store.NewPost{Board: "mods", Body: ">>1 look", Staff: storetest.Admin})
	if got := thread(t, s, open).Posts[0].Replies; len(got) != 0 {
		t.Errorf("a public post shows a hidden reply: %v", got)
	}
	leak := post(t, s, store.NewPost{ThreadID: open, Body: ">>2"})
	p, err := s.Post(ctx, leak)
	if err != nil || len(p.Links) != 0 {
		t.Errorf("a link to a hidden post %d: %v, %v", secret, p.Links, err)
	}
	page, err := s.BoardPage(ctx, board.All, 1)
	if err != nil || len(page.Threads) != 1 {
		t.Errorf("all: %+v, %v", page, err)
	}
	_, err = s.CreatePost(ctx, store.NewPost{Board: "mods", Subject: "s", Body: "b", Actor: bob, Poster: bob})
	if !errors.Is(err, board.ErrNotFound) {
		t.Errorf("visitor posts to a hidden board: %v", err)
	}
}

func TestReports(t *testing.T) {
	s := storetest.New(t, storetest.Relaxed())
	storetest.Board(t, s, "kpop", nil)
	id := post(t, s, store.NewPost{Body: "1"})
	for _, who := range [][]byte{alice, bob, bob} {
		if err := s.Report(ctx, id, who, "спам"); err != nil {
			t.Fatal(err)
		}
	}
	reports, err := s.Reports(ctx, nil)
	if err != nil || len(reports) != 1 || len(reports[0].Reasons) != 2 {
		t.Fatalf("reports %+v, %v", reports, err)
	}
	if other, _ := s.Reports(ctx, []string{"talk"}); len(other) != 0 {
		t.Error("reports leaked to another board")
	}
	if err := s.DismissReports(ctx, storetest.Admin, id); err != nil {
		t.Fatal(err)
	}
	if reports, _ = s.Reports(ctx, nil); len(reports) != 0 {
		t.Error("reports are still there")
	}
	if entries, err := s.ModLog(ctx, nil); err != nil || entries[0].Action != "Reports dismissed" {
		t.Errorf("log %+v, %v", entries, err)
	}
}

func TestSettings(t *testing.T) {
	s, dsn := storetest.Open(t, board.DefaultSettings())
	storetest.Board(t, s, "kpop", nil)
	next := s.Settings()
	next.Posting, next.MaxFileMB = false, 7
	if err := s.SaveSettings(ctx, storetest.Admin, next); err != nil {
		t.Fatal(err)
	}
	entries, err := s.ModLog(ctx, nil)
	if err != nil || entries[0].Detail != "max_file_mb: 40 → 7, posting: true → false" {
		t.Errorf("log %+v, %v", entries[0], err)
	}
	n := store.NewPost{Board: "kpop", Subject: "s", Body: "b", Actor: alice, Poster: alice}
	if _, ok := errors.AsType[board.Invalid](func() error { _, err := s.CreatePost(ctx, n); return err }()); !ok {
		t.Error("a visitor posted while posting is closed")
	}
	n.Staff = storetest.Admin
	if _, err := s.CreatePost(ctx, n); err != nil {
		t.Errorf("staff: %v", err)
	}

	sqlExec(t, dsn, `UPDATE settings SET data = data - 'live'`)
	again, err := store.Open(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer again.Close()
	if got := again.Settings(); got != next {
		t.Errorf("after a restart: %+v", got)
	}
	next.ImageQuality = 5
	if _, ok := errors.AsType[board.Invalid](s.SaveSettings(ctx, storetest.Admin, next)); !ok {
		t.Error("bad quality was accepted")
	}
}

// A post is deleted while its copy is being recorded. The copy must always end up queued for removal.
func TestDeleteDuringDelivery(t *testing.T) {
	s := storetest.New(t, storetest.Relaxed())
	storetest.Board(t, s, "kpop", nil)
	code, err := s.NewLinkCode(ctx, storetest.Admin, "kpop", nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.LinkChat(ctx, code, -1, 0, "chat"); err != nil {
		t.Fatal(err)
	}
	op, err := s.ChatThread(ctx, "kpop")
	if err != nil {
		t.Fatal(err)
	}
	for i := range 40 {
		id := post(t, s, store.NewPost{ThreadID: op, Body: "x"})
		message := int64(1000 + 3*i)
		done := make(chan error, 1)
		go func() {
			_, err := s.PartSent(ctx, store.Delivery{ChatID: -1, PostID: &id}, []int64{message, message + 1, message + 2})
			done <- err
		}()
		if _, err := s.Moderate(ctx, storetest.Admin, id, store.Verdict{Delete: true}); err != nil {
			t.Fatal(err)
		}
		if err := <-done; err != nil {
			t.Fatal(err)
		}
	}
	// The queue holds one removal for every copy.
	if q, err := s.TelegramQueue(ctx); err != nil || q.Waiting != 120 {
		t.Errorf("waiting %d, want 120, %v", q.Waiting, err)
	}
}

func TestEditOpeningPost(t *testing.T) {
	s := storetest.New(t, storetest.Relaxed())
	storetest.Board(t, s, "kpop", nil)
	a := post(t, s, store.NewPost{Body: "a"})
	b := post(t, s, store.NewPost{Body: "b"})
	id := post(t, s, store.NewPost{Body: fmt.Sprintf(">>%d\n/roll 1-6", a)})
	read := func(id int64) board.Post {
		t.Helper()
		p, err := s.Post(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	before := read(id)
	edit := func(body string, att *store.Attachment, remove bool) error {
		return s.UpdateThreadOP(ctx, storetest.Admin, "kpop", id, "edited", body, att, remove)
	}
	if err := edit(fmt.Sprintf("/roll 10-15\n>>%d\n/roll 1-6", b), nil, false); err != nil {
		t.Fatal(err)
	}
	p := read(id)
	if len(p.Links) != 1 || p.Links[b].PostID != b || len(read(a).Replies) != 0 || len(read(b).Replies) != 1 {
		t.Fatalf("links %+v", p.Links)
	}
	if len(p.Rolls) != 2 || p.Rolls[0] < 10 || p.Rolls[0] > 15 || p.Rolls[1] != before.Rolls[0] {
		t.Fatalf("rolls %v", p.Rolls)
	}
	if err := edit("", &store.Attachment{FileID: saveFile(t, s, "a"), Name: "a.jpg"}, false); err != nil {
		t.Fatal(err)
	}
	if err := edit("", nil, false); err != nil {
		t.Fatal(err)
	}
	version := s.Changes()
	if _, ok := errors.AsType[board.Invalid](edit("", nil, true)); !ok {
		t.Fatal("empty opening post accepted")
	}
	if s.Changes() != version || len(read(id).Files) != 1 || len(read(b).Replies) != 0 || len(read(id).Rolls) != 0 {
		t.Fatal("inconsistent edit or rollback")
	}
}

func TestMaskedMentions(t *testing.T) {
	s := storetest.New(t, storetest.Relaxed())
	storetest.Board(t, s, "kpop", nil)
	settings := s.Settings()
	settings.MaskMentions = false
	if err := s.SaveSettings(ctx, storetest.Admin, settings); err != nil {
		t.Fatal(err)
	}
	const body = "текст (@alice_name), @A123!\n**@bob321** test@example.com https://example.com/@public @ab…e"
	id := post(t, s, store.NewPost{Subject: "@theme", Body: body, Author: "@writer", Telegram: &store.TelegramOrigin{ChatID: 42, MessageIDs: []int64{1}}})
	if p, err := s.Post(ctx, id); err != nil || p.Body != body {
		t.Fatalf("disabled: %+v %v", p, err)
	}
	settings.MaskMentions = true
	if err := s.SaveSettings(ctx, storetest.Admin, settings); err != nil {
		t.Fatal(err)
	}
	const want = "текст (@al*******e), @A1*3!\n**@bo***1** test@example.com https://example.com/@public @ab…e"
	p, err := s.Post(ctx, id)
	if err != nil || p.Body != want || p.Author != "@wr***r" {
		t.Fatalf("post: %+v %v", p, err)
	}
	th, err := s.ThreadPage(ctx, id, 0, 10)
	if err != nil || th.Subject != "@th**e" || th.Posts[0].Body != want {
		t.Fatalf("thread: %+v %v", th, err)
	}
	cards, err := s.Catalog(ctx, board.All, 1)
	if err != nil || len(cards) != 1 || cards[0].Subject != th.Subject || cards[0].Body != want {
		t.Fatalf("catalog: %+v %v", cards, err)
	}
	for query, count := range map[string]int{"alice_name": 0, "theme": 0, "текст": 1, "@al*******e": 1} {
		hits, err := s.Search(ctx, board.All, 0, 0, query)
		if err != nil || len(hits) != count || count > 0 && (hits[0].Body != want || hits[0].Subject != "@th**e") {
			t.Fatalf("search %s: %+v %v", query, hits, err)
		}
	}
}

func TestCoverEditPreservesMaskedText(t *testing.T) {
	s := storetest.New(t, storetest.Relaxed())
	storetest.Board(t, s, "kpop", nil)
	id := post(t, s, store.NewPost{Subject: "@subject", Body: "@original"})
	th, err := s.ThreadPage(ctx, id, 0, 10)
	if err != nil {
		t.Fatal(err)
	}
	cover := store.Attachment{FileID: saveFile(t, s, "b"), Name: "cover.jpg"}
	if err := s.UpdateThreadOP(ctx, storetest.Admin, "kpop", id, th.Subject, th.Posts[0].Body, &cover, false); err != nil {
		t.Fatal(err)
	}
	settings := s.Settings()
	settings.MaskMentions = false
	if err := s.SaveSettings(ctx, storetest.Admin, settings); err != nil {
		t.Fatal(err)
	}
	th, err = s.ThreadPage(ctx, id, 0, 10)
	if err != nil || th.Subject != "@subject" || th.Posts[0].Body != "@original" || len(th.Posts[0].Files) != 1 {
		t.Fatalf("cover edit: %+v %v", th, err)
	}
}

func TestBackgroundWritesKeepFragments(t *testing.T) {
	s := storetest.New(t, storetest.Relaxed())
	storetest.Board(t, s, "kpop", nil)
	version := s.Changes()
	saveFile(t, s, "b")
	if err := s.SaveUpdates(ctx, []store.Update{{UpdateID: 1, ChatID: 2, Payload: []byte("{}")}}); err != nil {
		t.Fatal(err)
	}
	if err := s.Expire(ctx); err != nil {
		t.Fatal(err)
	}
	if s.Changes() != version {
		t.Fatal("background work invalidated pages")
	}
	post(t, s, store.NewPost{Body: "visible"})
	if s.Changes() == version {
		t.Fatal("new post left stale pages")
	}
}

func TestSearchLiteral(t *testing.T) {
	s := storetest.New(t, storetest.Relaxed())
	storetest.Board(t, s, "kpop", nil)
	storetest.Board(t, s, "private", func(b *board.Board) { b.StaffOnly = true })
	const needle = `abc%_\`
	id := post(t, s, store.NewPost{Subject: needle, Body: needle})
	post(t, s, store.NewPost{ThreadID: id, Body: "abcXX"})
	post(t, s, store.NewPost{Board: "private", Staff: storetest.Admin, Body: needle})
	for _, q := range []string{needle, "%", "_", `\`, "ABC%"} {
		hits, err := s.Search(ctx, board.All, 0, 0, q)
		if err != nil || len(hits) != 1 || hits[0].PostID != id {
			t.Fatalf("%q: %v %v", q, hits, err)
		}
	}
}

func BenchmarkSearch(b *testing.B) {
	s, dsn := storetest.Open(b, storetest.Relaxed())
	storetest.Board(b, s, "kpop", nil)
	conn, err := pgx.Connect(b.Context(), dsn)
	if err != nil {
		b.Fatal(err)
	}
	defer conn.Close(ctx)
	_, err = conn.Exec(b.Context(), `
		INSERT INTO threads (id,board,subject) SELECT i,'kpop','Тема ' || i FROM generate_series(1,150000,100) i;
		INSERT INTO posts (id,thread_id,body,source)
		SELECT i,1+(i-1)/100*100,repeat('Тестовое сообщение ',5)||i,'web' FROM generate_series(1,150000) i;
		ANALYZE posts; ANALYZE threads;`)
	if err != nil {
		b.Fatal(err)
	}
	for _, q := range []string{"нетсовпадений", "сообщение"} {
		b.Run(q, func(b *testing.B) {
			for b.Loop() {
				if _, err := s.Search(b.Context(), board.All, 0, 0, q); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

func TestMakingBoardPrivate(t *testing.T) {
	s := storetest.New(t, storetest.Relaxed())
	b := storetest.Board(t, s, "kpop", nil)
	storetest.Board(t, s, "other", nil)
	op := post(t, s, store.NewPost{Body: "public"})
	code, err := s.NewLinkCode(ctx, storetest.Admin, b.Slug, &op)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.LinkChat(ctx, code, -1, 0, "chat"); err != nil {
		t.Fatal(err)
	}
	version := s.Changes()
	if id, err := s.ChatThread(ctx, b.Slug); err != nil || id != op || s.Changes() != version {
		t.Errorf("reading chat thread invalidated cache or failed: %d %v", id, err)
	}
	post(t, s, store.NewPost{ThreadID: op, Body: "queued"})
	ref := post(t, s, store.NewPost{Board: "other", Body: fmt.Sprintf(">>%d", op)})
	if len(thread(t, s, ref).Posts[0].Links) != 1 {
		t.Fatal("missing public link")
	}
	if due, err := s.DueDeliveries(ctx); err != nil || len(due) != 1 {
		t.Fatalf("before: %v %v", due, err)
	}
	b.StaffOnly = true
	if err := s.UpdateBoard(ctx, storetest.Admin, b); err != nil {
		t.Fatal(err)
	}
	if due, err := s.DueDeliveries(ctx); err != nil || len(due) != 0 {
		t.Errorf("private post queued: %v %v", due, err)
	}
	if links := thread(t, s, ref).Posts[0].Links; len(links) != 0 {
		t.Errorf("private links: %v", links)
	}
	if _, err := s.NewLinkCode(ctx, storetest.Admin, b.Slug, nil); err == nil {
		t.Error("allowed link to private board")
	}
}

func TestConcurrentOverflow(t *testing.T) {
	s := storetest.New(t, storetest.Relaxed())
	storetest.Board(t, s, "kpop", func(b *board.Board) { b.ThreadLimit = 10 })
	for range 10 {
		post(t, s, store.NewPost{Body: "old"})
	}
	done := make(chan error, 10)
	for i := range cap(done) {
		go func() {
			_, err := s.CreatePost(ctx, store.NewPost{Board: "kpop", Actor: []byte{byte(i)}, Subject: "new", Body: "new", Staff: storetest.Admin})
			done <- err
		}()
	}
	for range cap(done) {
		if err := <-done; err != nil {
			t.Error(err)
		}
	}
	if threads, err := s.Catalog(ctx, "kpop", 100); err != nil || len(threads) != 10 {
		t.Fatalf("live threads: %d, %v", len(threads), err)
	}
}

func TestDueAlbums(t *testing.T) {
	s, dsn := storetest.Open(t, storetest.Relaxed())
	sqlExec(t, dsn, `INSERT INTO telegram_inbox(update_id,chat_id,album,payload,received_at)
 SELECT id,chat,album,'{}',now()-interval '1 minute' FROM (VALUES
 (1,1,'a'),(2,2,'a'),(3,1,''),(4,1,'a'),(5,2,'a'),(6,3,''),(7,3,''),(8,4,'b'),(9,4,'b')) u(id,chat,album)`)
	sqlExec(t, dsn, `UPDATE telegram_inbox SET received_at=now()+interval '1 minute' WHERE update_id=9`)
	groups, err := s.DueUpdates(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var got [][]int64
	for _, g := range groups {
		var ids []int64
		for _, u := range g {
			ids = append(ids, u.UpdateID)
		}
		got = append(got, ids)
	}
	if fmt.Sprint(got) != "[[1 4] [2 5] [6]]" {
		t.Fatal(got)
	}
}

func TestConcurrentReports(t *testing.T) {
	s := storetest.New(t, storetest.Relaxed())
	storetest.Board(t, s, "kpop", nil)
	var ids []int64
	for range 20 {
		ids = append(ids, post(t, s, store.NewPost{Body: "post"}))
	}
	done := make(chan error, len(ids))
	for _, id := range ids {
		go func() { done <- s.Report(ctx, id, bob, "спам") }()
	}
	for range ids {
		if err := <-done; err != nil {
			if _, ok := errors.AsType[board.Invalid](err); !ok {
				t.Error(err)
			}
		}
	}
	if reports, err := s.Reports(ctx, nil); err != nil || len(reports) != 10 {
		t.Fatalf("reports: %d, %v", len(reports), err)
	}
}

func TestReportRetention(t *testing.T) {
	s, dsn := storetest.Open(t, storetest.Relaxed())
	storetest.Board(t, s, "kpop", nil)
	id := post(t, s, store.NewPost{Body: "post"})
	for _, actor := range [][]byte{alice, bob} {
		if err := s.Report(ctx, id, actor, "спам"); err != nil {
			t.Fatal(err)
		}
	}
	sqlExec(t, dsn, `UPDATE reports SET created_at=now()-interval '8 days'`)
	if err := s.Expire(ctx); err != nil {
		t.Fatal(err)
	}
	sqlExec(t, dsn, `DO $$ BEGIN IF (SELECT count(*) FROM reports WHERE actor IS NULL) <> 2 THEN RAISE EXCEPTION 'report authors retained'; END IF; END $$`)
	for range 2 {
		if err := s.Report(ctx, id, alice, "спам"); err != nil {
			t.Fatal(err)
		}
	}
	if reports, err := s.Reports(ctx, nil); err != nil || len(reports) != 1 || len(reports[0].Reasons) != 3 {
		t.Fatal(reports, err)
	}
}

func TestIndependentSettingsForms(t *testing.T) {
	for _, calendarFirst := range []bool{false, true} {
		s := storetest.New(t, board.DefaultSettings())
		site := s.Settings()
		calendar := site.ReleaseSettings
		site.ThreadTail = 222
		calendar.ReleaseHours, calendar.Releases = 47, true
		saveCalendar := func() {
			started, err := s.SaveReleaseSettings(ctx, storetest.Admin, calendar)
			if !started || err != nil {
				t.Fatal(started, err)
			}
		}
		if calendarFirst {
			saveCalendar()
		}
		if err := s.SaveSiteSettings(ctx, storetest.Admin, site); err != nil {
			t.Fatal(err)
		}
		if !calendarFirst {
			saveCalendar()
		}
		if got := s.Settings(); got.ReleaseSettings != calendar || got.ThreadTail != 222 {
			t.Fatal(got)
		}
		entries, err := s.ModLog(ctx, nil)
		if err != nil || len(entries) != 2 {
			t.Fatal(entries, err)
		}
		for _, entry := range entries {
			if strings.Contains(entry.Detail, "thread_tail") && strings.Contains(entry.Detail, "release") {
				t.Fatal("unrelated fields in edit", entry)
			}
		}
		version := s.Changes()
		if started, err := s.SaveReleaseSettings(ctx, storetest.Admin, calendar); started || err != nil {
			t.Fatal(started, err)
		}
		calendar.ReleaseHours = 0
		if started, err := s.SaveReleaseSettings(ctx, storetest.Admin, calendar); started || err == nil || s.Changes() != version || s.Settings().ReleaseHours != 47 {
			t.Fatal(started, err, s.Settings())
		}
		if after, err := s.ModLog(ctx, nil); err != nil || len(after) != len(entries) {
			t.Fatal("unexpected log after unchanged or invalid settings", after, err)
		}
	}
}

func TestQuoteOfAPostThatIsBeingDeleted(t *testing.T) {
	s, dsn := storetest.Open(t, storetest.Relaxed())
	storetest.Board(t, s, "kpop", nil)
	op := post(t, s, store.NewPost{Body: "hello"})
	target := post(t, s, store.NewPost{ThreadID: op, Body: "target"})
	kept := post(t, s, store.NewPost{ThreadID: op, Body: "kept"})
	thread := post(t, s, store.NewPost{Body: "another thread"})

	conn, err := pgx.Connect(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.Close(ctx) }()
	tx, err := conn.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, `DELETE FROM posts WHERE id = $1`, target); err != nil {
		t.Fatal(err)
	}
	type result struct {
		id  int64
		err error
	}
	done := make(chan result, 1)
	go func() {
		id, err := s.CreatePost(ctx, store.NewPost{Board: "kpop", ThreadID: thread, Body: fmt.Sprintf(">>%d >>%d", target, kept), Actor: bob, Poster: bob})
		done <- result{id, err}
	}()
	for deadline := time.Now().Add(10 * time.Second); ; time.Sleep(5 * time.Millisecond) {
		var waits bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT FROM pg_locks WHERE NOT granted AND pg_backend_pid() = ANY(pg_blocking_pids(pid)))`).Scan(&waits); err != nil {
			t.Fatal(err)
		}
		if waits {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the reply did not wait for the deletion")
		}
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	reply := <-done
	if reply.err != nil {
		t.Fatal(reply.err)
	}
	p, err := s.Post(ctx, reply.id)
	if err != nil || len(p.Links) != 1 || p.Links[kept].PostID != kept {
		t.Errorf("links: %+v, %v", p.Links, err)
	}
}
