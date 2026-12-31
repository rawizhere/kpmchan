package telegram

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/jpeg"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/rawizhere/pabochan/internal/board"
	"github.com/rawizhere/pabochan/internal/identity"
	"github.com/rawizhere/pabochan/internal/live"
	"github.com/rawizhere/pabochan/internal/media"
	"github.com/rawizhere/pabochan/internal/posting"
	"github.com/rawizhere/pabochan/internal/store"
	"github.com/rawizhere/pabochan/internal/store/storetest"
)

const (
	chatID  = -1001234567890
	adminID = 7
)

// request is what the bot sent to the fake Telegram.
type request struct {
	method string
	params map[string]any
	files  map[string]int
}

func (r request) text() string {
	for _, field := range []string{"text", "caption", "media"} {
		if s, ok := r.params[field].(string); ok {
			return s
		}
	}
	return ""
}

// fakeAPI behaves like the Bot API: updates stay until a request with a higher offset confirms them.
type fakeAPI struct {
	mu      sync.Mutex
	updates []map[string]any
	nextID  int64
	files   map[string][]byte
	sent    []request
	refuse  func(method string, params map[string]any) string
}

func (f *fakeAPI) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if name, ok := strings.CutPrefix(r.URL.Path, "/file/botTOKEN/"); ok {
		f.mu.Lock()
		defer f.mu.Unlock()
		_, _ = w.Write(f.files[name])
		return
	}
	req := request{method: strings.TrimPrefix(r.URL.Path, "/botTOKEN/"), params: map[string]any{}, files: map[string]int{}}
	if strings.HasPrefix(r.Header.Get("Content-Type"), "multipart/") {
		_ = r.ParseMultipartForm(1 << 20)
		for k, v := range r.MultipartForm.Value {
			req.params[k] = v[0]
		}
		for k, v := range r.MultipartForm.File {
			req.files[k] = int(v[0].Size)
		}
	} else {
		_ = json.NewDecoder(r.Body).Decode(&req.params)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	// The real API refuses the whole message because of one such link.
	if sent, _ := json.Marshal(req.params); strings.Contains(string(sent), "://localhost") {
		_, _ = io.WriteString(w, `{"ok":false,"error_code":400,"description":"Bad Request: entity URL is invalid: Wrong HTTP URL"}`)
		return
	}
	if f.refuse != nil {
		if answer := f.refuse(req.method, req.params); answer != "" {
			_, _ = io.WriteString(w, answer)
			return
		}
	}
	_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "result": f.result(req)})
}

func (f *fakeAPI) result(r request) any {
	switch r.method {
	case "getStickerSet":
		return map[string]any{"stickers": []any{}}
	case "getMe":
		return map[string]any{"id": 1, "is_bot": true, "username": "board_bot", "can_read_all_group_messages": true}
	case "getUpdates":
		offset, _ := r.params["offset"].(float64)
		kept := []map[string]any{}
		for _, u := range f.updates {
			if u["update_id"].(int64) >= int64(offset) {
				kept = append(kept, u)
			}
		}
		f.updates = kept
		if len(kept) == 0 {
			time.Sleep(5 * time.Millisecond)
		}
		return kept
	case "getChat":
		return map[string]any{"is_forum": true}
	case "createForumTopic":
		f.nextID++
		return map[string]any{"message_thread_id": f.nextID}
	case "getChatMember":
		if r.params["user_id"] == float64(1) {
			return map[string]any{"status": "administrator", "can_manage_topics": true}
		}
		if r.params["user_id"] == float64(adminID) {
			return map[string]any{"status": "administrator"}
		}
		return map[string]any{"status": "member"}
	case "getFile":
		return map[string]any{"file_path": r.params["file_id"]}
	case "deleteWebhook", "setMyCommands":
		return true
	}
	f.sent = append(f.sent, r)
	if r.method == "setMessageReaction" {
		return true
	}
	if r.method == "sendMediaGroup" {
		var items []any
		_ = json.Unmarshal([]byte(r.params["media"].(string)), &items)
		out := make([]any, len(items))
		for i := range items {
			f.nextID++
			out[i] = map[string]any{"message_id": f.nextID}
		}
		return out
	}
	f.nextID++
	return map[string]any{"message_id": f.nextID}
}

// say puts a chat message into the queue of updates and returns its id.
func (f *fakeAPI) say(from int64, fields map[string]any) int64 {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.nextID++
	m := map[string]any{
		"message_id": f.nextID,
		"from":       map[string]any{"id": from, "first_name": "Mina"},
		"chat":       map[string]any{"id": chatID, "type": "supergroup", "title": "Фанаты"},
	}
	for k, v := range fields {
		m[k] = v
	}
	f.updates = append(f.updates, map[string]any{"update_id": f.nextID, "message": m})
	return f.nextID
}

func (f *fakeAPI) requests() []request {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]request(nil), f.sent...)
}

func (f *fakeAPI) setRefuse(fn func(string, map[string]any) string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.refuse = fn
}

type world struct {
	t     testing.TB
	api   *fakeAPI
	store *store.Store
	posts *posting.Service
	url   string
	site  string
	lib   *media.Library
	// shared is the thread that link connects to the chat.
	shared int64
}

func newWorld(t testing.TB) *world {
	db := storetest.New(t, storetest.Relaxed())
	storetest.Board(t, db, "kpop", nil)
	lib, err := media.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	api := &fakeAPI{nextID: 1000, files: map[string][]byte{}}
	server := httptest.NewServer(api)
	t.Cleanup(server.Close)
	hub := live.NewHub(func(board.Post, string) string { return "" })
	return &world{t: t, api: api, store: db, posts: posting.New(db, lib, hub), url: server.URL, lib: lib, site: "https://chan.test"}
}

func (w *world) bot() *Bot {
	b := New(Deps{
		API: w.url, Token: "TOKEN", Store: w.store, Posting: w.posts,
		Library: w.lib, Hasher: identity.NewHasher("secret"), SiteURL: w.site, Viewers: func(int64) int { return 2 },
	})
	b.tick = 5 * time.Millisecond
	return b
}

// run starts a bot and returns a function that stops it like a crash would: at any point.
func (w *world) run() (stop func()) { return w.runBot(w.bot()) }

func (w *world) runBot(bot *Bot) (stop func()) {
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { defer close(done); bot.Run(ctx) }()
	stop = func() { cancel(); <-done }
	w.t.Cleanup(stop)
	return stop
}

func (w *world) link() {
	w.t.Helper()
	code, err := w.store.NewLinkCode(context.Background(), storetest.Admin, "kpop", nil)
	if err != nil {
		w.t.Fatal(err)
	}
	if _, err := w.store.LinkChat(context.Background(), code, chatID, 0, "Фанаты"); err != nil {
		w.t.Fatal(err)
	}
	if w.shared, err = w.store.ChatThread(context.Background(), "kpop"); err != nil {
		w.t.Fatal(err)
	}
}

func (w *world) wait(what string, ok func() bool) {
	w.t.Helper()
	for deadline := time.Now().Add(15 * time.Second); time.Now().Before(deadline); time.Sleep(10 * time.Millisecond) {
		if ok() {
			return
		}
	}
	w.t.Fatalf("no %s, sent: %+v", what, w.api.requests())
}

// published waits for the post made from a chat message.
func (w *world) published(message int64) board.Post {
	w.t.Helper()
	var link board.Link
	w.wait("post", func() bool {
		var err error
		link, err = w.store.PostByMessage(context.Background(), chatID, message)
		return err == nil
	})
	return w.readPost(link)
}

