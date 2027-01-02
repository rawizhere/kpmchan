package web_test

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http"
	"strconv"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/rawizhere/pabochan/internal/board"
	"github.com/rawizhere/pabochan/internal/kpopmaxxing"
	"github.com/rawizhere/pabochan/internal/store"
)

// save posts a part of the ballot editor. A file named "x" goes to the field x.
func (b browser) save(path, file string, data []byte, fields ...string) int {
	b.t.Helper()
	var body bytes.Buffer
	form := multipart.NewWriter(&body)
	for i := 0; i < len(fields); i += 2 {
		_ = form.WriteField(fields[i], fields[i+1])
	}
	if file != "" {
		w, _ := form.CreateFormFile(file, "a.jpg")
		_, _ = w.Write(data)
	}
	_ = form.Close()
	req, _ := http.NewRequest("POST", b.url+path, io.Reader(&body))
	req.Header.Set("Content-Type", form.FormDataContentType())
	req.Header.Set("Accept", "application/json")
	return b.do(req).status
}

func TestBallotWritePath(t *testing.T) {
	settings := board.DefaultSettings()
	settings.Kpopmaxxing = true
	s := newSite(t, settings)
	ctx := context.Background()
	sc := kpopmaxxing.Build2026Schema()
	schema, _ := json.Marshal(sc)
	if _, err := s.store.CreateSeason(ctx, store.KpopSeason{Slug: "2026", Title: json.RawMessage(`{"en":"S"}`), Status: "open", Schema: schema}); err != nil {
		t.Fatal(err)
	}
	b := s.browser()
	created := b.form("/kpopmaxxing/2026/ballots", "author_nick", "nick")
	edit, _, _ := strings.Cut(strings.TrimPrefix(created.url, s.url), "?")
	if !strings.Contains(created.body, "/edit/s/") || strings.Contains(b.get(edit).body, "/edit/s/") {
		t.Fatal("the recovery link belongs on the first page only")
	}
	ballot := func() (store.KpopBallot, map[string]int64, map[string]string) {
		t.Helper()
		got, err := s.store.BallotByPublicID(ctx, edit[strings.LastIndex(edit, "/")+1:])
		if err != nil {
			t.Fatal(err)
		}
		list, err := s.store.ListBallotFiles(ctx, got.ID)
		if err != nil {
			t.Fatal(err)
		}
		files := make(map[string]int64)
		for _, f := range list {
			files[f.Slot] = f.FileID
		}
		var state kpopmaxxing.BallotState
		_ = json.Unmarshal(got.State, &state)
		return got, files, state.Texts
	}
	shape := kpopmaxxing.Shape(sc)
	version := func() string {
		got, _, _ := ballot()
		return strconv.Itoa(got.Version)
	}
	refused := func(name string, want int, file string, data []byte, fields ...string) {
		t.Helper()
		before, files, _ := ballot()
		if got := b.save(edit, file, data, fields...); got != want {
			t.Errorf("%s: %d, want %d", name, got, want)
		}
		if after, left, _ := ballot(); after.Version != before.Version || len(left) != len(files) {
			t.Errorf("%s changed the ballot", name)
		}
	}
	first := version()
	refused("old version", http.StatusConflict, "file-avatar", photo(), "version", "99", "shape", shape)
	refused("old nominations", http.StatusConflict, "", nil, "version", first, "shape", "old", "idol-cap", "Karina")
	refused("bad picture", http.StatusUnprocessableEntity, "file-avatar", []byte("not a picture"), "version", first, "shape", shape, "idol-cap", "Karina")
	refused("unknown slot", http.StatusUnprocessableEntity, "file-nope", photo(), "version", first, "shape", shape, "idol-cap", "Karina")

	if got := b.save(edit, "file-avatar", photo(), "version", first, "shape", shape, "idol-cap", "Karina", "idol-group", "aespa"); got != http.StatusOK {
		t.Fatalf("save: %d", got)
	}
	if _, files, texts := ballot(); version() == first || files["avatar"] == 0 || texts["idol-group"] != "aespa" {
		t.Fatalf("saved files %+v, texts %+v", files, texts)
	}
	release := []string{"shape", shape, "bookmark-slot", "albums-1", "bookmark-artist", "IU", "bookmark-title", "Palette"}
	if got := b.save(edit, "", nil, append(release, "version", version())...); got != http.StatusOK {
		t.Fatalf("release from the calendar: %d", got)
	}
	refused("taken place", http.StatusUnprocessableEntity, "", nil, append(release, "version", version())...)

	conn, err := pgx.Connect(ctx, s.dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.Close(ctx) }()
	if _, err := conn.Exec(ctx, `UPDATE kpop_seasons SET status = 'closed', avatar_open_until_publish = false`); err != nil {
		t.Fatal(err)
	}
	refused("closed answers", http.StatusUnprocessableEntity, "", nil, "version", version(), "shape", shape, "idol-cap", "Winter")
	refused("closed picture", http.StatusUnprocessableEntity, "file-avatar", photo(), "version", version(), "shape", shape)
	refused("closed clearing", http.StatusUnprocessableEntity, "", nil, "version", version(), "shape", shape, "clear", "avatar")
	if _, err := conn.Exec(ctx, `UPDATE kpop_seasons SET avatar_open_until_publish = true`); err != nil {
		t.Fatal(err)
	}
	refused("answer beside the avatar", http.StatusUnprocessableEntity, "", nil, "version", version(), "shape", shape, "clear", "avatar", "idol-cap", "Winter")
	if got := b.save(edit, "", nil, "version", version(), "shape", shape, "clear", "avatar"); got != http.StatusOK {
		t.Fatalf("clear the avatar: %d", got)
	}
	if _, files, _ := ballot(); len(files) != 0 {
		t.Fatalf("cleared, but has %+v", files)
	}
}
