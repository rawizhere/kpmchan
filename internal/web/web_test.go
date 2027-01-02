package web_test

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"image"
	"image/jpeg"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/PuerkitoBio/goquery"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/rawizhere/pabochan/internal/board"
	"github.com/rawizhere/pabochan/internal/config"
	"github.com/rawizhere/pabochan/internal/kpop"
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

// solved accepts the answer "ok".
type solved struct{}

func (solved) Issue() string                      { return "id" }
func (solved) Verify(_, answer string) bool       { return answer == "ok" }
func (solved) WriteImage(io.Writer, string) error { return nil }
func (solved) WriteAudio(w io.Writer, _ string) error {
	_, err := io.WriteString(w, "RIFF audio")
	return err
}

type site struct {
	t       *testing.T
	url     string
	store   *store.Store
	hub     *live.Hub
	data    string
	dsn     string
	rooms   *rooms.Service
	youtube *videos
	kpop    *kpop.Service
}

func newSite(t *testing.T, settings board.Settings, tune ...func(*pgxpool.Config)) site {
	db, dsn := storetest.Open(t, settings, tune...)
	storetest.Board(t, db, "kpop", nil)
	data := t.TempDir()
	library, err := media.Open(data)
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewUnstartedServer(nil)
	base := &url.URL{Scheme: "http", Host: server.Listener.Addr().String()}
	hub := live.NewHub(view.RenderPost(time.UTC, base.String()))
	youtube := new(videos)
	watch := rooms.New(db, hub, youtube)
	catalog := kpop.NewService(kpop.NewStoreAdapter(db, library), kpop.ServiceOptions{})
	server.Config.Handler, err = web.New(web.Deps{
		Config: config.Config{
			SiteName: "test", BaseURL: base, Secret: strings.Repeat("s", 32), Location: time.UTC, TelegramToken: "TOKEN",
			ClientIPHeader: "X-Address", TrustedProxies: []netip.Prefix{netip.MustParsePrefix("127.0.0.0/8")},
		},
		Store: db, Library: library, Hub: hub, Captcha: solved{}, Rooms: watch, Kpop: catalog,
		Posting: posting.New(db, library, hub), Releases: releases.New(db, library),
		BotName: func() string { return "board_bot" },
	})
	if err != nil {
		t.Fatal(err)
	}
	server.Start()
	t.Cleanup(server.Close)
	t.Cleanup(hub.Close)
	return site{t, server.URL, db, hub, data, dsn, watch, youtube, catalog}
}

type browser struct {
	site
	http *http.Client
}

func (s site) browser() browser {
	jar, _ := cookiejar.New(nil)
	return browser{s, &http.Client{Jar: jar, Timeout: 20 * time.Second}}
}

type page struct {
	status int
	body   string
	header http.Header
	url    string
}

func (b browser) do(req *http.Request) page {
	b.t.Helper()
	if req.Header.Get("Accept-Language") == "" {
		req.Header.Set("Accept-Language", "ru")
	}
	resp, err := b.http.Do(req)
	if err != nil {
		b.t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		b.t.Fatal(err)
	}
	return page{resp.StatusCode, string(body), resp.Header, resp.Request.URL.Path}
}

func (b browser) get(path string) page {
	b.t.Helper()
	req, _ := http.NewRequest(http.MethodGet, b.url+path, nil)
	return b.do(req)
}

