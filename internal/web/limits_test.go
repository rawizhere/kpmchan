package web_test

import (
	"bufio"
	"bytes"
	"fmt"
	"image"
	"image/jpeg"
	"io"
	"math/rand/v2"
	"mime/multipart"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/rawizhere/kpmchan/internal/board"
	"github.com/rawizhere/kpmchan/internal/store"
	"github.com/rawizhere/kpmchan/internal/store/storetest"
)

func (b browser) multipart(path, file string, data []byte, fields ...string) page {
	b.t.Helper()
	var body bytes.Buffer
	form := multipart.NewWriter(&body)
	for i := 0; i < len(fields); i += 2 {
		_ = form.WriteField(fields[i], fields[i+1])
	}
	w, _ := form.CreateFormFile(file, "a.jpg")
	_, _ = w.Write(data)
	_ = form.Close()
	req, _ := http.NewRequest(http.MethodPost, b.url+path, &body)
	req.Header.Set("Content-Type", form.FormDataContentType())
	return b.do(req)
}

// noise does not compress, so the picture is larger than the limit for plain forms.
func noise() []byte {
	img := image.NewRGBA(image.Rect(0, 0, 400, 400))
	for i := range img.Pix {
		img.Pix[i] = byte(rand.Uint32())
	}
	var b bytes.Buffer
	_ = jpeg.Encode(&b, img, nil)
	return b.Bytes()
}

func TestPlainFormsAreSmall(t *testing.T) {
	b := newSite(t, storetest.Relaxed()).browser()
	if p := b.form("/lang", "lang", "en", "junk", strings.Repeat("x", 1<<20)); p.status != http.StatusRequestEntityTooLarge {
		t.Errorf("status %d", p.status)
	}
}

func TestChatThreadPicture(t *testing.T) {
	s := newSite(t, storetest.Relaxed())
	const password = "long enough password"
	if err := s.store.CreateAccount(t.Context(), nil, "root", password, true); err != nil {
		t.Fatal(err)
	}
	b := s.browser()
	_, op := b.post("/kpop/", nil, "subject", "s", "body", "b")
	code, err := s.store.NewLinkCode(t.Context(), storetest.Admin, "kpop", &op.ID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.store.LinkChat(t.Context(), code, -12345, 0, "chat"); err != nil {
		t.Fatal(err)
	}
	b.form("/staff/login", "name", "root", "password", password)
	p := b.multipart("/staff/boards/kpop/telegram/thread", "file", noise(), "subject", "Чат", "body", "Привет")
	if p.status != http.StatusOK || p.url != "/staff/boards/kpop" {
		t.Fatalf("%d %s", p.status, p.url)
	}
	if post, err := s.store.Post(t.Context(), op.ID); err != nil || len(post.Files) != 1 {
		t.Errorf("files %+v, %v", post.Files, err)
	}
}

func TestLanguageStaysOnSite(t *testing.T) {
	b := newSite(t, storetest.Relaxed()).browser()
	b.http.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	for back, want := range map[string]string{
		"/kpop/?page=1": "/kpop/?page=1", "//evil.example": "/", `/\evil.example`: "/", "https://evil.example": "/", "/\t/evil.example": "/",
	} {
		if got := b.form("/lang", "lang", "en", "back", back).header.Get("Location"); got != want {
			t.Errorf("%q leads to %q", back, got)
		}
	}
}

func TestCaptchaOnlyWhenNeeded(t *testing.T) {
	b := newSite(t, storetest.Relaxed()).browser()
	if p := b.get("/kpop/"); strings.Contains(p.body, "/captcha/id.png") {
		t.Error("issued a captcha that nobody asked for")
	}
}

func TestSolvedCaptchaIsNotAskedAgain(t *testing.T) {
	b := newSite(t, board.DefaultSettings()).browser()
	req := func(answer string) string {
		var body bytes.Buffer
		form := multipart.NewWriter(&body)
		for _, f := range [][2]string{{"subject", "s"}, {"body", "b"}, {"captcha", answer}, {"captcha_id", "id"}} {
			_ = form.WriteField(f[0], f[1])
		}
		w, _ := form.CreateFormFile("files", "a.jpg")
		_, _ = w.Write([]byte("not a picture"))
		_ = form.Close()
		req, _ := http.NewRequest(http.MethodPost, b.url+"/kpop/", &body)
		req.Header.Set("Content-Type", form.FormDataContentType())
		req.Header.Set("Accept", "application/json")
		return b.do(req).body
	}
	if got := req("bad"); !strings.Contains(got, `"captcha":"id"`) {
		t.Errorf("wrong captcha: %s", got)
	}
	if got := req("ok"); !strings.Contains(got, `"captcha":""`) {
		t.Errorf("solved captcha, bad file: %s", got)
	}
}

func TestOpenStreamEndsWhenBoardIsHidden(t *testing.T) {
	s := newSite(t, storetest.Relaxed())
	_, op := s.browser().post("/kpop/", nil, "subject", "s", "body", "b")
	req, _ := http.NewRequestWithContext(t.Context(), http.MethodGet, fmt.Sprintf("%s/events/%d?after=%d", s.url, op.ID, op.ID), nil)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = res.Body.Close() }()
	kpop := s.store.Boards()[0]
	kpop.StaffOnly = true
	if err := s.store.UpdateBoard(t.Context(), storetest.Admin, kpop); err != nil {
		t.Fatal(err)
	}
	post, err := s.store.Post(t.Context(), op.ID)
	if err != nil {
		t.Fatal(err)
	}
	s.hub.Posted(post)
	time.AfterFunc(2*time.Second, func() { _ = res.Body.Close() })
	got, err := io.ReadAll(res.Body)
	if err != nil || strings.Contains(string(got), "event: post") {
		t.Errorf("stream %q, %v", got, err)
	}
}

