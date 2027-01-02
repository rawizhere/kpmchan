package awards

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/rawizhere/pabochan/internal/board"
	"github.com/rawizhere/pabochan/internal/kpop"
	"github.com/rawizhere/pabochan/internal/kpopmaxxing"
	"github.com/rawizhere/pabochan/internal/media"
	"github.com/rawizhere/pabochan/internal/store"
)

const source2026 = "kpopmaxxing-2026"

// Import2026 loads the standalone 2026 season and publishes it. A second run only adds what is missing,
// so edits that staff made after the first one stay. Without files the season has no pictures.
func Import2026(ctx context.Context, db *store.Store, library *media.Library, in kpopmaxxing.Legacy2026, filesDir string) error {
	im := importer{db: db, library: library, dir: filesDir, artists: make(map[string]int64), saved: make(map[string]savedFile)}
	se, err := im.season(ctx, in)
	if err != nil {
		return err
	}
	if se.Status == "archived" {
		return errors.New("cannot import into an archived season")
	}
	agencies, err := im.agencies(ctx, in.Agencies)
	if err != nil {
		return fmt.Errorf("agencies: %w", err)
	}
	if err := im.groups(ctx, in.Artists, agencies); err != nil {
		return fmt.Errorf("artists: %w", err)
	}
	if err := im.idols(ctx, in.Idols); err != nil {
		return fmt.Errorf("idols: %w", err)
	}
	if err := im.mvs(ctx, in.MVs); err != nil {
		return fmt.Errorf("mvs: %w", err)
	}
	if err := im.songs(ctx, se.ID, in.Songs, in.Albums); err != nil {
		return fmt.Errorf("songs: %w", err)
	}
	added, err := im.ballots(ctx, se, in.Forms)
	if err != nil {
		return fmt.Errorf("ballots: %w", err)
	}
	if !se.PublicResults() {
		if err := db.SetSeasonStatus(ctx, se.ID, se.SchemaRev, "closed"); err != nil {
			return err
		}
		if se, err = db.SeasonByID(ctx, se.ID); err != nil {
			return err
		}
	}
	rev, err := Save(ctx, db, kpop.NewService(kpop.NewStoreAdapter(db, library), kpop.ServiceOptions{}), se, true)
	if err != nil {
		return err
	}
	slog.InfoContext(ctx, "kpop 2026 import complete", "ballots", len(in.Forms), "added", added, "pictures", len(im.saved), "schema_rev", rev)
	return nil
}

type savedFile struct {
	id  int64
	url string
}

type importer struct {
	db      *store.Store
	library *media.Library
	dir     string
	artists map[string]int64 // by slug and by kpop.Normalize(name)
	saved   map[string]savedFile
}

func (im *importer) season(ctx context.Context, in kpopmaxxing.Legacy2026) (store.KpopSeason, error) {
	schema := kpopmaxxing.Build2026Schema()
	se, err := im.db.SeasonBySlug(ctx, schema.Slug)
	if !errors.Is(err, board.ErrNotFound) {
		return se, err
	}
	schema.MinFill = in.MinFill
	raw, err := json.Marshal(schema)
	if err != nil {
		return se, err
	}
	title, err := json.Marshal(schema.Title)
	if err != nil {
		return se, err
	}
	curations, err := json.Marshal(kpopmaxxing.CurationConfig{Outfits: in.Outfits, Events: in.Events})
	if err != nil {
		return se, err
	}
	id, err := im.db.CreateSeason(ctx, store.KpopSeason{
		Slug: schema.Slug, Title: title, Status: "closed", DeadlineAt: in.Deadline, Timezone: in.Timezone,
		MinFill: in.MinFill, AvatarOpenUntilPub: true, Schema: raw, SchemaRev: schema.Rev, Curations: curations,
	})
	if err != nil {
		return se, err
	}
	return im.db.SeasonByID(ctx, id)
}