func (w *world) readPost(link board.Link) board.Post {
	w.t.Helper()
	p, err := w.store.Post(w.t.Context(), link.PostID)
	if err != nil {
		w.t.Fatal(err)
	}
	return p
}

func (w *world) sent(n int) []request {
	w.t.Helper()
	w.wait(fmt.Sprintf("%d messages", n), func() bool { return len(w.api.requests()) >= n })
	return w.api.requests()
}

// post writes in the thread that the chat shares.
func (w *world) post(body string, files ...[]byte) board.Post {
	w.t.Helper()
	return w.create(w.shared, "", body, files...)
}

func (w *world) create(threadID int64, subject, body string, files ...[]byte) board.Post {
	w.t.Helper()
	uploads := make([]posting.Upload, len(files))
	for i, data := range files {
		uploads[i] = posting.Upload{Name: fmt.Sprintf("%d.jpg", i), Open: func() (io.ReadCloser, error) {
			return io.NopCloser(bytes.NewReader(data)), nil
		}}
	}
	n := store.NewPost{Board: "kpop", ThreadID: threadID, Subject: subject, Body: body, Actor: []byte("a"), Poster: []byte("a")}
	if err := w.store.GrantPass(context.Background(), n.Poster); err != nil {
		w.t.Fatal(err)
	}
	link, err := w.posts.Create(context.Background(), n, uploads)
	if err != nil {
		w.t.Fatal(err)
	}
	return w.readPost(link)
}

func photo(width int) []byte {
	var b bytes.Buffer
	_ = jpeg.Encode(&b, image.NewRGBA(image.Rect(0, 0, width, 100)), nil)
	return b.Bytes()
}

func TestLinkCommand(t *testing.T) {
	w := newWorld(t)
	code, err := w.store.NewLinkCode(context.Background(), storetest.Admin, "kpop", nil)
	if err != nil {
		t.Fatal(err)
	}
	w.run()
	w.api.say(99, map[string]any{"text": "/link@board_bot " + code})
	if got := w.sent(1)[0].text(); !strings.Contains(got, "Only an admin") {
		t.Errorf("a member linked the chat: %s", got)
	}
	w.api.say(adminID, map[string]any{"text": "/link@other_bot " + code})
	w.api.say(adminID, map[string]any{"text": "/link@board_bot nope"})
	if got := w.sent(2)[1].text(); !strings.Contains(got, "The code is wrong") {
		t.Errorf("wrong code: %s", got)
	}
	w.api.say(adminID, map[string]any{"text": "/link@board_bot " + code})
	if got := w.sent(3)[2].text(); !strings.Contains(got, "https://chan.test/kpop/") {
		t.Errorf("linked: %s", got)
	}
	if p := w.published(w.api.say(5, map[string]any{"text": "привет"})); p.Body != "привет" || p.Board != "kpop" {
		t.Errorf("post %+v", p)
	}
}

func TestChatToBoard(t *testing.T) {
	w := newWorld(t)
	w.link()
	w.api.files["p1"], w.api.files["p2"], w.api.files["doc"] = photo(300), photo(200), []byte("%PDF-1.7 not for the board")
	w.run()

	first := w.published(w.api.say(5, map[string]any{"text": "жирный", "entities": []any{map[string]any{"type": "bold", "offset": 0, "length": 6}}}))
	if first.ThreadID != w.shared || first.Body != "**жирный**" || first.Source != board.SourceTelegram || first.Author != "" {
		t.Errorf("first: %+v", first)
	}
	second := w.api.say(6, map[string]any{"photo": []any{map[string]any{"file_id": "p1"}}, "has_media_spoiler": true, "caption": "фото"})
	if p := w.published(second); p.ThreadID != w.shared || p.Body != "фото" || len(p.Files) != 1 || !p.Files[0].Spoiler {
		t.Errorf("photo: %+v", p)
	}
	reply := w.api.say(5, map[string]any{"text": "ответ", "reply_to_message": map[string]any{"message_id": second}})
	if p := w.published(reply); p.Body != fmt.Sprintf(">>%d\nответ", w.published(second).ID) {
		t.Errorf("reply: %q", p.Body)
	}

	album := []int64{
		w.api.say(5, map[string]any{"media_group_id": "g", "photo": []any{map[string]any{"file_id": "p1"}}, "caption": "альбом"}),
		w.api.say(5, map[string]any{"media_group_id": "g", "photo": []any{map[string]any{"file_id": "p2"}}}),
	}
	after := w.api.say(5, map[string]any{"text": "после"})
	p := w.published(album[0])
	if len(p.Files) != 2 || p.Body != "альбом" || w.published(album[1]).ID != p.ID {
		t.Errorf("album: %+v", p)
	}
	if next := w.published(after); next.ID < p.ID {
		t.Error("the album changed the order of messages")
	}

	settings := w.store.Settings()
	settings.Polls = true
	if err := w.store.SaveSettings(t.Context(), storetest.Admin, settings); err != nil {
		t.Fatal(err)
	}
	mixed := w.api.say(5, map[string]any{
		"document":         map[string]any{"file_id": "doc", "file_name": "text.pdf"},
		"caption":          "документ\n#poll Tea? | Yes | No",
		"reply_to_message": map[string]any{"message_id": second},
		"media_group_id":   "mixed",
	})
	w.api.say(5, map[string]any{"media_group_id": "mixed", "photo": []any{map[string]any{"file_id": "p1"}}})
	w.api.say(5, map[string]any{"media_group_id": "mixed", "document": map[string]any{"file_id": "doc", "file_name": "again.pdf"}})
	w.api.say(5, map[string]any{"text": "after mixed album"})
	prefix := fmt.Sprintf(">>%d\nдокумент\n[File text.pdf stayed in the chat.", w.published(second).ID)
	if p := w.published(mixed); p.Poll == nil || p.Poll.Question != "Tea?" || len(p.Files) != 1 || !strings.HasPrefix(p.Body, prefix) || strings.Contains(p.Body, "#poll") || strings.Count(p.Body, "stayed in the chat.") != 2 {
		t.Errorf("unsupported file: %+v", p)
	}
	if got := w.api.requests(); len(got) != 0 {
		t.Errorf("chat messages came back: %+v", got)
	}
}

func TestTooBigForBots(t *testing.T) {
	w := newWorld(t)
	w.link()
	w.api.setRefuse(func(method string, _ map[string]any) string {
		if method == "getFile" {
			return `{"ok":false,"error_code":400,"description":"Bad Request: file is too big"}`
		}
		return ""
	})
	w.run()
	p := w.published(w.api.say(5, map[string]any{"video": map[string]any{"file_id": "v"}}))
	if !strings.Contains(p.Body, "video.mp4 stayed in the chat") {
		t.Errorf("body %q", p.Body)
	}
}

func TestBoardToChat(t *testing.T) {
	w := newWorld(t)
	w.link()
	w.run()
	first := w.post("**жирный** текст", photo(300))
	got := w.sent(1)[0]
	if got.method != "sendPhoto" || got.files["photo"] == 0 || got.text() != fmt.Sprintf("Post #%d · Anonymous\nжирный текст", first.ID) {
		t.Errorf("photo: %+v", got)
	}
	w.post("ещё", photo(301), photo(302), photo(303))
	got = w.sent(2)[1]
	if got.method != "sendMediaGroup" || len(got.files) != 3 {
		t.Errorf("album: %+v", got)
	}
	long := w.post(strings.Repeat("слово ", 300), photo(304))
	all := w.sent(4)
	if all[2].method != "sendMessage" || all[3].method != "sendPhoto" || all[3].text() != "" {
		t.Errorf("long text: %+v", all[2:])
	}
	removed, err := w.store.Moderate(context.Background(), storetest.Admin, long.ID, store.Verdict{Delete: true})
	if err != nil || len(removed) != 1 {
		t.Fatal(removed, err)
	}
	for _, r := range w.sent(6)[4:] {
		if r.method != "deleteMessage" {
			t.Errorf("delete: %+v", r)
		}
	}
}

