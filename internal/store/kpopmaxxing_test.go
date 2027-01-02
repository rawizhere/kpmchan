package store_test

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"

	"github.com/rawizhere/pabochan/internal/board"
	"github.com/rawizhere/pabochan/internal/store"
	"github.com/rawizhere/pabochan/internal/store/storetest"
)

func TestKpopMigrationsUpDown(t *testing.T) {
	_, dsn := storetest.Open(t, storetest.Relaxed())
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()

	db := stdlib.OpenDBFromPool(pool)
	defer func() { _ = db.Close() }()

	files, err := fs.Sub(os.DirFS("migrations"), ".")
	if err != nil {
		t.Fatal(err)
	}
	provider, err := goose.NewProvider(goose.DialectPostgres, db, files)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := provider.DownTo(ctx, 31); err != nil {
		t.Fatalf("down to 31: %v", err)
	}
	if _, err := provider.Up(ctx); err != nil {
		t.Fatalf("re-apply up: %v", err)
	}
	var job string
	if err := pool.QueryRow(ctx, `SELECT job FROM sync_runs WHERE job = 'releases'`).Scan(&job); err != nil {
		t.Fatalf("missing releases row in sync_runs: %v", err)
	}
}

func TestBallotCASAndCascade(t *testing.T) {
	s, dsn := storetest.Open(t, storetest.Relaxed())

	changesBefore := s.Changes()
	seasonID, err := s.CreateSeason(ctx, store.KpopSeason{
		Slug:  "2026",
		Title: json.RawMessage(`{"en":"2026"}`),
	})
	if err != nil {
		t.Fatal(err)
	}
	if s.Changes() <= changesBefore {
		t.Fatal("CreateSeason did not bump page cache version")
	}

	rawHash := sha256.Sum256([]byte("secret"))
	state1 := json.RawMessage(`{"soty":"song-a"}`)
	hash1 := sha256.Sum256(state1)
	b, err := s.CreateBallot(ctx, store.KpopBallot{
		SeasonID:       seasonID,
		PublicID:       "pub-1",
		EditSecretHash: rawHash[:],
		AuthorNick:     "anon",
		State:          state1,
		StateHash:      hash1[:],
	})
	if err != nil {
		t.Fatal(err)
	}

	// Same state_hash skips version bump.
	ver, changed, err := s.SaveBallotState(ctx, b.ID, b.Version, "anon", state1, hash1[:])
	if err != nil || changed || ver != b.Version {
		t.Fatalf("same hash: ver=%d changed=%v err=%v", ver, changed, err)
	}

	// New state increments version.
	state2 := json.RawMessage(`{"soty":"song-b","aoty":"alb-1"}`)
	hash2 := sha256.Sum256(state2)
	ver, changed, err = s.SaveBallotState(ctx, b.ID, b.Version, "anon2", state2, hash2[:])
	if err != nil || !changed || ver != b.Version+1 {
		t.Fatalf("new state: ver=%d changed=%v err=%v", ver, changed, err)
	}

	// Stale version returns ErrBallotConflict.
	if _, _, err := s.SaveBallotState(ctx, b.ID, b.Version, "stale", state1, hash1[:]); !errors.Is(err, store.ErrBallotConflict) {
		t.Fatalf("expected ErrBallotConflict, got %v", err)
	}

	// AnsweredSlugs returns distinct top-level keys.
	slugs, err := s.AnsweredSlugs(ctx, seasonID)
	if err != nil || len(slugs) != 2 || slugs[0] != "aoty" || slugs[1] != "soty" {
		t.Fatalf("answered slugs: %v %v", slugs, err)
	}

	// Referenced file is cascaded out of kpop_ballot_files when ballot is deleted.
	fID := saveFile(t, s, "ballot-img")
	if err := s.PutBallotFile(ctx, b.ID, "avatar", fID, "https://example.com/a.jpg"); err != nil {
		t.Fatal(err)
	}
	sqlExec(t, dsn, `DELETE FROM kpop_ballots WHERE id = $1`, b.ID)
	sqlExec(t, dsn, fmt.Sprintf(`DO $$ BEGIN IF EXISTS (SELECT 1 FROM kpop_ballot_files WHERE ballot_id = %d) THEN RAISE EXCEPTION 'orphan ballot file'; END IF; END $$`, b.ID))
}

func TestDropUnusedFilesProtectsKpopRefs(t *testing.T) {
	s, dsn := storetest.Open(t, storetest.Relaxed())

	fBallot := saveFile(t, s, "k1")
	fPoster := saveFile(t, s, "k2")
	fArtist := saveFile(t, s, "k3")
	fMV := saveFile(t, s, "k4")
	fAgency := saveFile(t, s, "k5")
	fIdol := saveFile(t, s, "k6")
	fTrack := saveFile(t, s, "k7")
	fMusic := saveFile(t, s, "k8")
	fOrphan := saveFile(t, s, "k9")

	seasonID, err := s.CreateSeason(ctx, store.KpopSeason{
		Slug:        "gc-test",
		Title:       json.RawMessage(`{"en":"GC"}`),
		MusicConfig: json.RawMessage(fmt.Sprintf(`{"cues":[{"file_id":%d}]}`, fMusic)),
	})
	if err != nil {
		t.Fatal(err)
	}
	b, err := s.CreateBallot(ctx, store.KpopBallot{
		SeasonID:       seasonID,
		PublicID:       "gc-pub",
		EditSecretHash: []byte("hash"),
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.PutBallotFile(ctx, b.ID, "slot1", fBallot, ""); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SaveBallotPoster(ctx, b.ID, &fPoster); err != nil {
		t.Fatal(err)
	}
	if _, err := s.UpsertKpopArtist(ctx, store.KpopArtist{Name: "Artist", PhotoFileID: &fArtist}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.UpsertKpopMV(ctx, store.KpopMV{Day: time.Now().UTC(), Artist: "Artist", Kind: "mv", Title: "Title", YouTube: "yt1", MVCoverFileID: &fMV}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.UpsertKpopAgency(ctx, store.KpopAgency{Slug: "ag1", Name: "Agency", LogoFileID: &fAgency}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.UpsertKpopIdol(ctx, store.KpopIdol{Slug: "id1", Stage: "Idol", PhotoFileID: &fIdol}); err != nil {
		t.Fatal(err)
	}
	if err := s.UpsertKpopTrack(ctx, store.KpopTrack{SongKey: "sk1", Artist: "Artist", Name: "Song", ImgFileID: &fTrack}); err != nil {
		t.Fatal(err)
	}

	sqlExec(t, dsn, `UPDATE files SET touched_at = '-infinity'`)

	var removed []int64
	if err := s.DropUnusedFiles(ctx, func(f board.File) error {
		removed = append(removed, f.ID)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if len(removed) != 1 || removed[0] != fOrphan {
		t.Fatalf("expected only orphan %d removed, got %v", fOrphan, removed)
	}
}

func TestSaveKpopSettings(t *testing.T) {
	s := storetest.New(t, storetest.Relaxed())
	want := board.KpopSettings{
		Kpopmaxxing:     true,
		KpopmaxxingHome: true,
		KpopSyncEnabled: true,
		KpopSyncHours:   12,
		KpopPlaysHours:  48,
	}
	if err := s.SaveKpopSettings(ctx, storetest.Admin, want); err != nil {
		t.Fatal(err)
	}
	if got := s.Settings().KpopSettings; got != want {
		t.Fatalf("got %+v, want %+v", got, want)
	}
}