// picture stores a file of the bundle once. A broken picture is skipped, a missing one means a wrong folder.
func (im *importer) picture(ctx context.Context, name string) (savedFile, error) {
	if name == "" || im.library == nil {
		return savedFile{}, nil
	}
	if f, ok := im.saved[name]; ok {
		return f, nil
	}
	f, err := os.Open(filepath.Join(im.dir, filepath.Base(name)))
	if err != nil {
		return savedFile{}, err
	}
	defer func() { _ = f.Close() }()
	staged, err := im.library.Stage(ctx, f, name, im.db.Settings())
	var id int64
	if err == nil {
		defer staged.Discard()
		id, err = im.db.SaveFile(ctx, staged.File, staged.Keep)
	}
	if _, refused := errors.AsType[board.Invalid](err); refused { // broken or banned
		slog.WarnContext(ctx, "kpop 2026 import: picture skipped", "file", name, "err", err)
		return savedFile{}, nil
	}
	if err != nil {
		return savedFile{}, fmt.Errorf("save %s: %w", name, err)
	}
	im.saved[name] = savedFile{id: id, url: "/media/" + staged.File.SourceName()}
	return im.saved[name], nil
}

func (im *importer) pictureID(ctx context.Context, name string) (*int64, error) {
	f, err := im.picture(ctx, name)
	if err != nil || f.id == 0 {
		return nil, err
	}
	return &f.id, nil
}

// addPicture gives a catalog entry that an earlier import or staff made the picture it lacks.
func addPicture(ctx context.Context, im *importer, have **int64, name string, save func() error) (err error) {
	if *have != nil {
		return nil
	}
	if *have, err = im.pictureID(ctx, name); err != nil || *have == nil {
		return err
	}
	return save()
}

func (im *importer) agencies(ctx context.Context, rows []kpopmaxxing.LegacyAgency) (map[string]int64, error) {
	have, err := im.db.ListKpopAgencies(ctx)
	if err != nil {
		return nil, err
	}
	ids, known := make(map[string]int64), make(map[string]store.KpopAgency)
	for _, a := range have {
		ids[a.Slug] = a.ID
		if a.ManualOverride {
			known[a.Slug] = a
		}
	}
	for _, holding := range []bool{true, false} { // holdings first, their labels point at them
		for _, a := range rows {
			slug := kpop.Normalize(a.Name)
			if (a.Holding == "") != holding {
				continue
			}
			if row, ok := known[slug]; ok {
				if err := addPicture(ctx, im, &row.LogoFileID, a.Logo, func() error { return im.db.EditKpopAgency(ctx, row) }); err != nil {
					return nil, err
				}
				continue
			}
			row := store.KpopAgency{Slug: slug, Name: a.Name, ManualOverride: true}
			if id, ok := ids[kpop.Normalize(a.Holding)]; ok {
				row.HoldingID = &id
			}
			if row.LogoFileID, err = im.pictureID(ctx, a.Logo); err != nil {
				return nil, err
			}
			if ids[slug], err = im.db.UpsertKpopAgency(ctx, row); err != nil {
				return nil, err
			}
		}
	}
	return ids, nil
}

// groups merges by name into the artists that the release calendar already has.
func (im *importer) groups(ctx context.Context, rows []kpopmaxxing.LegacyArtist, agencies map[string]int64) error {
	have, err := im.db.ListKpopArtists(ctx)
	if err != nil {
		return err
	}
	known := make(map[int64]store.KpopArtist)
	for _, a := range have {
		if a.ManualOverride {
			known[a.ID] = a
		}
		if key := kpop.Normalize(a.Name); im.artists[key] == 0 || a.Slug != nil {
			im.artists[key] = a.ID
		}
	}
	for _, a := range have {
		if a.Slug != nil {
			im.artists[*a.Slug] = a.ID
		}
	}
	now := time.Now()
	for _, main := range []bool{true, false} { // groups first, their subunits point at them
		for _, a := range rows {
			if (a.Parent == "") != main {
				continue
			}
			id := cmp.Or(im.artists[a.Slug], im.artists[kpop.Normalize(a.Name)])
			if row, ok := known[id]; ok {
				if err := addPicture(ctx, im, &row.PhotoFileID, a.Photo, func() error { return im.db.EditKpopArtist(ctx, row) }); err != nil {
					return err
				}
			} else {
				row := store.KpopArtist{
					ID: id, Name: a.Name, NameKO: a.NameKO, Fandom: a.Fandom, DebutDate: a.Debut, DisbandedDate: a.Disbanded,
					CompanyRaw: a.Agency, Source: source2026, ManualOverride: true,
				}
				if a.Slug != "" {
					row.Slug = &a.Slug
				}
				if parent := im.artists[a.Parent]; parent != 0 && !main {
					row.ParentArtistID, row.Kind = &parent, "subunit"
				}
				if agency := agencies[kpop.Normalize(a.Agency)]; agency != 0 {
					row.AgencyIDs = []int64{agency}
				}
				if a.Popularity != nil {
					row.SpotifyPop, row.SpotifyPopAt = a.Popularity, &now
				}
				if row.PhotoFileID, err = im.pictureID(ctx, a.Photo); err != nil {
					return err
				}
				if id, err = im.db.UpsertKpopArtist(ctx, row); err != nil {
					return fmt.Errorf("%s: %w", a.Name, err)
				}
			}
			im.artists[kpop.Normalize(a.Name)] = id
			if a.Slug != "" {
				im.artists[a.Slug] = id
			}
		}
	}
	return nil
}