func TestRefusedPhotoGoesAsDocument(t *testing.T) {
	w := newWorld(t)
	w.link()
	w.api.setRefuse(func(method string, _ map[string]any) string {
		if method == "sendMediaGroup" {
			return `{"ok":false,"error_code":400,"description":"Bad Request: PHOTO_INVALID_DIMENSIONS"}`
		}
		return ""
	})
	w.run()
	w.post("x", photo(300), photo(301))
	got := w.sent(2)
	if got[0].method != "sendDocument" || got[0].text() == "" || got[1].method != "sendDocument" || got[1].text() != "" {
		t.Errorf("sent %+v", got)
	}
}

func TestFloodLimitLosesNothing(t *testing.T) {
	w := newWorld(t)
	w.link()
	refusals := 0
	w.api.setRefuse(func(method string, _ map[string]any) string {
		if method == "sendMessage" && refusals < 1 {
			refusals++
			return `{"ok":false,"error_code":429,"description":"Too Many Requests","parameters":{"retry_after":1}}`
		}
		return ""
	})
	w.run()
	w.post("1")
	w.post("2")
	got := w.sent(2)
	if !strings.HasSuffix(got[0].text(), "\n1") || !strings.HasSuffix(got[1].text(), "\n2") {
		t.Errorf("order: %q, %q", got[0].text(), got[1].text())
	}
}

func TestKickedBotKeepsPosts(t *testing.T) {
	w := newWorld(t)
	w.link()
	w.api.setRefuse(func(method string, _ map[string]any) string {
		if method == "sendMessage" {
			return `{"ok":false,"error_code":403,"description":"Forbidden: bot was kicked"}`
		}
		return ""
	})
	w.run()
	w.post("1")
	ctx := context.Background()
	w.wait("failed delivery", func() bool {
		q, err := w.store.TelegramQueue(ctx)
		return err == nil && q.Failed == 1 && strings.Contains(q.LastError, "kicked")
	})
	w.api.setRefuse(nil)
	if err := w.store.RetryFailed(ctx); err != nil {
		t.Fatal(err)
	}
	w.sent(1)
}

func TestGroupBecomesSupergroup(t *testing.T) {
	const moved = -100777
	w := newWorld(t)
	w.link()
	w.api.setRefuse(func(method string, params map[string]any) string {
		if method == "sendMessage" && params["chat_id"] == float64(chatID) {
			return fmt.Sprintf(`{"ok":false,"error_code":400,"description":"upgraded","parameters":{"migrate_to_chat_id":%d}}`, moved)
		}
		return ""
	})
	w.run()
	w.post("1")
	if got := w.sent(1)[0].params["chat_id"]; got != float64(moved) {
		t.Errorf("sent to %v", got)
	}
}

// The bot stops at random moments, and every message must still appear once, in order.
func TestRestartsLoseNothing(t *testing.T) {
	const total = 40
	w := newWorld(t)
	w.link()
	stop := w.run()
	messages := make([]int64, total)
	for i := range messages {
		messages[i] = w.api.say(5, map[string]any{"text": fmt.Sprint(i)})
		if i%7 == 3 {
			stop()
			stop = w.run()
		}
	}
	w.published(messages[total-1])
	th, err := w.store.ThreadPage(context.Background(), w.shared, 0, 1000)
	if err != nil {
		t.Fatal(err)
	}
	posts := th.Posts[1:]
	if len(posts) != total {
		t.Fatalf("%d posts, want %d", len(posts), total)
	}
	for i, p := range posts {
		if p.Body != fmt.Sprint(i) {
			t.Fatalf("post %d is %q", i, p.Body)
		}
	}
}

func TestDeadSiteCatchesUp(t *testing.T) {
	w := newWorld(t)
	w.link()
	w.post("1")
	w.post("2")
	message := w.api.say(5, map[string]any{"text": "пока сайт лежал"})
	w.run()
	w.sent(2)
	w.published(message)
}

func TestSharedThread(t *testing.T) {
	w := newWorld(t)
	w.link()
	w.run()
	ctx := context.Background()
	th, err := w.store.ThreadInfo(ctx, w.shared)
	if err != nil || !th.Sticky || !th.Chat || th.Subject != "Chat: Фанаты" {
		t.Fatalf("thread %+v, %v", th, err)
	}
	if err := w.store.SetThreadFlags(ctx, storetest.Admin, w.shared, true, true); err != nil {
		t.Fatal(err)
	}
	if p := w.published(w.api.say(5, map[string]any{"text": "закрыт для борды"})); p.ThreadID != w.shared {
		t.Errorf("a locked thread: %+v", p)
	}

	chosen := w.create(0, "Курилка", "1")
	w.options(func(o *store.BridgeOptions) { o.ThreadID = &chosen.ID })
	if p := w.published(w.api.say(5, map[string]any{"text": "a"})); p.ThreadID != chosen.ID {
		t.Errorf("went to %d, want %d", p.ThreadID, chosen.ID)
	}
	if th, _ := w.store.ThreadInfo(ctx, chosen.ID); !th.Sticky || !th.Chat {
		t.Errorf("the chosen thread is not pinned: %+v", th)
	}
	missing := int64(999)
	bridge, _ := w.store.Bridge(ctx, "kpop")
	bridge.ThreadID = &missing
	if _, ok := errors.AsType[board.Invalid](w.store.SetBridgeOptions(ctx, storetest.Admin, "kpop", bridge.BridgeOptions)); !ok {
		t.Error("a missing thread was accepted")
	}

	if _, err := w.store.Moderate(ctx, storetest.Admin, chosen.ID, store.Verdict{Delete: true}); err != nil {
		t.Fatal(err)
	}
	p := w.published(w.api.say(5, map[string]any{"text": "b"}))
	if p.IsOP() || p.ThreadID == chosen.ID || p.ThreadID == w.shared {
		t.Errorf("after the thread was deleted: %+v", p)
	}
}

func (w *world) options(change func(*store.BridgeOptions)) {
	w.t.Helper()
	ctx := context.Background()
	bridge, err := w.store.Bridge(ctx, "kpop")
	if err != nil {
		w.t.Fatal(err)
	}
	change(&bridge.BridgeOptions)
	if err := w.store.SetBridgeOptions(ctx, storetest.Admin, "kpop", bridge.BridgeOptions); err != nil {
		w.t.Fatal(err)
	}
}

func (w *world) mode(mode board.TelegramMode) {
	w.t.Helper()
	s := storetest.Relaxed()
	s.Telegram = mode
	if err := w.store.SaveSettings(context.Background(), storetest.Admin, s); err != nil {
		w.t.Fatal(err)
	}
}

func TestScopes(t *testing.T) {
	w := newWorld(t)
	w.link()
	w.run()
	other := w.create(0, "Про концерт", "в чат не идёт")
	question := w.published(w.api.say(5, map[string]any{"text": "вопрос"}))
	answer := fmt.Sprintf(">>%d\n", question.ID)
	last := func(n int, want string) {
		t.Helper()
		if got := w.sent(n); len(got) != n || !strings.HasSuffix(got[n-1].text(), want) {
			t.Errorf("want %d messages up to %q, got %+v", n, want, got)
		}
	}
	w.post("общий")
	last(1, "общий")

	w.options(func(o *store.BridgeOptions) { o.ToChat = store.ScopeReplies })
	copied := w.post("мимо чата")
	w.post(fmt.Sprintf(">>%d\nответ борде", copied.ID))
	w.post(answer + "ответ чату")
	last(2, "ответ чату")
	w.create(other.ID, "", answer+"из другого треда")
	last(3, "из другого треда")

	w.options(func(o *store.BridgeOptions) { o.ToChat = store.ScopeAll })
	w.create(other.ID, "", "теперь идёт")
	last(4, "теперь идёт")
}

