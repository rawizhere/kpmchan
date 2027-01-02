package store_test

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"slices"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"

	"github.com/rawizhere/pabochan/internal/board"
	"github.com/rawizhere/pabochan/internal/store"
	"github.com/rawizhere/pabochan/internal/store/storetest"
)

func anySeason(store.KpopSeason) error { return nil }

// write makes the edit of a BallotWrite. Without a state it keeps the answers.
func write(nick string, state json.RawMessage, hash []byte) func(store.KpopSeason, store.KpopBallot) (*store.BallotText, error) {
	return func(store.KpopSeason, store.KpopBallot) (*store.BallotText, error) {
		if state == nil {
			return nil, nil
		}
		return &store.BallotText{State: state, Hash: hash, Nick: nick}, nil
	}
}

func TestBallotWriteIsAllOrNothing(t *testing.T) {
	s, dsn := storetest.Open(t, storetest.Relaxed())
	seasonID, err := s.CreateSeason(ctx, store.KpopSeason{Slug: "atomic", Title: json.RawMessage(`{"en":"A"}`)})
	if err != nil {
		t.Fatal(err)
	}
	b, err := s.CreateBallot(ctx, store.KpopBallot{SeasonID: seasonID, PublicID: "atomic", EditSecretHash: []byte("h")}, anySeason)
	if err != nil {
		t.Fatal(err)
	}
	old, fresh := saveFile(t, s, "atomic-old"), saveFile(t, s, "atomic-new")
	if err := putFile(ctx, s, b.ID, "avatar", old, "old"); err != nil {
		t.Fatal(err)
	}
	if b, err = s.BallotByPublicID(ctx, b.PublicID); err != nil {
		t.Fatal(err)
	}
	actor := []byte("banned-actor")
	stale, current := b.Version+1, b.Version
	full := store.BallotWrite{
		ID: b.ID, Actor: actor, Version: &stale,
		Edit:   write("", json.RawMessage(`{"texts":{"a":"b"}}`), []byte("new")),
		Put:    []store.KpopBallotFile{{Slot: "avatar", FileID: fresh, SrcURL: "new"}},
		Poster: &fresh,
	}
	unchanged := func(step string) {
		t.Helper()
		files, err := s.ListBallotFiles(ctx, b.ID)
		if err != nil || len(files) != 1 || files[0].FileID != old {
			t.Fatalf("%s: files %+v %v", step, files, err)
		}
		now, err := s.BallotByPublicID(ctx, b.PublicID)
		if err != nil || now.Version != b.Version || now.PosterFileID != nil {
			t.Fatalf("%s: ballot %+v %v", step, now, err)
		}
	}
	if _, err := s.WriteBallot(ctx, full); !errors.Is(err, store.ErrBallotConflict) {
		t.Fatalf("stale: %v", err)
	}
	unchanged("stale")

	full.Version = &current
	refused := errors.New("closed")
	accept := full.Edit
	full.Edit = func(store.KpopSeason, store.KpopBallot) (*store.BallotText, error) { return nil, refused }
	if _, err := s.WriteBallot(ctx, full); !errors.Is(err, refused) {
		t.Fatalf("closed: %v", err)
	}
	unchanged("closed")

	full.Edit = accept
	broken := full
	broken.Put = append(broken.Put, store.KpopBallotFile{Slot: "x", FileID: -1})
	if _, err := s.WriteBallot(ctx, broken); err == nil {
		t.Fatal("missing file was accepted")
	}
	unchanged("broken file")

	sqlExec(t, dsn, `INSERT INTO bans (actor, reason, created_by, expires_at) VALUES ($1, 'r', 'mod', now() + interval '1 day')`, actor)
	if _, err := s.WriteBallot(ctx, full); !errors.As(err, new(board.Banned)) {
		t.Fatalf("banned: %v", err)
	}
	unchanged("banned")
	sqlExec(t, dsn, `DELETE FROM bans`)

	got, err := s.WriteBallot(ctx, full)
	if err != nil || got.Version != b.Version+1 {
		t.Fatalf("accepted: %+v %v", got, err)
	}
}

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
	state1 := json.RawMessage(`{"texts":{"soty-cap":"song-a"}}`)
	hash1 := sha256.Sum256(state1)
	b, err := s.CreateBallot(ctx, store.KpopBallot{
		SeasonID:       seasonID,
		PublicID:       "pub-1",
		EditSecretHash: rawHash[:],
		AuthorNick:     "anon",
		State:          state1,
		StateHash:      hash1[:],
	}, anySeason)
	if err != nil {
		t.Fatal(err)
	}

	edit := func(version int, nick string, state json.RawMessage, hash []byte) store.BallotWrite {
		return store.BallotWrite{ID: b.ID, Version: &version, Edit: write(nick, state, hash)}
	}
	got, err := s.WriteBallot(ctx, edit(b.Version, "anon", state1, hash1[:]))
	if err != nil || got.Changed || got.Version != b.Version {
		t.Fatalf("same hash: %+v err=%v", got, err)
	}

	state2 := json.RawMessage(`{"texts":{"soty-cap":"song-b","aoty-cap":"alb-1"}}`)
	hash2 := sha256.Sum256(state2)
	got, err = s.WriteBallot(ctx, edit(b.Version, "anon2", state2, hash2[:]))
	if err != nil || !got.Changed || got.Version != b.Version+1 {
		t.Fatalf("new state: %+v err=%v", got, err)
	}

	if _, err := s.WriteBallot(ctx, edit(b.Version, "stale", state1, hash1[:])); !errors.Is(err, store.ErrBallotConflict) {
		t.Fatalf("expected ErrBallotConflict, got %v", err)
	}

	fID := saveFile(t, s, "ballot-img")
	if err := putFile(ctx, s, b.ID, "avatar", fID, "https://example.com/a.jpg"); err != nil {
		t.Fatal(err)
	}
	se, err := s.SeasonByID(ctx, seasonID)
	if err != nil {
		t.Fatal(err)
	}
	mutate := func(_ store.KpopSeason, answered []string) (json.RawMessage, error) {
		slices.Sort(answered)
		if want := []string{"aoty-cap", "avatar", "soty-cap"}; !slices.Equal(answered, want) {
			t.Errorf("answered %v, want %v", answered, want)
		}
		return json.RawMessage(`{}`), nil
	}
	if err := s.UpdateSeasonSchema(ctx, seasonID, se.SchemaRev, mutate); err != nil {
		t.Fatal(err)
	}
	if err := s.UpdateSeasonSchema(ctx, seasonID, se.SchemaRev, mutate); !errors.Is(err, store.ErrSeasonChanged) {
		t.Fatalf("a stale editor saved over a newer revision: %v", err)
	}

	sqlExec(t, dsn, `DELETE FROM kpop_ballots WHERE id = $1`, b.ID)
	sqlExec(t, dsn, fmt.Sprintf(`DO $$ BEGIN IF EXISTS (SELECT 1 FROM kpop_ballot_files WHERE ballot_id = %d) THEN RAISE EXCEPTION 'orphan ballot file'; END IF; END $$`, b.ID))
}