func (im *importer) idols(ctx context.Context, rows []kpopmaxxing.LegacyIdol) error {
	have, err := im.db.ListKpopIdols(ctx)
	if err != nil {
		return err
	}
	known := make(map[string]store.KpopIdol)
	for _, i := range have {
		if i.ManualOverride {
			known[i.Slug] = i
		}
	}
	for _, i := range rows {
		if row, ok := known[i.Slug]; ok {
			if err := addPicture(ctx, im, &row.PhotoFileID, i.Photo, func() error { return im.db.EditKpopIdol(ctx, row) }); err != nil {
				return err
			}
			continue
		}
		profile, err := json.Marshal(kpop.IdolProfile{
			RealName: i.Real, RealNameKO: i.RealKO, HeightCM: i.HeightCM, MBTI: i.MBTI,
			Country: i.Country, City: i.City, DebutDate: i.Debut, BirthDate: i.Birth,
		})
		if err != nil {
			return err
		}
		row := store.KpopIdol{Slug: i.Slug, Stage: i.Stage, Profile: profile, Source: source2026, ManualOverride: true}
		if id := im.artists[i.Artist]; id != 0 {
			row.MainArtistID = &id
		}
		for _, g := range i.Groups {
			if id := im.artists[g]; id != 0 {
				row.ArtistIDs = append(row.ArtistIDs, id)
			}
		}
		if row.PhotoFileID, err = im.pictureID(ctx, i.Photo); err != nil {
			return err
		}
		if _, err := im.db.UpsertKpopIdol(ctx, row); err != nil {
			return fmt.Errorf("%s: %w", i.Slug, err)
		}
	}
	return nil
}

func (im *importer) mvs(ctx context.Context, rows []kpopmaxxing.LegacyMV) error {
	have, err := im.db.ListKpopMVs(ctx)
	if err != nil {
		return err
	}
	type video struct{ youtube, title string } // one video can hold two songs
	known := make(map[video]store.KpopMV)
	for _, mv := range have {
		if mv.PostID == nil {
			known[video{mv.YouTube, mv.Title}] = mv
		}
	}
	for _, mv := range rows {
		if row, ok := known[video{mv.YouTube, mv.Title}]; ok {
			save := func() error {
				_, err := im.db.UpsertKpopMV(ctx, row)
				return err
			}
			if err := addPicture(ctx, im, &row.MVCoverFileID, mv.Cover, save); err != nil {
				return err
			}
			continue
		}
		// The old data has no dates, so its videos are filed under the start of the season's year.
		row := store.KpopMV{Day: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC), Artist: mv.Artist, Title: mv.Title, YouTube: mv.YouTube, MVAliases: mv.Aliases}
		if id := im.artists[kpop.Normalize(mv.Artist)]; id != 0 {
			row.ArtistID = &id
		}
		if row.MVCoverFileID, err = im.pictureID(ctx, mv.Cover); err != nil {
			return err
		}
		if _, err := im.db.UpsertKpopMV(ctx, row); err != nil {
			return fmt.Errorf("%s: %w", mv.YouTube, err)
		}
	}
	return nil
}