func TestChatAnswersReachTheirThread(t *testing.T) {
	w := newWorld(t)
	w.link()
	w.run()
	fromChat := w.api.say(5, map[string]any{"text": "/thread Тема\nтекст", "entities": []any{map[string]any{"type": "bot_command", "offset": 0, "length": 7}}})
	thread := w.published(fromChat).ThreadID
	for _, scope := range []store.BridgeScope{store.ScopeAll, store.ScopeCommon, store.ScopeReplies, store.ScopeNone} {
		w.options(func(o *store.BridgeOptions) { o.ToChat = scope })
		answer := w.published(w.api.say(6, map[string]any{"text": "ответ", "reply_to_message": map[string]any{"message_id": fromChat}}))
		if answer.ThreadID != thread {
			t.Errorf("scope %s: the answer went to thread %d, want %d", scope, answer.ThreadID, thread)
		}
	}
	w.options(func(o *store.BridgeOptions) { o.ToChat = store.ScopeAll })
	fromSite := w.create(0, "С сайта", "видно в чате")
	w.sent(2)
	w.api.mu.Lock()
	copied := w.api.nextID
	w.api.mu.Unlock()
	if got := w.published(copied); got.ID != fromSite.ID {
		t.Fatalf("message %d is a copy of post %d, want %d", copied, got.ID, fromSite.ID)
	}
	for scope, want := range map[store.BridgeScope]int64{
		store.ScopeAll: fromSite.ThreadID, store.ScopeCommon: w.shared, store.ScopeReplies: w.shared, store.ScopeNone: w.shared,
	} {
		w.options(func(o *store.BridgeOptions) { o.ToChat = scope })
		answer := w.published(w.api.say(6, map[string]any{"text": "ответ", "reply_to_message": map[string]any{"message_id": copied}}))
		if answer.ThreadID != want {
			t.Errorf("scope %s: the answer to a site thread went to %d, want %d", scope, answer.ThreadID, want)
		}
	}
}

func TestRepliesBothWays(t *testing.T) {
	w := newWorld(t)
	w.link()
	w.run()
	question := w.api.say(5, map[string]any{"text": "вопрос"})
	asked := w.published(question)
	plain := w.post("без ответа")
	if got := w.sent(1)[0]; got.params["reply_parameters"] != nil {
		t.Errorf("a plain post: %+v", got)
	}

	// The fake API numbers messages in a row, so the copy of the plain post comes right after the question.
	w.published(question + 1)
	second := w.api.say(6, map[string]any{"text": "из чата", "reply_to_message": map[string]any{"message_id": question + 1}})
	answer := w.published(second)
	if want := fmt.Sprintf(">>%d\nиз чата", plain.ID); answer.Body != want {
		t.Errorf("an answer from the chat: %q, want %q", answer.Body, want)
	}

	// The chat has a copy of the plain post, so a single answer to it is a reply. Several answers are all quoted.
	w.post(fmt.Sprintf(">>%d\nборде", plain.ID))
	both := w.create(w.shared, "", fmt.Sprintf(">>%d\nодин\n>>%d\nдва\n>>%d\nтри", answer.ID, plain.ID, asked.ID), photo(320))
	got := w.sent(3)[1:]
	for i, want := range []struct {
		to    int64
		text  string
		files int
	}{
		{question + 1, "\nборде", 0},
		{0, fmt.Sprintf("Post #%d · Anonymous\n>>%d\nодин\n\n>>%d\nдва\n\n>>%d\nтри", both.ID, answer.ID, plain.ID, asked.ID), 1},
	} {
		var to struct {
			ID int64 `json:"message_id"`
		}
		raw, ok := got[i].params["reply_parameters"].(string)
		if !ok {
			encoded, _ := json.Marshal(got[i].params["reply_parameters"])
			raw = string(encoded)
		}
		_ = json.Unmarshal([]byte(raw), &to)
		if to.ID != want.to || len(got[i].files) != want.files || !strings.HasSuffix(got[i].text(), want.text) {
			t.Errorf("message %d: %+v, want %+v", i, got[i], want)
		}
	}
}

// Telegram accepts no links to localhost, so a board without a domain sends plain numbers.
func TestLocalSite(t *testing.T) {
	w := newWorld(t)
	w.site = "http://localhost:8080"
	w.link()
	w.run()
	first := w.post("первый")
	text := fmt.Sprintf("как в >>%d", first.ID)
	w.post(text)
	if got := w.sent(2)[1]; !strings.HasSuffix(fmt.Sprint(got.params["text"]), text) {
		t.Errorf("sent %+v", got)
	}
}

func TestThreadCommand(t *testing.T) {
	w := newWorld(t)
	s := storetest.Relaxed()
	s.ThreadInterval = 60
	if err := w.store.SaveSettings(context.Background(), storetest.Admin, s); err != nil {
		t.Fatal(err)
	}
	w.link()
	w.api.files["p"] = photo(300)
	w.run()
	message := w.api.say(5, map[string]any{
		"photo": []any{map[string]any{"file_id": "p"}}, "caption": "/thread@board_bot Новый альбом\nслушаем",
		"caption_entities": []any{
			map[string]any{"type": "bot_command", "offset": 0, "length": 17},
			map[string]any{"type": "bold", "offset": 31, "length": 7},
		},
	})
	op := w.published(message)
	if !op.IsOP() || op.Body != "**слушаем**" || len(op.Files) != 1 {
		t.Fatalf("thread %+v", op)
	}
	th, _ := w.store.ThreadInfo(context.Background(), op.ID)
	if th.Subject != "Новый альбом" {
		t.Errorf("subject %q", th.Subject)
	}
	w.sent(1)
	answer := w.published(w.api.say(6, map[string]any{"text": "да", "reply_to_message": map[string]any{"message_id": message}}))
	if answer.ThreadID != op.ID {
		t.Errorf("answer %+v", answer)
	}
	if p := w.published(w.api.say(6, map[string]any{"text": "мимо"})); p.ThreadID != w.shared {
		t.Errorf("common %+v", p)
	}
	w.create(op.ID, "", "с доски")
	if got := w.sent(2)[1]; !strings.HasSuffix(got.text(), "с доски") {
		t.Errorf("a thread from the chat is not forwarded: %+v", got)
	}
	w.api.say(5, map[string]any{"text": "/thread Ещё один"})
	if got := w.sent(3)[2]; !strings.Contains(got.text(), "Too fast") {
		t.Errorf("second thread: %+v", got)
	}
	w.api.say(5, map[string]any{"text": "/thread"})
	if got := w.sent(4)[3]; !strings.Contains(got.text(), "Write a subject") {
		t.Errorf("no subject: %+v", got)
	}
}

func TestPauseKeepsEverything(t *testing.T) {
	w := newWorld(t)
	w.link()
	w.run()
	w.mode(board.TelegramPause)
	time.Sleep(50 * time.Millisecond)
	w.post("с доски")
	message := w.api.say(5, map[string]any{"text": "из чата"})
	w.wait("queue", func() bool {
		q, err := w.store.TelegramQueue(context.Background())
		return err == nil && q.Waiting == 2
	})
	if got := w.api.requests(); len(got) != 0 {
		t.Errorf("sent during a pause: %+v", got)
	}
	w.mode(board.TelegramOn)
	w.published(message)
	w.sent(1)
}

