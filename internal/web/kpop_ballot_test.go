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

func (b browser) send(method, path, field string, data []byte, fields ...string) int {
	b.t.Helper()
	var body bytes.Buffer
	form := multipart.NewWriter(&body)
	for i := 0; i < len(fields); i += 2 {
		_ = form.WriteField(fields[i], fields[i+1])
	}
	if field != "" {
		w, _ := form.CreateFormFile(field, "a.jpg")
		_, _ = w.Write(data)
	}
	_ = form.Close()
	req, _ := http.NewRequest(method, b.url+path, io.Reader(&body))
	req.Header.Set("Content-Type", form.FormDataContentType())
	req.Header.Set("Accept", "application/json")
	return b.do(req).status
}

func TestBallotWritePath(t *testing.T) {
	settings := board.DefaultSettings()
	settings.Kpopmaxxing = true
	s := newSite(t, settings)
	ctx := context.Background()
	schema, _ := json.Marshal(kpopmaxxing.Build2026Schema())
	seasonID, err := s.store.CreateSeason(ctx, store.KpopSeason{Slug: "2026", Title: json.RawMessage(`{"en":"S"}`), Status: "open", Schema: schema})
	if err != nil {
		t.Fatal(err)
	}
	b := s.browser()
	created := b.form("/kpopmaxxing/2026/ballots", "author_nick", "nick")
	edit := strings.TrimPrefix(created.url, s.url)
	ballot := func() (store.KpopBallot, []store.KpopBallotFile) {
		t.Helper()
		got, err := s.store.BallotByPublicID(ctx, edit[strings.LastIndex(edit, "/")+1:])
		if err != nil || got.SeasonID != seasonID {
			t.Fatalf("ballot at %s: %v", edit, err)
		}
		files, err := s.store.ListBallotFiles(ctx, got.ID)
		if err != nil {
			t.Fatal(err)
		}
		return got, files
	}
	first, _ := ballot()
	version := strconv.Itoa(first.Version)

	if got := b.send("POST", edit, "file-avatar", photo(), "version", "99"); got != http.StatusConflict {
		t.Fatalf("stale save: %d", got)
	}
	if _, files := ballot(); len(files) != 0 {
		t.Fatalf("stale save stored %+v", files)
	}
	if got := b.send("POST", edit, "file-avatar", []byte("not a picture"), "version", version, "idol-cap", "Karina"); got == http.StatusOK {
		t.Fatal("bad file accepted")
	}
	if got, files := ballot(); len(files) != 0 || got.Version != first.Version {
		t.Fatalf("bad file left version %d, files %+v", got.Version, files)
	}
	if got := b.send("POST", edit, "", nil, "version", version, "removed-cap", "x"); got != http.StatusConflict {
		t.Fatalf("an answer to a removed nomination gave %d", got)
	}
	if got := b.send("POST", edit, "file-avatar", photo(), "version", version, "idol-cap", "Karina", "idol-group", "aespa"); got != http.StatusOK {
		t.Fatalf("save: %d", got)
	}
	saved, files := ballot()
	var state kpopmaxxing.BallotState
	_ = json.Unmarshal(saved.State, &state)
	if saved.Version != first.Version+1 || len(files) != 1 || state.Texts["idol-group"] != "aespa" {
		t.Fatalf("saved version %d, files %+v, texts %+v", saved.Version, files, state.Texts)
	}
	if got := b.send("POST", edit+"/file/nope", "file", photo(), "version", strconv.Itoa(saved.Version)); got == http.StatusOK {
		t.Fatal("unknown slot accepted")
	}

	conn, err := pgx.Connect(ctx, s.dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.Close(ctx) }()
	if _, err := conn.Exec(ctx, `UPDATE kpop_seasons SET status = 'closed', avatar_open_until_publish = false`); err != nil {
		t.Fatal(err)
	}
	for name, got := range map[string]int{
		"save":   b.send("POST", edit, "", nil, "version", strconv.Itoa(saved.Version), "idol-cap", "Winter"),
		"upload": b.send("POST", edit+"/file/avatar", "file", photo(), "version", strconv.Itoa(saved.Version)),
		"delete": b.send("DELETE", edit+"/file/avatar?version="+strconv.Itoa(saved.Version), "", nil),
	} {
		if got < 400 {
			t.Errorf("%s on a closed season: %d", name, got)
		}
	}
	if after, files := ballot(); after.Version != saved.Version || len(files) != 1 {
		t.Fatalf("closed season changed the ballot")
	}
}