func (im *importer) songs(ctx context.Context, seasonID int64, songs []kpopmaxxing.LegacySong, albums []kpopmaxxing.LegacyAlbum) error {
	in, err := im.db.SeasonInputs(ctx, seasonID)
	if err != nil {
		return err
	}
	matched := make(map[[2]string]bool)
	for _, m := range in.Matches {
		matched[[2]string{m.Kind, m.Key}] = true
	}
	match := func(m store.KpopSeasonMatch) error {
		if m.URI == "" || matched[[2]string{m.Kind, m.Key}] {
			return nil
		}
		m.SeasonID = seasonID
		return im.db.UpsertSeasonMatch(ctx, m)
	}
	have, err := im.db.ListKpopTracks(ctx)
	if err != nil {
		return err
	}
	known := make(map[string]bool)
	for _, t := range have {
		known[t.SongKey] = t.TrackID != ""
	}
	for _, t := range songs {
		row := store.KpopTrack{SongKey: t.Key, TrackID: t.TrackID, Artist: t.Artist, Name: t.Name, Plays: t.Plays, PlaysSource: t.PlaysSource, PlaysDate: t.PlaysDate}
		if t.URI != "" {
			row.URI = &t.URI
		}
		if t.Plays != nil {
			row.PlaysStatus = "ok"
		}
		if !known[t.Key] { // staff may have corrected the rest
			if err := im.db.UpsertKpopTrack(ctx, row); err != nil {
				return fmt.Errorf("%s: %w", t.Key, err)
			}
		}
		if err := match(store.KpopSeasonMatch{Kind: "song", Key: t.Key, URI: t.URI, How: t.How}); err != nil {
			return err
		}
	}
	for _, a := range albums {
		if err := match(store.KpopSeasonMatch{Kind: "album", Key: a.Key, URI: a.URI, How: a.How, Tracks: a.Tracks}); err != nil {
			return err
		}
	}
	return nil
}

func (im *importer) ballots(ctx context.Context, se store.KpopSeason, forms []kpopmaxxing.LegacyForm) (added int, err error) {
	for _, form := range forms {
		b, err := form.Ballot(se.Slug)
		if err != nil {
			return added, err
		}
		row, err := im.db.BallotByLegacyID(ctx, form.ID)
		if errors.Is(err, board.ErrNotFound) {
			row, err = im.addBallot(ctx, se, form, b)
			added++
		}
		if err != nil {
			return added, err
		}
		if row.DeletedAt != nil || row.Version > 1 { // staff deleted it, or it has its pictures
			continue
		}
		if err := im.ballotFiles(ctx, row, form); err != nil {
			return added, err
		}
	}
	return added, nil
}

func (im *importer) addBallot(ctx context.Context, se store.KpopSeason, form kpopmaxxing.LegacyForm, b kpopmaxxing.Ballot) (store.KpopBallot, error) {
	state, err := json.Marshal(b.State)
	if err != nil {
		return store.KpopBallot{}, err
	}
	// Nobody gets the secret, so an imported ballot stays read-only.
	_, secretHash, err := kpopmaxxing.GenerateEditSecret()
	if err != nil {
		return store.KpopBallot{}, err
	}
	nick := kpopmaxxing.Author(b.State)
	if nick == "" {
		nick = "Anonymous"
	}
	return im.db.CreateBallot(ctx, store.KpopBallot{
		SeasonID: se.ID, PublicID: b.ID, EditSecretHash: secretHash, LegacyID: &form.ID, AuthorNick: nick,
		State: state, StateHash: kpopmaxxing.StateHash(b.State), Excluded: b.Excluded,
		CreatedAt: unixTime(form.Created), UpdatedAt: unixTime(form.Updated),
	}, func(store.KpopSeason) error { return nil })
}

func (im *importer) ballotFiles(ctx context.Context, row store.KpopBallot, form kpopmaxxing.LegacyForm) error {
	w := store.BallotWrite{ID: row.ID, Version: &row.Version, Edit: func(store.KpopSeason, store.KpopBallot) (*store.BallotText, error) { return nil, nil }}
	for field, name := range form.Images {
		f, err := im.picture(ctx, name)
		if err != nil {
			return err
		}
		if f.id != 0 {
			w.Put = append(w.Put, store.KpopBallotFile{Slot: strings.TrimSuffix(field, "-img"), FileID: f.id, SrcURL: f.url})
		}
	}
	if row.PosterFileID == nil {
		var err error
		if w.Poster, err = im.pictureID(ctx, form.Poster); err != nil {
			return err
		}
	}
	_, err := im.db.WriteBallot(ctx, w)
	if errors.Is(err, store.ErrBallotConflict) { // staff edited it in the meantime, and their edit stays
		return nil
	}
	return err
}

func unixTime(sec float64) time.Time {
	if sec <= 0 {
		return time.Time{}
	}
	whole, frac := math.Modf(sec)
	return time.Unix(int64(whole), int64(frac*1e9))
}