func TestOffQueuesNothing(t *testing.T) {
	w := newWorld(t)
	w.link()
	w.mode(board.TelegramOff)
	w.run()
	w.post("молча")
	w.mode(board.TelegramOn)
	w.post("вслух")
	if got := w.sent(1); !strings.HasSuffix(got[0].text(), "вслух") {
		t.Errorf("sent %+v", got)
	}
}

func TestBridgeOptions(t *testing.T) {
	w := newWorld(t)
	w.link()
	w.api.files["p"] = photo(300)
	w.options(func(o *store.BridgeOptions) { o.Media, o.ShowNames = store.MediaNone, true })
	w.run()
	p := w.published(w.api.say(5, map[string]any{"photo": []any{map[string]any{"file_id": "p"}}, "caption": "фото"}))
	if len(p.Files) != 0 || p.Author != "Mina" || !strings.Contains(p.Body, "photo.jpg stayed in the chat") {
		t.Errorf("post %+v", p)
	}
	w.post("x", photo(300))
	if got := w.sent(1)[0]; got.method != "sendMessage" || !strings.Contains(got.text(), "File 0.jpg") {
		t.Errorf("no media: %+v", got)
	}
	w.options(func(o *store.BridgeOptions) { o.Media, o.Originals = store.MediaImages, true })
	w.post("y", photo(301), photo(302))
	if got := w.sent(2)[1]; got.method != "sendMediaGroup" || !strings.Contains(got.text(), `"type":"document"`) {
		t.Errorf("originals: %+v", got)
	}
	w.options(func(o *store.BridgeOptions) { o.ToBoard, o.ToChat = false, store.ScopeNone })
	w.post("z")
	message := w.api.say(5, map[string]any{"text": "не для доски"})
	w.wait("empty queue", func() bool {
		q, err := w.store.TelegramQueue(context.Background())
		return err == nil && q.Waiting == 0
	})
	time.Sleep(50 * time.Millisecond)
	if _, err := w.store.PostByMessage(context.Background(), chatID, message); !errors.Is(err, board.ErrNotFound) {
		t.Errorf("published anyway: %v", err)
	}
	if got := w.api.requests(); len(got) != 2 {
		t.Errorf("sent anyway: %+v", got)
	}
}

func TestNick(t *testing.T) {
	w := newWorld(t)
	w.link()
	w.run()
	private := map[string]any{"id": 5, "type": "private"}
	command := func(n int, fields map[string]any, want string) {
		t.Helper()
		w.api.say(5, fields)
		if got := w.sent(n)[n-1]; got.method != "sendMessage" || !strings.Contains(got.text(), want) {
			t.Fatalf("%v: %+v, want %q", fields, got, want)
		}
	}
	signed := func(name, tripcode string) {
		t.Helper()
		if p := w.published(w.api.say(5, map[string]any{"text": "пост"})); p.Author != name || p.Tripcode != tripcode {
			t.Errorf("signed %q %q, want %q %q", p.Author, p.Tripcode, name, tripcode)
		}
	}
	trip := identity.NewHasher("secret").Tripcode("пароль")

	command(1, map[string]any{"text": "/nick@board_bot Мина"}, "Мина")
	signed("Мина", "")
	// The group has seen the password, so the bot removes the message and keeps the old nick.
	command(3, map[string]any{"text": "/nick Мина#пароль"}, "private chat")
	if got := w.api.requests()[1]; got.method != "deleteMessage" {
		t.Errorf("the password stays in the chat: %+v", got)
	}
	signed("Мина", "")
	command(5, map[string]any{"text": "/nick Мина#пароль", "chat": private}, trip)
	signed("Мина", trip)
	command(6, map[string]any{"text": "/nick " + strings.Repeat("я", 33)}, "longer")
	command(7, map[string]any{"text": "/nick"}, trip)
	if p := w.published(w.api.say(6, map[string]any{"text": "чужой"})); p.Author != "" {
		t.Errorf("somebody else got the nick: %+v", p)
	}
	command(8, map[string]any{"text": "/nick -"}, "removed")
	signed("", "")
	command(9, map[string]any{"text": "/start", "chat": private}, "/nick Name#password")

	n := store.NewPost{Board: "kpop", ThreadID: w.shared, Body: "с доски", Author: "Саня", Tripcode: trip, Actor: []byte("a"), Poster: []byte("a")}
	if err := w.store.GrantPass(context.Background(), n.Poster); err != nil {
		t.Fatal(err)
	}
	p, err := w.posts.Create(context.Background(), n, nil)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := w.sent(10)[9].text(), fmt.Sprintf("Post #%d · Саня %s\nс доски", p.PostID, trip); got != want {
		t.Errorf("sent %q, want %q", got, want)
	}
}

func TestErrorsHideToken(t *testing.T) {
	b := New(Deps{API: "http://127.0.0.1:1", Token: "TOKEN"})
	err := b.connect(context.Background())
	if err == nil || strings.Contains(err.Error(), "TOKEN") {
		t.Errorf("error %v", err)
	}
	if errors.Is(err, context.Canceled) {
		t.Error("wrong reason")
	}
}

func TestChatReactions(t *testing.T) {
	w := newWorld(t)
	w.link()
	w.run()
	ctx := t.Context()
	msg := w.api.say(8, map[string]any{"text": "тест реакций"})
	p := w.published(msg)
	if err := w.store.React(ctx, p.ID, []byte("browser"), "🔥"); err != nil {
		t.Fatal(err)
	}
	req := w.sent(1)[0]
	if req.method != "setMessageReaction" || req.params["message_id"] != float64(msg) || req.params["chat_id"] != float64(chatID) {
		t.Fatalf("reaction target: %+v", req)
	}
	send := func(kind string, fields map[string]any) {
		w.api.mu.Lock()
		defer w.api.mu.Unlock()
		w.api.nextID++
		fields["chat"] = map[string]any{"id": chatID}
		fields["message_id"] = msg
		w.api.updates = append(w.api.updates, map[string]any{"update_id": w.api.nextID, kind: fields})
	}
	change := func(emoji string) {
		var next []map[string]string
		if emoji != "" {
			next = append(next, map[string]string{"type": "emoji", "emoji": emoji})
		}
		send("message_reaction", map[string]any{"user": map[string]any{"id": 9}, "new_reaction": next})
	}
	check := func(total, tg int) {
		w.wait("reaction counts", func() bool {
			got, err := w.store.Post(ctx, p.ID)
			return err == nil && len(got.Reactions) == 1 && got.Reactions[0].Emoji == "🔥" && got.Reactions[0].Total == total && got.Reactions[0].Telegram == tg
		})
	}
	change("🔥")
	check(2, 1)
	change("🔥")
	change("👍")
	w.wait("changed reaction", func() bool { got, _ := w.store.Post(ctx, p.ID); return len(got.Reactions) == 2 })
	change("")
	check(1, 0)
	send("message_reaction_count", map[string]any{"reactions": []any{map[string]any{"type": map[string]string{"type": "emoji", "emoji": "🔥"}, "total_count": 7}}})
	check(7, 6)
	send("message_reaction_count", map[string]any{"reactions": []any{}})
	check(1, 0)
	if len(w.api.requests()) != 1 {
		t.Fatal("incoming reaction echoed to Telegram")
	}
}