func TestStreamEndsWithTheSession(t *testing.T) {
	const password = "long enough password"
	for name, end := range map[string]func(*testing.T, browser, board.Staff){
		"logout": func(_ *testing.T, b browser, _ board.Staff) { b.form("/staff/logout") },
		"role": func(t *testing.T, b browser, mina board.Staff) {
			if err := b.store.SetRole(t.Context(), storetest.Admin, mina.ID, "mods", board.Visitor); err != nil {
				t.Fatal(err)
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			s := newSite(t, storetest.Relaxed())
			storetest.Board(t, s.store, "mods", func(b *board.Board) { b.StaffOnly = true })
			if err := s.store.CreateAccount(t.Context(), nil, "mina", password, false); err != nil {
				t.Fatal(err)
			}
			staff, err := s.store.AllStaff(t.Context())
			if err != nil {
				t.Fatal(err)
			}
			if err := s.store.SetRole(t.Context(), storetest.Admin, staff[0].ID, "mods", board.Janitor); err != nil {
				t.Fatal(err)
			}
			id, err := s.store.CreatePost(t.Context(), store.NewPost{Board: "mods", Subject: "s", Body: "b", Staff: storetest.Admin})
			if err != nil {
				t.Fatal(err)
			}
			post, err := s.store.Post(t.Context(), id)
			if err != nil {
				t.Fatal(err)
			}
			b := s.browser()
			b.form("/staff/login", "name", "mina", "password", password)
			req, _ := http.NewRequestWithContext(t.Context(), http.MethodGet, fmt.Sprintf("%s/events/%d?after=%d", s.url, id, id), nil)
			res, err := b.http.Do(req)
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = res.Body.Close() }()
			lines := bufio.NewScanner(res.Body)
			shown := func() bool {
				for lines.Scan() {
					if lines.Text() == "event: post" {
						return true
					}
				}
				return false
			}
			s.hub.Posted(post)
			if !shown() {
				t.Fatal("staff do not see new posts")
			}
			end(t, b, staff[0])
			s.hub.Posted(post)
			time.AfterFunc(2*time.Second, func() { _ = res.Body.Close() })
			if shown() {
				t.Error("the stream outlived the rights")
			}
		})
	}
}