func (b browser) form(path string, fields ...string) page {
	b.t.Helper()
	values := url.Values{}
	for i := 0; i < len(fields); i += 2 {
		values.Set(fields[i], fields[i+1])
	}
	req, _ := http.NewRequest(http.MethodPost, b.url+path, strings.NewReader(values.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	return b.do(req)
}

type answer struct {
	Notice  string
	ID      int64
	Error   string
	Captcha string
}

func (b browser) post(path string, files map[string][]byte, fields ...string) (int, answer) {
	b.t.Helper()
	var body bytes.Buffer
	form := multipart.NewWriter(&body)
	for i := 0; i < len(fields); i += 2 {
		_ = form.WriteField(fields[i], fields[i+1])
	}
	for name, data := range files {
		w, _ := form.CreateFormFile("files", name)
		_, _ = w.Write(data)
	}
	_ = form.Close()
	req, _ := http.NewRequest(http.MethodPost, b.url+path, &body)
	req.Header.Set("Content-Type", form.FormDataContentType())
	req.Header.Set("Accept", "application/json")
	p := b.do(req)
	var a answer
	if err := json.Unmarshal([]byte(p.body), &a); err != nil {
		b.t.Fatalf("status %d: %s", p.status, p.body)
	}
	return p.status, a
}

func photo() []byte {
	var b bytes.Buffer
	_ = jpeg.Encode(&b, image.NewRGBA(image.Rect(0, 0, 300, 200)), nil)
	return b.Bytes()
}

func TestVisitorPosts(t *testing.T) {
	settings := board.DefaultSettings()
	settings.AdaptiveCaptcha = false
	b := newSite(t, settings).browser()
	status, a := b.post("/kpop/", nil, "subject", "Камбэк", "body", "привет")
	if status != http.StatusUnprocessableEntity || a.Captcha == "" {
		t.Fatalf("without a captcha: %d %+v", status, a)
	}
	if status, a = b.post("/kpop/", nil, "subject", "s", "body", "b", "captcha", "bad", "captcha_id", "id"); a.Captcha == "" {
		t.Fatalf("wrong captcha: %d %+v", status, a)
	}
	status, a = b.post("/kpop/", map[string][]byte{"a.jpg": photo()},
		"subject", "Камбэк <b>", "body", "привет <script>", "captcha", "ok", "captcha_id", "id")
	if status != http.StatusCreated {
		t.Fatalf("thread: %d %+v", status, a)
	}
	path := fmt.Sprintf("/kpop/%d", a.ID)
	if status, a = b.post(path, nil, "body", ">>1"); status != http.StatusCreated {
		t.Fatalf("a reply within the credits: %d %+v", status, a)
	}

	p := b.get(path)
	if p.status != http.StatusOK || !strings.Contains(p.body, "привет &lt;script&gt;") || !strings.Contains(p.body, "Камбэк &lt;b&gt;") {
		t.Errorf("thread page %d", p.status)
	}
	if !strings.Contains(p.header.Get("Content-Security-Policy"), "require-trusted-types-for") {
		t.Error("no content policy")
	}
	src := regexp.MustCompile(`/thumb/[0-9a-f]+\.\w+`).FindString(p.body)
	thumb := b.get(src)
	if thumb.status != http.StatusOK || !strings.Contains(thumb.header.Get("Cache-Control"), "immutable") {
		t.Errorf("thumb %q: %d %v", src, thumb.status, thumb.header)
	}
	missing := b.get("/thumb/" + strings.Repeat("0", 64) + ".jpg")
	if missing.status != http.StatusNotFound || strings.Contains(missing.header.Get("Cache-Control"), "immutable") {
		t.Errorf("missing file: %d %v", missing.status, missing.header)
	}
	for _, path := range []string{"/", "/kpop/", "/kpop/catalog", "/all/", "/all/catalog", "/posts/1", "/posts/1/embed", "/healthz", "/static/app.css", "/static/google-sans-latin.woff2", "/robots.txt"} {
		if p := b.get(path); p.status != http.StatusOK {
			t.Errorf("%s: %d %s", path, p.status, p.body)
		}
	}
	for _, path := range []string{"/none/", "/kpop/99", "/kpop/x", "/posts/99", "/kpop/?page=9", "/static/none", "/media/..%2f"} {
		if p := b.get(path); p.status != http.StatusNotFound {
			t.Errorf("%s: %d", path, p.status)
		}
	}
	if p := b.get("/kpop"); p.url != "/kpop/" {
		t.Errorf("no slash leads to %s", p.url)
	}
}

func TestPlainFormKeepsText(t *testing.T) {
	b := newSite(t, board.DefaultSettings()).browser()
	var body bytes.Buffer
	form := multipart.NewWriter(&body)
	_ = form.WriteField("subject", "тема")
	_ = form.WriteField("body", "длинный текст")
	_ = form.Close()
	req, _ := http.NewRequest(http.MethodPost, b.url+"/kpop/", &body)
	req.Header.Set("Content-Type", form.FormDataContentType())
	p := b.do(req)
	if p.status != http.StatusUnprocessableEntity || !strings.Contains(p.body, "длинный текст") || !strings.Contains(p.body, "Введите капчу") {
		t.Errorf("%d %s", p.status, p.body)
	}
}

func TestNames(t *testing.T) {
	s := newSite(t, storetest.Relaxed())
	b := s.browser()
	_, first := b.post("/kpop/", nil, "subject", "s", "body", "b", "name", " Mina #secret")
	p, err := s.store.Post(context.Background(), first.ID)
	if err != nil || p.Author != "Mina" || !regexp.MustCompile(`^![./0-9A-Za-z]{10}$`).MatchString(p.Tripcode) {
		t.Fatalf("post %+v, %v", p, err)
	}
	if page := b.get(fmt.Sprintf("/kpop/%d", first.ID)); !strings.Contains(page.body, p.Tripcode) || strings.Contains(page.body, "secret") {
		t.Error("the page needs the tripcode and must not show the password")
	}
	reply := fmt.Sprintf("/kpop/%d", first.ID)
	for name, same := range map[string]bool{"Other#secret": true, "Mina#Secret": false, "Mina": false, "Mina#": false} {
		_, a := b.post(reply, nil, "body", "b", "name", name)
		if got, err := s.store.Post(context.Background(), a.ID); err != nil || (got.Tripcode == p.Tripcode) != same {
			t.Errorf("%q: %q, %v", name, got.Tripcode, err)
		}
	}
	if status, _ := b.post(reply, nil, "body", "b", "name", strings.Repeat("я", 33)); status != http.StatusUnprocessableEntity {
		t.Errorf("a long name: %d", status)
	}
	settings := s.store.Settings()
	settings.Names = false
	if err := s.store.SaveSettings(context.Background(), storetest.Admin, settings); err != nil {
		t.Fatal(err)
	}
	_, a := b.post(reply, nil, "body", "b", "name", "Mina#secret")
	if got, err := s.store.Post(context.Background(), a.ID); err != nil || got.Author+got.Tripcode != "" {
		t.Errorf("names are off: %+v, %v", got, err)
	}
	if strings.Contains(b.get(reply).body, `name="name"`) {
		t.Error("the form still asks for a name")
	}
}

func TestBadUploads(t *testing.T) {
	b := newSite(t, storetest.Relaxed()).browser()
	solve := []string{"subject", "s", "captcha", "ok", "captcha_id", "id"}
	for name, files := range map[string]map[string][]byte{
		"html":   {"x.jpg": []byte("<html><script>alert(1)</script>")},
		"broken": {"x.jpg": photo()[:200]},
		"big":    {"x.jpg": append(photo(), make([]byte, 1<<20)...)},
		"many":   {"1": photo(), "2": photo(), "3": photo(), "4": photo(), "5": photo(), "6": photo()},
	} {
		if status, a := b.post("/kpop/", files, solve...); status != http.StatusUnprocessableEntity || a.Error == "" {
			t.Errorf("%s: %d %+v", name, status, a)
		}
	}
}

func TestCrossSitePostIsRefused(t *testing.T) {
	b := newSite(t, storetest.Relaxed()).browser()
	req, _ := http.NewRequest(http.MethodPost, b.url+"/staff/login", strings.NewReader("name=a&password=b"))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Sec-Fetch-Site", "cross-site")
	if p := b.do(req); p.status != http.StatusForbidden {
		t.Errorf("status %d", p.status)
	}
}

func TestLiveUpdates(t *testing.T) {
	s := newSite(t, storetest.Relaxed())
	b := s.browser()
	_, op := b.post("/kpop/", nil, "subject", "s", "body", "1", "captcha", "ok", "captcha_id", "id")
	path := fmt.Sprintf("/kpop/%d", op.ID)
	_, missed := b.post(path, nil, "body", "2")

	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, fmt.Sprintf("%s/events/%d?after=%d", s.url, op.ID, op.ID), nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Accept-Language", "en")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	lines := bufio.NewScanner(resp.Body)
	next := func(want string) {
		t.Helper()
		for lines.Scan() {
			if lines.Text() == want {
				if strings.HasPrefix(want, "id: ") && (!lines.Scan() || !strings.Contains(lines.Text(), "Reply")) {
					t.Fatalf("expected English post: %s", lines.Text())
				}
				return
			}
			if strings.HasPrefix(lines.Text(), "id: ") {
				t.Fatalf("got %q, want %q", lines.Text(), want)
			}
		}
		t.Fatalf("stream ended before %q", want)
	}
	next(fmt.Sprintf("id: %d", missed.ID))
	_, fresh := b.post(path, nil, "body", "3")
	next(fmt.Sprintf("id: %d", fresh.ID))
	if p := b.form(fmt.Sprintf("/posts/%d/delete", fresh.ID)); p.status != http.StatusOK {
		t.Fatalf("delete: %d %s", p.status, p.body)
	}
	next(fmt.Sprintf("data: %d", fresh.ID))
	_, other := b.post("/kpop/", nil, "subject", "other", "body", "separate")
	if other.ID == 0 {
		t.Fatal(other)
	}
	if p := b.form(fmt.Sprintf("/posts/%d/react", missed.ID), "emoji", "👍"); p.status != http.StatusOK {
		t.Fatal(p.status)
	}
	endpoint := fmt.Sprintf("/events/%d/state?ids=", op.ID)
	state := b.get(endpoint + fmt.Sprintf("%d,%d,%d", missed.ID, fresh.ID, other.ID))
	var posts map[int64]struct{ Counts []board.Reaction }
	if state.status != http.StatusOK || json.Unmarshal([]byte(state.body), &posts) != nil || len(posts) != 1 || len(posts[missed.ID].Counts) != 1 || posts[missed.ID].Counts[0].Emoji != "👍" {
		t.Fatal(state)
	}
	for _, bad := range []string{"", "x", "0", strings.Repeat("1,", 200) + "1"} {
		if p := b.get(endpoint + bad); p.status != http.StatusNotFound {
			t.Fatal(bad, p.status)
		}
	}
}

func TestLongThread(t *testing.T) {
	settings := storetest.Relaxed()
	settings.ThreadTail = 10
	site := newSite(t, settings)
	b := site.browser()
	_, op := b.post("/kpop/", nil, "subject", "s", "body", "1", "captcha", "ok", "captcha_id", "id")
	path := fmt.Sprintf("/kpop/%d", op.ID)
	for range 25 {
		if _, err := site.store.CreatePost(context.Background(), store.NewPost{Board: "kpop", ThreadID: op.ID, Body: "x", Staff: storetest.Admin}); err != nil {
			t.Fatal(err)
		}
	}
	shown := func(p page) string {
		ids := regexp.MustCompile(`id="p(\d+)"`).FindAllStringSubmatch(p.body, -1)
		return fmt.Sprintf("%s, %s to %s", ids[0][1], ids[1][1], ids[len(ids)-1][1])
	}
	for query, want := range map[string]string{
		"": "1, 17 to 26", "?page=1": "1, 2 to 11", "?page=3": "1, 22 to 26", "?post=5": "1, 2 to 11", "?post=20": "1, 17 to 26",
	} {
		p := b.get(path + query)
		if got := shown(p); p.status != http.StatusOK || got != want {
			t.Errorf("%q: %d, posts %s, want %s", query, p.status, got, want)
		}
		if newest := query == "" || query == "?post=20"; strings.Contains(p.body, " data-live") != newest {
			t.Errorf("%q: live updates belong to the newest page only", query)
		}
	}
	if p := b.get(path); !strings.Contains(p.body, `href="`+path+`?page=2" data-earlier`) {
		t.Error("no link to the earlier replies")
	}
	answer := path + "?reply=20#reply"
	if p := b.get(path); !strings.Contains(p.body, `href="`+answer+`"`) {
		t.Error("no reply link on a post")
	}
	if p := b.get(path + "?reply=20"); !strings.Contains(p.body, "&gt;&gt;20\n</textarea>") {
		t.Error("the reply link does not fill the form")
	}
	if p := b.get(path + "?page=4"); p.status != http.StatusNotFound {
		t.Errorf("page 4: %d", p.status)
	}
	settings.ThreadTail = 20
	if err := site.store.SaveSettings(t.Context(), storetest.Admin, settings); err != nil {
		t.Fatal(err)
	}
	if got := shown(b.get(path)); got != "1, 7 to 26" {
		t.Errorf("changed tail: %s", got)
	}
}

func TestStaffPanel(t *testing.T) {
	s := newSite(t, storetest.Relaxed())
	visitor, admin := s.browser(), s.browser()
	const password = "correct horse battery"
	if err := s.store.CreateAccount(context.Background(), nil, "root", password, true); err != nil {
		t.Fatal(err)
	}
	if p := visitor.get("/staff"); p.url != "/staff/login" {
		t.Errorf("visitor got %s", p.url)
	}
	if p := visitor.form("/staff/boards", "slug", "x"); p.status != http.StatusForbidden {
		t.Errorf("visitor created a board: %d", p.status)
	}
	if p := admin.form("/staff/login", "name", "root", "password", "nope"); p.status != http.StatusForbidden {
		t.Errorf("wrong password: %d", p.status)
	}
	if p := admin.form("/staff/login", "name", "root", "password", password); p.url != "/staff" {
		t.Fatalf("login: %d %s", p.status, p.body)
	}
	p := admin.form("/staff/boards", "slug", "talk", "title", "Болталка", "accent", "sky",
		"position", "1", "bump_limit", "500", "thread_limit", "100", "max_files", "3")
	if p.url != "/staff/boards/talk" {
		t.Fatalf("new board: %d %s", p.status, p.body)
	}
	if p := visitor.get("/talk/"); p.status != http.StatusOK {
		t.Errorf("the new board is not visible: %d", p.status)
	}
	if p := admin.form("/staff/boards/talk/telegram/code"); !strings.Contains(p.body, "/link@board_bot ") {
		t.Errorf("no code: %d %s", p.status, p.body)
	}
	_, spam := visitor.post("/talk/", nil, "subject", "s", "body", "spam", "captcha", "ok", "captcha_id", "id")
	if p := visitor.form(fmt.Sprintf("/posts/%d/report", spam.ID), "reason", "спам"); p.status != http.StatusOK {
		t.Errorf("report: %d", p.status)
	}
	if p := admin.get("/staff"); !strings.Contains(p.body, "спам") {
		t.Error("the report is not visible")
	}
	if p := admin.form(fmt.Sprintf("/posts/%d/moderate", spam.ID), "delete", "1", "ban_hours", "24", "reason", "реклама"); p.url != "/talk/" {
		t.Errorf("moderate: %d %s %s", p.status, p.url, p.body)
	}
	if status, a := visitor.post("/talk/", nil, "subject", "s", "body", "again", "captcha", "ok", "captcha_id", "id"); status != http.StatusForbidden || !strings.Contains(a.Error, "реклама") {
		t.Errorf("banned visitor: %d %+v", status, a)
	}
	for _, path := range []string{"/staff/bans", "/staff/log", "/staff/boards", "/staff/boards/kpop", "/staff/accounts"} {
		if p := admin.get(path); p.status != http.StatusOK {
			t.Errorf("%s: %d", path, p.status)
		}
	}
	if p := admin.form("/staff/accounts", "name", "mina", "password", password); p.status != http.StatusOK {
		t.Errorf("new account: %d", p.status)
	}
	if p := admin.form("/staff/logout"); p.url != "/" {
		t.Errorf("logout: %s", p.url)
	}
	if p := admin.get("/staff"); p.url != "/staff/login" {
		t.Errorf("still logged in at %s", p.url)
	}
}

func (b browser) settingsFields(path string) []string {
	b.t.Helper()
	doc, err := goquery.NewDocumentFromReader(strings.NewReader(b.get(path).body))
	if err != nil {
		b.t.Fatal(err)
	}
	var fields []string
	doc.Find(`form[action="` + path + `"]`).Find("input[name], select[name]").Each(func(_ int, el *goquery.Selection) {
		if el.Is("[disabled]") || el.Is("[type=checkbox]:not([checked])") {
			return
		}
		name := el.AttrOr("name", "")
		if el.Is("select") {
			el = el.Find("option[selected]")
		}
		fields = append(fields, name, el.AttrOr("value", ""))
	})
	return fields
}

func TestSettingsPage(t *testing.T) {
	s := newSite(t, storetest.Relaxed())
	const password = "long enough password"
	if err := s.store.CreateAccount(context.Background(), nil, "root", password, true); err != nil {
		t.Fatal(err)
	}
	admin, visitor := s.browser(), s.browser()
	admin.form("/staff/login", "name", "root", "password", password)
	if p := visitor.form("/staff/settings", "live", "1"); p.status != http.StatusForbidden {
		t.Errorf("a visitor changed settings: %d", p.status)
	}
	forms := admin.get("/staff/settings").body + admin.get("/staff/releases").body + admin.get("/staff/kpopmaxxing").body
	siteFields := admin.settingsFields("/staff/settings")
	calendarFields := admin.settingsFields("/staff/releases")
	raw, _ := json.Marshal(board.DefaultSettings())
	var keys map[string]any
	_ = json.Unmarshal(raw, &keys)
	for key := range keys {
		if !strings.Contains(forms, `name="`+key+`"`) {
			t.Errorf("no input for %s, so saving the form resets it", key)
		}
	}
	if strings.Contains(forms, `max="0"`) {
		t.Error("a number has no range")
	}
	admin.form("/staff/settings", append(siteFields, "thread_tail", "222")...)
	admin.form("/staff/releases", append(calendarFields, "release_hours", "47")...)
	if got := s.store.Settings(); got.ThreadTail != 222 || got.ReleaseHours != 47 {
		t.Fatal(got)
	}
	fields := []string{
		"pass_credits", "20", "pass_hours", "24", "thread_interval", "0", "max_file_mb", "5", "telegram_max_file_mb", "300", "posting", "1",
		"max_image_side", "2000", "image_quality", "80", "max_video_side", "1280", "thread_tail", "100", "room_queue_limit", "3", "room_hours", "48", "telegram", "off",
	}
	if p := admin.form("/staff/settings", fields...); p.url != "/staff/settings" || p.status != http.StatusOK {
		t.Fatalf("save: %d %s", p.status, p.body)
	}
	if p := admin.form("/staff/settings", append(fields, "image_quality", "1")...); p.status != http.StatusUnprocessableEntity {
		t.Errorf("bad value: %d", p.status)
	}
	if p := visitor.get("/kpop/"); strings.Contains(p.body, `type="file"`) {
		t.Error("the form still offers files")
	}
	status, got := visitor.post("/kpop/", map[string][]byte{"a.jpg": []byte("x")}, "subject", "s", "body", "b")
	if status != http.StatusUnprocessableEntity || got.Error != "Загрузка файлов выключена." {
		t.Errorf("upload: %d %+v", status, got)
	}
	_, made := visitor.post("/kpop/", nil, "subject", "s", "body", "b")
	if p := visitor.get(fmt.Sprintf("/kpop/%d", made.ID)); p.status != http.StatusOK || strings.Contains(p.body, "data-live") {
		t.Errorf("live is still on: %d", p.status)
	}
	if p := visitor.get(fmt.Sprintf("/events/%d", made.ID)); p.status != http.StatusNoContent {
		t.Errorf("events: %d", p.status)
	}
	if p := admin.get("/staff/boards/kpop"); !strings.Contains(p.body, "The integration is off") {
		t.Error("the board page does not explain why the bridge is idle")
	}
	settings := s.store.Settings()
	settings.Posting = false
	if err := s.store.SaveSettings(context.Background(), storetest.Admin, settings); err != nil {
		t.Fatal(err)
	}
	if p := visitor.get("/kpop/"); strings.Contains(p.body, "<form class=\"post-form\"") {
		t.Error("the form is shown while posting is closed")
	}
}

func TestReactionToggle(t *testing.T) {
	s := newSite(t, storetest.Relaxed())
	b := s.browser()
	status, a := b.post("/kpop/", nil, "subject", "тест", "body", "пост")
	if status != http.StatusCreated {
		t.Fatal(status)
	}
	path := fmt.Sprintf("/posts/%d/react", a.ID)
	if got := b.form(path, "emoji", "oops"); got.status != http.StatusUnprocessableEntity {
		t.Fatal(got.status)
	}
	for i, emoji := range []string{"👍", "🔥", "🔥"} {
		if got := b.form(path, "emoji", emoji); got.status != http.StatusOK {
			t.Fatal(got.status)
		}
		p, err := s.store.Post(t.Context(), a.ID)
		if err != nil || i < 2 && (len(p.Reactions) != 1 || p.Reactions[0].Emoji != emoji) {
			t.Fatal(p.Reactions, err)
		}
	}
	p, err := s.store.Post(t.Context(), a.ID)
	if err != nil || len(p.Reactions) != 0 {
		t.Fatal(p.Reactions, err)
	}
}

func TestFeedAndSearch(t *testing.T) {
	s := newSite(t, storetest.Relaxed())
	ctx := t.Context()
	b := s.browser()
	_, op := b.post("/kpop/", nil, "subject", "Концерт", "body", "Проверка поиска")
	path := fmt.Sprintf("/kpop/%d", op.ID)
	if strings.Contains(b.get(path).body, "data-chat-feed") {
		t.Fatal("ordinary thread got feed controls")
	}
	code, err := s.store.NewLinkCode(ctx, storetest.Admin, "kpop", &op.ID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.store.LinkChat(ctx, code, -12345, 0, "chat"); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(b.get(path).body, "data-chat-feed") {
		t.Fatal("missing chat feed")
	}
	storetest.Board(t, s.store, "mods", func(b *board.Board) { b.StaffOnly = true })
	if _, err = s.store.CreatePost(ctx, store.NewPost{Board: "mods", Staff: storetest.Admin, Subject: "Концерт", Body: "Приватная проверка"}); err != nil {
		t.Fatal(err)
	}
	_, other := b.post("/kpop/", nil, "subject", "Другая тема", "body", "проверка снаружи")
	for _, query := range []string{"q=проверка", "q=КОНЦЕРТ&scope=kpop", fmt.Sprintf("q=ПРОВЕРКА&scope=thread&thread=%d", op.ID)} {
		p := b.get("/posts/search?" + query)
		if p.status != 200 || !strings.Contains(p.body, path+"?post=") || strings.Contains(p.body, "Приватная проверка") {
			t.Fatalf("bad search %s: %d %s", query, p.status, p.body)
		}
		if strings.Contains(query, "scope=thread") && strings.Contains(p.body, fmt.Sprintf("/kpop/%d?post=", other.ID)) {
			t.Fatal("search escaped thread")
		}
	}
	if p := b.get("/posts/search?scope=mods&q=проверка"); p.status != 404 {
		t.Fatal(p.status)
	}
}

func TestPostMenu(t *testing.T) {
	s := newSite(t, storetest.Relaxed())
	b := s.browser()
	status, a := b.post("/kpop/", nil, "subject", "тест", "body", "пост")
	if status != http.StatusCreated {
		t.Fatal(status)
	}
	path := fmt.Sprintf("/posts/%d", a.ID)
	other := s.browser()
	for _, suffix := range []string{"", "?menu"} {
		if page := other.get(path + suffix); strings.Contains(page.body, path+"/delete") || !strings.Contains(page.body, path+"/report") {
			t.Fatal("wrong actions for a different browser", page.body)
		}
	}
	if mine := b.get("/posts/mine"); strings.TrimSpace(mine.body) != fmt.Sprintf(`["%d"]`, a.ID) || !strings.Contains(mine.header.Get("Cache-Control"), "no-store") {
		t.Fatal(mine)
	}
	if mine := other.get("/posts/mine"); strings.TrimSpace(mine.body) != "[]" {
		t.Fatal(mine)
	}
	menu := b.get(path + "?menu")
	if menu.status != http.StatusOK || !strings.Contains(menu.body, path+"/report") || !strings.Contains(menu.body, path+"/delete") ||
		strings.Contains(menu.body, "/moderate") || strings.Contains(menu.body, "<main") {
		t.Fatal(menu.body)
	}
	if page := b.get(path); !strings.Contains(page.body, "<main") {
		t.Fatal("missing standalone actions page")
	}
	req, _ := http.NewRequest(http.MethodPost, s.url+path+"/delete", nil)
	req.Header.Set("Accept", "application/json")
	if got := s.browser().do(req); got.status == http.StatusOK || !strings.Contains(got.body, `"error"`) {
		t.Fatal(got)
	}
	if got := b.do(req); got.status != http.StatusOK || !strings.Contains(got.body, `"deleted"`) {
		t.Fatal(got)
	}
}

func TestOwnThreadWithReplies(t *testing.T) {
	s := newSite(t, storetest.Relaxed())
	b := s.browser()
	_, op := b.post("/kpop/", nil, "subject", "тест", "body", "пост")
	status, _ := s.browser().post(fmt.Sprintf("/kpop/%d", op.ID), nil, "body", "ответ")
	if status != http.StatusCreated {
		t.Fatal(status)
	}
	path := fmt.Sprintf("/posts/%d", op.ID)
	if menu := b.get(path + "?menu"); menu.status != 200 || strings.Contains(menu.body, path+"/delete") {
		t.Fatal(menu.body)
	}
}

func TestTelegramTopicControls(t *testing.T) {
	ctx := t.Context()
	s := roomSite(t)
	admin, visitor := s.browser(), s.browser()
	const password = "long enough password"
	if err := s.store.CreateAccount(ctx, nil, "root", password, true); err != nil {
		t.Fatal(err)
	}
	_, op := visitor.post("/kpop/", nil, "subject", "Solo", "body", "Music")
	code, err := s.store.NewLinkCode(ctx, storetest.Admin, "kpop", nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.store.LinkChat(ctx, code, -12345, 0, "Group"); err != nil {
		t.Fatal(err)
	}
	bridge, err := s.store.Bridge(ctx, "kpop")
	if err != nil {
		t.Fatal(err)
	}
	admin.form("/staff/login", "name", "root", "password", password)
	path := fmt.Sprintf("/posts/%d?menu", op.ID)
	if strings.Contains(admin.get(path).body, `name="topic"`) {
		t.Fatal("topics enabled by default")
	}
	bridge.ThreadTopics, bridge.RoomTopics = true, true
	if err = s.store.SetBridgeOptions(ctx, storetest.Admin, "kpop", bridge.BridgeOptions); err != nil {
		t.Fatal(err)
	}
	all, err := s.store.Rooms(ctx)
	if err != nil || len(all) != 1 {
		t.Fatal(all, err)
	}
	for _, url := range []string{path, fmt.Sprintf("/rooms/%d", all[0].ID)} {
		if p := admin.get(url); !strings.Contains(p.body, `name="topic"`) {
			t.Errorf("missing checkbox on %s (%d)", url, p.status)
		}
		if strings.Contains(visitor.get(url).body, `name="topic"`) {
			t.Errorf("public checkbox on %s", url)
		}
	}
	if strings.Contains(admin.get(fmt.Sprintf("/posts/%d?menu", *bridge.ThreadID)).body, `name="topic"`) {
		t.Fatal("shared thread cannot have another topic")
	}
}

func TestThreadCacheLanguages(t *testing.T) {
	s := newSite(t, storetest.Relaxed())
	ru, en := s.browser(), s.browser()
	en.form("/lang", "lang", "en", "back", "/kpop/")
	_, op := ru.post("/kpop/", nil, "subject", "Cache", "body", "Original")
	path := fmt.Sprintf("/kpop/%d", op.ID)
	_, reply := ru.post(path, nil, "body", "visible reply")
	check := func(visible bool) {
		t.Helper()
		for lang, b := range map[string]browser{"ru": ru, "en": en} {
			p := b.get(path)
			if p.status != 200 || !strings.Contains(p.body, `lang="`+lang+`"`) || strings.Contains(p.body, "visible reply") != visible {
				t.Fatalf("%s: expected reply visible=%v, status %d", lang, visible, p.status)
			}
		}
	}
	check(true)
	version := s.store.Changes()
	if err := s.store.SaveReleaseArtists(t.Context(), nil, true); err != nil {
		t.Fatal(err)
	}
	if err := s.store.SaveReleasePosts(t.Context(), nil); err != nil {
		t.Fatal(err)
	}
	if s.store.Changes() != version {
		t.Fatal("empty release sync invalidated cached threads")
	}
	if p := ru.form(fmt.Sprintf("/posts/%d/delete", reply.ID)); p.status != 200 {
		t.Fatal(p.status)
	}
	check(false)
}