func TestBoardReactionDelivery(t *testing.T) {
	w := newWorld(t)
	w.link()
	p := w.post("тест")
	vote := func(actor, emoji string) {
		t.Helper()
		if err := w.store.React(t.Context(), p.ID, []byte(actor), emoji); err != nil {
			t.Fatal(err)
		}
	}
	vote("a", "👍")
	vote("a", "🔥")
	w.run()
	check := func(n int, want string) {
		t.Helper()
		r := w.sent(n)[n-1]
		raw, _ := json.Marshal(r.params["reaction"])
		if r.method != "setMessageReaction" || string(raw) != want {
			t.Fatalf("reaction %d: %+v", n, r)
		}
	}
	check(2, `[{"emoji":"🔥","type":"emoji"}]`)
	vote("b", "👍")
	vote("c", "👍")
	check(3, `[{"emoji":"👍","type":"emoji"}]`)
	vote("b", "👍")
	vote("c", "👍")
	check(4, `[{"emoji":"🔥","type":"emoji"}]`)
	vote("a", "🔥")
	check(5, "[]")
}

func TestMusicPreviews(t *testing.T) {
	w := newWorld(t)
	w.link()
	w.run()
	const video = "https://youtu.be/dQw4w9WgXcQ?t=42"
	const track = "https://open.spotify.com/track/1234567890123456789012"
	w.post("🎧 https://example.com/ " + video + " " + track)
	w.post("||"+video+"|| "+track, photo(60))
	w.post("https://open.spotify.com.example.com/ ||" + video + "||")
	sent := w.sent(4)
	for index, want := range map[int]string{0: video, 1: track, 3: ""} {
		opts, ok := sent[index].params["link_preview_options"].(map[string]any)
		got, _ := opts["url"].(string)
		if !ok || got != want || (opts["is_disabled"] == true) != (want == "") {
			t.Fatalf("preview %d: %+v", index, sent[index])
		}
	}
}

func TestDisableTelegramPreviews(t *testing.T) {
	w := newWorld(t)
	w.link()
	settings := w.store.Settings()
	settings.TelegramPreviews = false
	if err := w.store.SaveSettings(t.Context(), storetest.Admin, settings); err != nil {
		t.Fatal(err)
	}
	w.run()
	w.post("https://imgur.com/abcdefg")
	w.post("https://youtu.be/dQw4w9WgXcQ", photo(60))
	sent := w.sent(2)
	opts, _ := sent[0].params["link_preview_options"].(map[string]any)
	if opts["is_disabled"] != true || sent[1].method != "sendPhoto" {
		t.Fatal("unexpected preview or detached photo")
	}
}

func TestMixedAlbumOpensEachFileOnce(t *testing.T) {
	w := newWorld(t)
	w.link()
	opens := 0
	var uploads []posting.Upload
	for _, data := range [][]byte{photo(100), []byte("bad"), []byte("bad again")} {
		uploads = append(uploads, posting.Upload{Name: "photo.jpg", Open: func() (io.ReadCloser, error) {
			opens++
			return io.NopCloser(bytes.NewReader(data)), nil
		}})
	}
	n := store.NewPost{Board: "kpop", ThreadID: w.shared, Telegram: &store.TelegramOrigin{ChatID: chatID, MessageIDs: []int64{100, 101, 102}}}
	link, err := w.bot().save(t.Context(), n, content{}, "", uploads)
	if err != nil {
		t.Fatal(err)
	}
	p := w.readPost(link)
	if opens != 3 || len(p.Files) != 1 || strings.Count(p.Body, "stayed in the chat") != 2 {
		t.Fatalf("opens %d, post %+v", opens, p)
	}
	n.Telegram.MessageIDs = []int64{103}
	failure := errors.New("temporary download failure")
	_, err = w.bot().save(t.Context(), n, content{}, "", []posting.Upload{{Open: func() (io.ReadCloser, error) { return nil, failure }}})
	if !errors.Is(err, failure) {
		t.Fatalf("expected retry, got %v", err)
	}
}

func TestStickerAdmissionAndHistory(t *testing.T) {
	w := newWorld(t)
	w.link()
	ctx := t.Context()
	bot := w.bot()
	w.api.files["st"] = []byte("RIFF\x04\x00\x00\x00WEBP")
	w.api.setRefuse(func(method string, _ map[string]any) string {
		if method == "getStickerSet" {
			return `{"ok":true,"result":{"stickers":[{"file_unique_id":"testID","file_id":"st","emoji":"❤"}]}}`
		}
		return ""
	})
	if count, err := bot.SyncStickers(ctx, "pawsoff"); err != nil || count != 1 {
		t.Fatalf("sync %d: %v", count, err)
	}
	send := func() {
		t.Helper()
		l := newLanes()
		if err := bot.sendDue(ctx, l); err != nil {
			t.Fatal(err)
		}
		l.running.Wait()
	}
	st := &message{Sticker: &attachment{UniqueID: "testID", Emoji: "❤"}}
	check := func(media store.BridgeMedia, want string) {
		t.Helper()
		text, files, id, err := bot.content(ctx, []*message{st}, media)
		if err != nil || id != want || len(files) != 0 || (want == "" && text.plain != "❤") {
			t.Fatalf("sticker %q, text %+v: %v", id, text, err)
		}
	}
	check(store.MediaAll, "testID")
	check(store.MediaNone, "")
	n := store.NewPost{Board: "kpop", ThreadID: w.shared, StickerID: "testID", Staff: storetest.Admin}
	if _, err := w.posts.Create(ctx, n, nil); err != nil {
		t.Fatal(err)
	}
	w.options(func(o *store.BridgeOptions) { o.Media = store.MediaNone })
	if _, err := w.posts.Create(ctx, n, nil); err != nil {
		t.Fatal(err)
	}
	settings := w.store.Settings()
	settings.StickerPack = "other"
	if err := w.store.SaveSettings(ctx, storetest.Admin, settings); err != nil {
		t.Fatal(err)
	}
	check(store.MediaAll, "")
	if _, err := w.posts.Create(ctx, n, nil); err == nil {
		t.Fatal("old pack allowed")
	}
	settings.StickerPack = "pawsoff"
	settings.Stickers = false
	if err := w.store.SaveSettings(ctx, storetest.Admin, settings); err != nil {
		t.Fatal(err)
	}
	check(store.MediaAll, "")
	if err := w.store.ReplaceStickers(ctx, "pawsoff", nil); err != nil {
		t.Fatal(err)
	}
	send()
	if got := w.api.requests(); len(got) != 1 || got[0].method != "sendSticker" {
		t.Fatalf("history lost: %+v", got)
	}
	send()
	if got := w.api.requests(); len(got) != 2 || got[1].method != "sendMessage" || !strings.Contains(got[1].text(), "Sticker") {
		t.Fatalf("media disabled: %+v", got)
	}
}

func (w *world) onlyDelivery() store.Delivery {
	w.t.Helper()
	due, err := w.store.DueDeliveries(w.t.Context())
	if err != nil || len(due) != 1 {
		w.t.Fatalf("queue %+v: %v", due, err)
	}
	return due[0]
}

func TestResumeAfterPartialAlbumFallback(t *testing.T) {
	w := newWorld(t)
	w.link()
	same := photo(101)
	w.post("caption", same, same, photo(103))
	ctx := t.Context()
	docs := 0
	w.api.setRefuse(func(method string, _ map[string]any) string {
		switch method {
		case "sendMediaGroup":
			return `{"ok":false,"error_code":400,"description":"refused"}`
		case "sendDocument":
			docs++
			if docs == 2 {
				return `{"ok":false,"error_code":500,"description":"retry"}`
			}
		}
		return ""
	})
	if err := w.bot().send(ctx, w.onlyDelivery()); err == nil {
		t.Fatal("missing failure")
	}
	d := w.onlyDelivery()
	if len(d.SentKeys) != 2 {
		t.Fatalf("checkpoint %+v", d)
	}
	w.api.setRefuse(nil)
	if err := w.bot().send(ctx, d); err != nil {
		t.Fatal(err)
	}
	sent := w.api.requests()
	if len(sent) != 2 || sent[1].method != "sendMediaGroup" || len(sent[1].files) != 2 || strings.Contains(sent[1].text(), "caption") {
		t.Fatalf("resumed %+v", sent)
	}
	if err := w.bot().send(ctx, w.onlyDelivery()); err != nil || len(w.api.requests()) != 2 {
		t.Fatal("retried acknowledged content")
	}
}

