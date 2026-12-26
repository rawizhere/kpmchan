package store_test

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"os"
	"path/filepath"
	"testing"

	"github.com/rawizhere/kpmchan/internal/media"
	"github.com/rawizhere/kpmchan/internal/store"
	"github.com/rawizhere/kpmchan/internal/store/storetest"
)

func TestSimilarBan(t *testing.T) {
	settings := storetest.Relaxed()
	s := storetest.New(t, settings)
	storetest.Board(t, s, "kpop", nil)
	a, b := testFile("a"), testFile("b")
	a.Fingerprint = 0x456789ab01234567
	b.Fingerprint = a.Fingerprint ^ 127
	keep := func() error { return nil }
	id, err := s.SaveFile(ctx, a, keep)
	if err != nil {
		t.Fatal(err)
	}
	op := post(t, s, store.NewPost{Body: "first", Files: []store.Attachment{{FileID: id}}})
	if _, err := s.Moderate(ctx, storetest.Admin, op, store.Verdict{BanFiles: true, Delete: true}); err != nil {
		t.Fatal(err)
	}
	copyID, err := s.SaveFile(ctx, b, keep)
	if err != nil {
		t.Fatal(err)
	}
	settings.SimilarBans = true
	if err := s.SaveSettings(ctx, storetest.Admin, settings); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SaveFile(ctx, b, keep); err == nil {
		t.Fatal("accepted copy")
	}
	if _, err := s.CreatePost(ctx, store.NewPost{Board: "kpop", Staff: storetest.Admin, Subject: "copy", Files: []store.Attachment{{FileID: copyID}}}); err == nil {
		t.Fatal("reattached copy")
	}
	saveFile(t, s, "c")
}

func TestCleanMedia(t *testing.T) {
	s, dsn := storetest.Open(t, storetest.Relaxed())
	storetest.Board(t, s, "kpop", nil)
	root := t.TempDir()
	lib, err := media.Open(root)
	if err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	img := image.NewGray(image.Rect(0, 0, 100, 100))
	for y := range 100 {
		for x := range 50 {
			img.SetGray(x, y, color.Gray{Y: 200})
		}
	}
	if err := jpeg.Encode(&buf, img, nil); err != nil {
		t.Fatal(err)
	}
	clean, err := lib.Stage(ctx, bytes.NewReader(buf.Bytes()), "x.jpg", storetest.Relaxed())
	if err != nil {
		t.Fatal(err)
	}
	defer clean.Discard()
	id, err := s.SaveFile(ctx, clean.File, clean.Keep)
	if err != nil {
		t.Fatal(err)
	}
	dirty := append(buf.Bytes(), []byte("GPS")...)
	old := clean.File
	old.SHA256 = fmt.Sprintf("%x", sha256.Sum256(dirty))
	path, err := lib.Source(old.SourceName())
	if err != nil {
		t.Fatal(err)
	}
	if err = os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	oldID, err := s.SaveFile(ctx, old, func() error { return os.WriteFile(path, dirty, 0o600) })
	if err != nil {
		t.Fatal(err)
	}
	op := post(t, s, store.NewPost{Body: "legacy", Files: []store.Attachment{{FileID: oldID}}})
	sqlExec(t, dsn, `UPDATE files SET clean_after=now(), fingerprint=0 WHERE id=$1`, oldID)
	if err = s.CleanMedia(ctx, lib); err != nil {
		t.Fatal(err)
	}
	if got := thread(t, s, op).Posts[0].Files[0].ID; got != id {
		t.Fatal(got)
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatal("original lost before collection", err)
	}
	lib, err = media.Open(root)
	if err != nil {
		t.Fatal(err)
	}
	if err = s.DropUnusedFiles(ctx, lib.Remove); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("old original still public")
	}
	for _, thumb := range []bool{false, true} {
		name, err := s.MediaAlias(ctx, old.SourceName(), thumb)
		if err != nil || name != clean.File.SourceName() {
			t.Fatal(name, err)
		}
	}
	if err = s.CleanMedia(ctx, lib); err != nil {
		t.Fatal(err)
	}
	sqlExec(t, dsn, `DO $$ BEGIN IF NOT EXISTS(SELECT FROM files WHERE fingerprint<>0 AND clean_after IS NULL) THEN RAISE EXCEPTION 'missing hash'; END IF; END $$`)
}