func TestDropUnusedFilesProtectsKpopRefs(t *testing.T) {
	s, dsn := storetest.Open(t, storetest.Relaxed())

	fBallot := saveFile(t, s, "k1")
	fPoster := saveFile(t, s, "k2")
	fArtist := saveFile(t, s, "a") // a real looking checksum, for the links in the results
	fMV := saveFile(t, s, "k4")
	fAgency := saveFile(t, s, "k5")
	fIdol := saveFile(t, s, "k6")
	fTrack := saveFile(t, s, "k7")
	fMusic := saveFile(t, s, "k8")
	fOrphan := saveFile(t, s, "k9")

	seasonID, err := s.CreateSeason(ctx, store.KpopSeason{
		Slug:        "gc-test",
		Title:       json.RawMessage(`{"en":"GC"}`),
		MusicConfig: json.RawMessage(fmt.Sprintf(`{"audio_file_id":%d}`, fMusic)),
	})
	if err != nil {
		t.Fatal(err)
	}
	b, err := s.CreateBallot(ctx, store.KpopBallot{
		SeasonID:       seasonID,
		PublicID:       "gc-pub",
		EditSecretHash: []byte("hash"),
	}, anySeason)
	if err != nil {
		t.Fatal(err)
	}
	if err := putFile(ctx, s, b.ID, "slot1", fBallot, ""); err != nil {
		t.Fatal(err)
	}
	if _, err := s.WriteBallot(ctx, store.BallotWrite{ID: b.ID, Edit: write("", nil, nil), Poster: &fPoster}); err != nil {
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

	storetest.Board(t, s, "kpop", nil)
	results := fmt.Sprintf(`SELECT %d, '', '{}', '{}', jsonb_build_object('img', '/media/' || sha256 || '.png', 'note', 'see "/media/' || sha256 || '" and https://x/media/' || sha256),
		'{}', '{}', ARRAY[id] FROM files WHERE id = %d`, seasonID, fArtist)
	sqlExec(t, dsn, `INSERT INTO kpop_season_snapshots (season_id, rules_version, schema_json, layout_json, wrapped_json, details_json, cues_json, file_ids) `+results)
	before, err := s.SeasonSnapshot(ctx, seasonID)
	if err != nil {
		t.Fatal(err)
	}
	banned := []int64{fBallot, fPoster, fArtist, fMV, fAgency, fIdol, fTrack, fMusic}
	epoch := s.SeasonEpoch()
	for _, id := range banned {
		if id == fPoster { // the picture in it was banned just before
			if b, err = s.BallotByPublicID(ctx, b.PublicID); err != nil || b.PosterFileID != nil {
				t.Fatalf("a poster with a banned picture stayed: %+v %v", b, err)
			}
		}
		op := post(t, s, store.NewPost{Body: "x", Files: []store.Attachment{{FileID: id}}})
		if _, err := s.Moderate(ctx, storetest.Admin, op, store.Verdict{BanFiles: true}); err != nil {
			t.Fatal(err)
		}
	}
	if s.SeasonEpoch() == epoch {
		t.Fatal("the season kept the banned soundtrack in memory")
	}
	var was, is struct{ Img, Note string }
	after, err := s.SeasonSnapshot(ctx, seasonID)
	if err != nil {
		t.Fatal(err)
	}
	if err := errors.Join(json.Unmarshal(before.WrappedJSON, &was), json.Unmarshal(after.WrappedJSON, &is)); err != nil || is.Img != "" || was.Note == "" || is.Note != was.Note {
		t.Fatalf("a ban must take the picture out of the results and leave the note: %+v, %v", is, err)
	}
	sqlExec(t, dsn, `UPDATE kpop_seasons SET status = 'closed'`)
	sqlExec(t, dsn, `DELETE FROM kpop_season_snapshots`)
	se, err := s.SeasonByID(ctx, seasonID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.SaveSeasonSnapshot(ctx, se, true, func(store.SeasonInputs) (store.KpopSeasonSnapshot, error) {
		before.SeasonID = 0
		return before, nil
	}); err == nil {
		t.Fatal("results with a banned picture were published")
	}
	if err := putFile(ctx, s, b.ID, "slot1", fBallot, ""); err == nil {
		t.Fatal("a banned file went into a ballot")
	}
	removed = nil
	if err := s.DropUnusedFiles(ctx, func(f board.File) error {
		removed = append(removed, f.ID)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	slices.Sort(removed)
	if !slices.Equal(removed, banned) {
		t.Fatalf("banned files %v, removed %v", banned, removed)
	}
}

func TestFreezeLocksModeration(t *testing.T) {
	db := storetest.New(t, storetest.Relaxed())
	id, err := db.CreateSeason(ctx, store.KpopSeason{Slug: "test", Status: "closed"})
	if err != nil {
		t.Fatal(err)
	}
	se, err := db.SeasonByID(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	b, err := db.CreateBallot(ctx, store.KpopBallot{SeasonID: id, PublicID: "one", EditSecretHash: []byte("test")}, anySeason)
	if err != nil {
		t.Fatal(err)
	}
	stop := errors.New("stop build")
	_, err = db.SaveSeasonSnapshot(ctx, se, true, func(in store.SeasonInputs) (store.KpopSeasonSnapshot, error) {
		if len(in.Ballots) != 1 || in.Ballots[0].Excluded {
			t.Fatal("missing ballot")
		}
		wait, cancel := context.WithTimeout(ctx, 150*time.Millisecond)
		defer cancel()
		if err := db.SetBallotExcluded(wait, nil, b.ID, true); err == nil || wait.Err() == nil {
			t.Fatalf("expected moderation to wait, got %v", err)
		}
		return store.KpopSeasonSnapshot{}, stop
	})
	if !errors.Is(err, stop) {
		t.Fatal(err)
	}
	if err := db.SetBallotExcluded(ctx, nil, b.ID, true); err != nil {
		t.Fatal(err)
	}
	if _, err := db.SeasonSnapshot(ctx, id); !errors.Is(err, board.ErrNotFound) {
		t.Fatalf("aborted snapshot visible: %v", err)
	}
}

func TestFrozenResultsArePublished(t *testing.T) {
	db := storetest.New(t, storetest.Relaxed())
	id, err := db.CreateSeason(ctx, store.KpopSeason{Slug: "test", Status: "closed"})
	if err != nil {
		t.Fatal(err)
	}
	builds := 0
	season := func() store.KpopSeason {
		t.Helper()
		se, err := db.SeasonByID(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		return se
	}
	save := func(publish bool) {
		t.Helper()
		se := season()
		if _, err := db.SaveSeasonSnapshot(ctx, se, publish, func(store.SeasonInputs) (store.KpopSeasonSnapshot, error) {
			builds++
			empty := json.RawMessage(`{}`)
			return store.KpopSeasonSnapshot{SchemaJSON: empty, LayoutJSON: empty, WrappedJSON: empty, CuesJSON: empty, DetailsJSON: json.RawMessage(fmt.Sprintf(`{"build":%d}`, builds))}, nil
		}); err != nil {
			t.Fatal(err)
		}
	}
	save(false)
	if err := db.SetSeasonStatus(ctx, id, season().SchemaRev, "open"); err != nil {
		t.Fatal(err)
	}
	if _, err := db.SeasonSnapshot(ctx, id); !errors.Is(err, board.ErrNotFound) {
		t.Fatalf("an open season kept its frozen results: %v", err)
	}
	if err := db.SetSeasonStatus(ctx, id, season().SchemaRev, "closed"); err != nil {
		t.Fatal(err)
	}
	save(false)
	if err := db.UpdateSeasonSlides(ctx, id, season().SchemaRev, json.RawMessage(`{}`)); err == nil {
		t.Fatal("frozen results changed")
	}
	save(true)
	sn, err := db.SeasonSnapshot(ctx, id)
	if err != nil || builds != 2 || string(sn.DetailsJSON) != `{"build": 2}` {
		t.Fatalf("published %s after %d builds, %v", sn.DetailsJSON, builds, err)
	}
	if se := season(); se.Status != "published" {
		t.Fatalf("status %q", se.Status)
	}
}

func putFile(ctx context.Context, s *store.Store, ballotID int64, slot string, fileID int64, srcURL string) error {
	_, err := s.WriteBallot(ctx, store.BallotWrite{ID: ballotID, Edit: write("", nil, nil), Put: []store.KpopBallotFile{{Slot: slot, FileID: fileID, SrcURL: srcURL}}})
	return err
}