func TestRetryAfterRemovingFirstFile(t *testing.T) {
	w := newWorld(t)
	w.link()
	ctx := t.Context()
	first, second := photo(120), photo(240)
	original := w.post("body", first, second)
	copyPost := w.post("copy", first)
	due, err := w.store.DueDeliveries(ctx)
	if err != nil || len(due) != 1 {
		t.Fatalf("queue %+v: %v", due, err)
	}
	d := due[0]
	d.SentKeys = []string{"text", fmt.Sprintf("file/%d/1", original.Files[0].ID)}
	for range 2 {
		if gone, err := w.store.PartSent(ctx, d, []int64{501}); err != nil || gone {
			t.Fatalf("unexpected removal: %v %v", gone, err)
		}
	}
	if _, err := w.store.Moderate(ctx, storetest.Admin, copyPost.ID, store.Verdict{Delete: true, BanFiles: true}); err != nil {
		t.Fatal(err)
	}
	due, err = w.store.DueDeliveries(ctx)
	if err != nil || len(due) != 1 {
		t.Fatalf("updated queue %+v: %v", due, err)
	}
	if err := w.bot().send(ctx, due[0]); err != nil {
		t.Fatal(err)
	}
	got := w.api.requests()
	if len(got) != 1 || got[0].method != "sendPhoto" || got[0].text() != "" {
		t.Fatalf("remaining file: %+v", got)
	}
	if err := w.store.FinishDelivery(ctx, d.ID); err != nil {
		t.Fatal(err)
	}
	if q, err := w.store.TelegramQueue(ctx); err != nil || q.Waiting != 0 {
		t.Fatalf("unexpected queue %+v: %v", q, err)
	}
}

func TestUnreadableUpdateIsSkipped(t *testing.T) {
	w := newWorld(t)
	w.link()
	w.api.mu.Lock()
	w.api.nextID++
	w.api.updates = append(w.api.updates, map[string]any{"update_id": w.api.nextID, "message": map[string]any{"text": 5}})
	w.api.mu.Unlock()
	w.run()
	if p := w.published(w.api.say(5, map[string]any{"text": "привет"})); p.Body != "привет" {
		t.Errorf("post %+v", p)
	}
}

func TestUnlinkedBoardSendsNothing(t *testing.T) {
	w := newWorld(t)
	w.link()
	p := w.post("тайна")
	due, err := w.store.DueDeliveries(t.Context())
	if err != nil || len(due) != 1 || *due[0].PostID != p.ID {
		t.Fatalf("queue %+v, %v", due, err)
	}
	if err := w.store.Unlink(t.Context(), storetest.Admin, "kpop"); err != nil {
		t.Fatal(err)
	}
	if err := w.bot().send(t.Context(), due[0]); err != nil || len(w.api.requests()) != 0 {
		t.Errorf("sent %+v, %v", w.api.requests(), err)
	}
}

func TestSlowChatDoesNotHoldOthers(t *testing.T) {
	w := newWorld(t)
	w.link()
	storetest.Board(t, w.store, "talk", nil)
	const otherChat = chatID - 1
	code, err := w.store.NewLinkCode(t.Context(), storetest.Admin, "talk", nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.store.LinkChat(t.Context(), code, otherChat, 0, "Другие"); err != nil {
		t.Fatal(err)
	}
	other, err := w.store.ChatThread(t.Context(), "talk")
	if err != nil {
		t.Fatal(err)
	}
	stuck, release := make(chan struct{}), make(chan struct{})
	b := w.bot()
	b.api.http = &http.Client{Transport: roundTrip(func(r *http.Request) (*http.Response, error) {
		if strings.HasSuffix(r.URL.Path, "/sendPhoto") {
			close(stuck)
			select {
			case <-release:
			case <-r.Context().Done():
				return nil, r.Context().Err()
			}
		}
		return http.DefaultTransport.RoundTrip(r)
	})}
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() { defer close(done); b.Run(ctx) }()
	t.Cleanup(func() { cancel(); <-done })

	w.post("фото", photo(300))
	<-stuck
	w.post("после фото")
	for _, body := range []string{"раз", "два", "три"} {
		if _, err := w.posts.Create(t.Context(), store.NewPost{Board: "talk", ThreadID: other, Body: body, Staff: storetest.Admin}, nil); err != nil {
			t.Fatal(err)
		}
	}
	for i, r := range w.sent(3) {
		if r.params["chat_id"] != float64(otherChat) {
			t.Errorf("message %d went to %v", i, r.params["chat_id"])
		}
	}
	close(release)
	sent := w.sent(5)
	if len(sent) != 5 || sent[3].method != "sendPhoto" || !strings.Contains(sent[4].text(), "после фото") {
		t.Errorf("order in the slow chat: %+v", sent[3:])
	}
}

type roundTrip func(*http.Request) (*http.Response, error)

func (f roundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// Telegram repeats updates when the server dies before it confirms them.
func TestUpdatesDeliveredTwice(t *testing.T) {
	w := newWorld(t)
	w.link()
	w.api.files["pic"] = photo(200)
	question := w.api.say(5, map[string]any{"text": "вопрос"})
	w.api.say(5, map[string]any{"text": "ответ", "reply_to_message": map[string]any{"message_id": question}})
	w.api.say(5, map[string]any{"photo": []any{map[string]any{"file_id": "pic", "file_unique_id": "pic", "width": 200, "height": 200}}, "caption": "раз", "media_group_id": "a"})
	w.api.say(5, map[string]any{"photo": []any{map[string]any{"file_id": "pic", "file_unique_id": "pic", "width": 200, "height": 200}}, "caption": "два", "media_group_id": "a"})
	w.api.say(adminID, map[string]any{"text": "/thread Тема\nтекст", "entities": []any{map[string]any{"type": "bot_command", "offset": 0, "length": 7}}})
	last := w.api.say(5, map[string]any{"text": "последнее"})
	w.api.mu.Lock()
	sent := slices.Clone(w.api.updates)
	w.api.mu.Unlock()

	posts := func() (all []string) {
		t.Helper()
		threads, err := w.store.Catalog(t.Context(), "kpop", 100)
		if err != nil {
			t.Fatal(err)
		}
		for _, thread := range threads {
			page, err := w.store.ThreadPage(t.Context(), thread.ID, 0, 100)
			if err != nil {
				t.Fatal(err)
			}
			for _, p := range page.Posts {
				all = append(all, fmt.Sprintf("%d in %d, %d files: %s", p.ID, p.ThreadID, len(p.Files), p.Body))
			}
		}
		slices.Sort(all)
		return all
	}
	handled := func() {
		t.Helper()
		w.published(last)
		w.wait("empty inbox", func() bool {
			q, err := w.store.TelegramQueue(t.Context())
			return err == nil && q.Waiting == 0
		})
	}
	stop := w.run()
	handled()
	stop()
	want := posts()
	if len(want) != 6 {
		t.Fatalf("first delivery: %q", want)
	}

	w.api.mu.Lock()
	w.api.updates = sent
	w.api.mu.Unlock()
	stop = w.run()
	w.wait("second delivery", func() bool {
		w.api.mu.Lock()
		defer w.api.mu.Unlock()
		return len(w.api.updates) == 0
	})
	handled()
	stop()
	if got := posts(); !slices.Equal(got, want) {
		t.Errorf("second delivery changed the board\n got %q\nwant %q", got, want)
	}
}

func TestBusyMediaIsNotAFailure(t *testing.T) {
	d := plan(fmt.Errorf("stage: %w", media.ErrBusy), maxAttempts)
	if !d.Free || d.GiveUp || d.For == 0 {
		t.Errorf("a busy library cost an attempt: %+v", d)
	}
}

func TestResumeLegacyDelivery(t *testing.T) {
	w := newWorld(t)
	w.link()
	w.post(strings.Repeat("x", maxCaption+1), photo(103))
	ctx := t.Context()
	if gone, err := w.store.PartSent(ctx, w.onlyDelivery(), []int64{501}); err != nil || gone {
		t.Fatal(gone, err)
	}
	if err := w.bot().send(ctx, w.onlyDelivery()); err != nil {
		t.Fatal(err)
	}
	if sent := w.api.requests(); len(sent) != 1 || sent[0].method != "sendPhoto" || sent[0].text() != "" {
		t.Fatalf("expected only the pending photo, got %+v", sent)
	}
	if err := w.bot().send(ctx, w.onlyDelivery()); err != nil || len(w.api.requests()) != 1 {
		t.Fatal("retry after checkpoint conversion", err)
	}
}

func TestForwardedMessages(t *testing.T) {
	w := newWorld(t)
	w.link()
	w.api.files["p1"], w.api.files["p2"] = photo(300), photo(200)
	w.run()

	pubChan := w.api.say(5, map[string]any{
		"text": "news post",
		"forward_origin": map[string]any{
			"type":       "channel",
			"chat":       map[string]any{"id": -1001, "type": "channel", "title": "Kpop News", "username": "kpopnews"},
			"message_id": 42,
		},
	})
	if p := w.published(pubChan); p.Body != "[Forwarded from Kpop News] https://t.me/kpopnews/42\nnews post" {
		t.Errorf("public channel forward: %q", p.Body)
	}

	privChan := w.api.say(5, map[string]any{
		"text": "secret",
		"forward_origin": map[string]any{
			"type": "channel",
			"chat": map[string]any{"id": -1002, "type": "channel", "title": "Private Channel"},
		},
	})
	if p := w.published(privChan); p.Body != "[Forwarded from Private Channel]\nsecret" {
		t.Errorf("private channel forward: %q", p.Body)
	}

	userAnon := w.api.say(5, map[string]any{
		"text": "hi",
		"forward_origin": map[string]any{
			"type":        "user",
			"sender_user": map[string]any{"id": 99, "first_name": "Mina", "last_name": "Kim"},
		},
	})
	if p := w.published(userAnon); p.Body != "[Forwarded from Mi*a K**]\nhi" {
		t.Errorf("user forward with ShowNames off: %q", p.Body)
	}

	botFwd := w.api.say(5, map[string]any{
		"text": "clip",
		"forward_origin": map[string]any{
			"type":        "user",
			"sender_user": map[string]any{"id": 100, "is_bot": true, "first_name": "CobaltBot"},
		},
	})
	if p := w.published(botFwd); p.Body != "[Forwarded from CobaltBot]\nclip" {
		t.Errorf("bot forward with ShowNames off: %q", p.Body)
	}

	groupOrigin := map[string]any{
		"type":        "chat",
		"sender_chat": map[string]any{"id": -1003, "type": "supergroup", "title": "Group >>123 Chat"},
	}
	album := []int64{
		w.api.say(5, map[string]any{
			"media_group_id": "fwd-album",
			"photo":          []any{map[string]any{"file_id": "p1"}},
			"forward_origin": groupOrigin,
		}),
		w.api.say(5, map[string]any{
			"media_group_id": "fwd-album",
			"photo":          []any{map[string]any{"file_id": "p2"}},
			"forward_origin": groupOrigin,
		}),
	}
	if p := w.published(album[0]); len(p.Files) != 2 || p.Body != "[Forwarded from Group > >123 Chat]" {
		t.Errorf("forwarded album: body=%q files=%d", p.Body, len(p.Files))
	}

	fwdCmd := w.api.say(5, map[string]any{
		"text":           "/nick -",
		"entities":       []any{map[string]any{"type": "bot_command", "offset": 0, "length": 5}},
		"forward_origin": groupOrigin,
	})
	if p := w.published(fwdCmd); p.Body != "[Forwarded from Group > >123 Chat]\n/nick -" {
		t.Errorf("forwarded command executed instead of posting: %q", p.Body)
	}

	b, err := w.store.Bridge(t.Context(), "kpop")
	if err != nil {
		t.Fatal(err)
	}
	opts := b.BridgeOptions
	opts.ShowNames = true
	if err := w.store.SetBridgeOptions(t.Context(), storetest.Admin, "kpop", opts); err != nil {
		t.Fatal(err)
	}

	userNamed := w.api.say(5, map[string]any{
		"text": "named",
		"forward_origin": map[string]any{
			"type":        "user",
			"sender_user": map[string]any{"id": 99, "first_name": "Mina", "last_name": "Kim"},
		},
	})
	if p := w.published(userNamed); p.Body != "[Forwarded from Mina Kim]\nnamed" {
		t.Errorf("user forward with ShowNames on: %q", p.Body)
	}

	hidden := w.api.say(5, map[string]any{
		"text": "hidden",
		"forward_origin": map[string]any{
			"type":             "hidden_user",
			"sender_user_name": "Hidden Fan",
		},
	})
	if p := w.published(hidden); p.Body != "[Forwarded from Hidden Fan]\nhidden" {
		t.Errorf("hidden user forward: %q", p.Body)
	}
}

func BenchmarkBridge(b *testing.B) {
	ctx := b.Context()
	setup := func(b *testing.B) (*world, *Bot) {
		w := newWorld(b)
		w.link()
		bot := w.bot()
		if err := bot.connect(ctx); err != nil {
			b.Fatal(err)
		}
		return w, bot
	}
	b.Run("ChatToBoard", func(b *testing.B) {
		w, bot := setup(b)
		var offset int64
		for b.Loop() {
			id := w.api.say(5, map[string]any{"text": "Привет из чата"})
			next, err := bot.fetch(ctx, offset)
			if err != nil || next != id+1 {
				b.Fatal(next, err)
			}
			offset = next
			groups, err := w.store.DueUpdates(ctx)
			if err != nil || len(groups) != 1 || len(groups[0]) != 1 {
				b.Fatal(groups, err)
			}
			if ok, err := bot.publish(ctx, groups[0], []int64{id}); !ok || err != nil {
				b.Fatal(ok, err)
			}
		}
	})
	b.Run("BoardToChat", func(b *testing.B) {
		w, bot := setup(b)
		for b.Loop() {
			_, err := w.posts.Create(ctx, store.NewPost{Board: "kpop", ThreadID: w.shared, Body: "**Привет** с сайта", Actor: []byte("a"), Poster: []byte("a")}, nil)
			if err != nil {
				b.Fatal(err)
			}
			due, err := w.store.DueDeliveries(ctx)
			if err != nil || len(due) != 1 {
				b.Fatal(due, err)
			}
			if err := bot.send(ctx, due[0]); err != nil {
				b.Fatal(err)
			}
			if err := w.store.FinishDelivery(ctx, due[0].ID); err != nil {
				b.Fatal(err)
			}
		}
		if n := len(w.api.requests()); n != b.N {
			b.Fatalf("sent %d messages, want %d", n, b.N)
		}
	})
}
