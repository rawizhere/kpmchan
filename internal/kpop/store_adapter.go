package kpop

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/rawizhere/pabochan/internal/kpopmaxxing"
	"github.com/rawizhere/pabochan/internal/store"
)

type StoreAdapter struct {
	db *store.Store
}

func NewStoreAdapter(db *store.Store) *StoreAdapter {
	return &StoreAdapter{db: db}
}

func (a *StoreAdapter) LoadCatalog(ctx context.Context) (Snapshot, error) {
	if a.db == nil {
		return Snapshot{}, nil
	}
	rawArtists, err := a.db.ListKpopArtists(ctx)
	if err != nil {
		return Snapshot{}, err
	}
	rawAgencies, err := a.db.ListKpopAgencies(ctx)
	if err != nil {
		return Snapshot{}, err
	}
	rawIdols, err := a.db.ListKpopIdols(ctx)
	if err != nil {
		return Snapshot{}, err
	}
	rawMVs, err := a.db.ListKpopMVs(ctx)
	if err != nil {
		return Snapshot{}, err
	}
	rawTracks, err := a.db.ListKpopTracks(ctx)
	if err != nil {
		return Snapshot{}, err
	}

	popularity, err := a.db.KpopArtistPopularity(ctx)
	if err != nil {
		return Snapshot{}, err
	}
	var fileIDs []int64
	addFile := func(id *int64) {
		if id != nil {
			fileIDs = append(fileIDs, *id)
		}
	}
	for _, r := range rawArtists {
		addFile(r.PhotoFileID)
	}
	for _, r := range rawAgencies {
		addFile(r.LogoFileID)
	}
	for _, r := range rawIdols {
		addFile(r.PhotoFileID)
	}
	for _, r := range rawMVs {
		addFile(r.MVCoverFileID)
	}
	files, err := a.db.FileNamesByIDs(ctx, fileIDs)
	if err != nil {
		return Snapshot{}, err
	}
	mediaURL := func(id *int64) string {
		if id == nil || files[*id] == "" {
			return ""
		}
		return "/media/" + files[*id]
	}

	artists := make([]Artist, 0, len(rawArtists))
	artistNames := make(map[int64]string, len(rawArtists))
	for _, r := range rawArtists {
		ka := fromStoreArtist(r)
		artistNames[ka.ID] = ka.Name
		ka.Photo = mediaURL(r.PhotoFileID)
		if p, ok := popularity[ka.ID]; ok {
			ka.Popularity = p
		}
		artists = append(artists, ka)
	}

	agencyNames := make(map[int64]string, len(rawAgencies))
	for _, r := range rawAgencies {
		agencyNames[r.ID] = r.Name
	}
	agencies := make([]Agency, 0, len(rawAgencies))
	for _, r := range rawAgencies {
		ag := Agency{
			ID:             r.ID,
			Slug:           r.Slug,
			Name:           r.Name,
			Aliases:        r.Aliases,
			Logo:           mediaURL(r.LogoFileID),
			ManualOverride: r.ManualOverride,
			UpdatedAt:      r.UpdatedAt,
		}
		if r.HoldingID != nil {
			ag.Holding = agencyNames[*r.HoldingID]
		}
		agencies = append(agencies, ag)
	}

	idols := make([]Idol, 0, len(rawIdols))
	for _, r := range rawIdols {
		id := Idol{
			ID:             r.ID,
			Slug:           r.Slug,
			StageName:      r.Stage,
			WikidataID:     r.WikidataID,
			Photo:          mediaURL(r.PhotoFileID),
			Source:         r.Source,
			ManualOverride: r.ManualOverride,
			UpdatedAt:      r.UpdatedAt,
		}
		if r.MainArtistID != nil {
			id.ArtistID = *r.MainArtistID
			id.ArtistName = artistNames[*r.MainArtistID]
		}
		if err := json.Unmarshal(r.Profile, &id.IdolProfile); err != nil {
			return Snapshot{}, err
		}
		if id.BirthDate == "" && r.BirthYear != nil {
			id.BirthDate = strconv.Itoa(*r.BirthYear)
		}
		idols = append(idols, id)
	}

	mvs := make([]MV, 0, len(rawMVs))
	for _, r := range rawMVs {
		var artistID int64
		if r.ArtistID != nil {
			artistID = *r.ArtistID
		}
		artistName := r.Artist
		if artistName == "" && artistID != 0 {
			artistName = artistNames[artistID]
		}
		mvs = append(mvs, MV{
			ID:        r.ID,
			YouTubeID: r.YouTube,
			ArtistID:  artistID,
			Artist:    artistName,
			Title:     r.Title,
			Aliases:   r.MVAliases,
			Released:  r.Day.Format(time.DateOnly),
			Thumb:     mediaURL(r.MVCoverFileID),
		})
	}

	tracks := make([]Track, 0, len(rawTracks))
	for _, r := range rawTracks {
		var plays int64
		if r.Plays != nil {
			plays = *r.Plays
		}
		tracks = append(tracks, Track{
			SpotifyID: r.TrackID,
			Artist:    r.Artist,
			Title:     r.Name,
			Plays:     plays,

			PlaysSource: r.PlaysSource,
			PlaysDate:   r.PlaysDate,
		})
	}

	return Snapshot{
		Artists:  artists,
		Agencies: agencies,
		Idols:    idols,
		MVs:      mvs,
		Tracks:   tracks,
	}, nil
}

func (a *StoreAdapter) GetArtistsByIDs(ctx context.Context, ids []int64) ([]Artist, error) {
	if a.db == nil || len(ids) == 0 {
		return nil, nil
	}
	want := make(map[int64]struct{}, len(ids))
	for _, id := range ids {
		want[id] = struct{}{}
	}
	all, err := a.db.ListKpopArtists(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]Artist, 0, len(ids))
	for _, r := range all {
		if _, ok := want[r.ID]; ok {
			out = append(out, fromStoreArtist(r))
		}
	}
	return out, nil
}

func (a *StoreAdapter) SaveEnrichResults(ctx context.Context, results []EnrichResult) error {
	if a.db == nil {
		return nil
	}
	now := time.Now().UTC()
	for _, res := range results {
		if res.ManualOverride || res.ArtistID <= 0 {
			continue
		}
		var gen *int
		if res.Generation > 0 {
			g := res.Generation
			gen = &g
		}
		var parentID *int64
		if res.ParentArtistID > 0 {
			p := res.ParentArtistID
			parentID = &p
		}
		if err := a.db.UpdateKpopArtistEnrichment(ctx, store.KpopArtistEnrichment{
			ID:             res.ArtistID,
			MBID:           res.MusicBrainzID,
			WikidataID:     res.WikidataID,
			Aliases:        res.Aliases,
			NameKO:         res.NameKO,
			DebutDate:      res.DebutDate,
			DisbandedDate:  res.DisbandedDate,
			Fandom:         res.Fandom,
			SpotifyID:      res.SpotifyID,
			YouTubeID:      res.YouTubeID,
			Generation:     gen,
			ParentArtistID: parentID,
			CompanyRaw:     res.CompanyRaw,
			EnrichedAt:     now,
		}); err != nil {
			return err
		}
	}
	return nil
}

func (a *StoreAdapter) SaveIdols(ctx context.Context, idols []Idol) error {
	for _, id := range idols {
		profile, err := json.Marshal(id.IdolProfile)
		if err != nil {
			return err
		}
		row := store.KpopIdol{Slug: id.Slug, Stage: id.StageName, Source: id.Source, Profile: profile, WikidataID: id.WikidataID}
		if id.ArtistID > 0 {
			row.MainArtistID = &id.ArtistID
		}
		if len(id.BirthDate) >= 4 {
			if year, err := strconv.Atoi(id.BirthDate[:4]); err == nil {
				row.BirthYear = &year
			}
		}
		if _, err := a.db.UpsertKpopIdol(ctx, row); err != nil {
			return err
		}
	}
	return nil
}

func (a *StoreAdapter) SaveArtistPlays(ctx context.Context, plays []ArtistPlay) error {
	if a.db == nil {
		return nil
	}
	rows := make([]store.KpopArtistPlay, len(plays))
	for i, p := range plays {
		rows[i] = store.KpopArtistPlay{
			ArtistID: p.ArtistID, Source: p.Source,
			Monthly: p.MonthlyPlays, Total: p.TotalPlays, Daily: p.DailyPlays,
		}
	}
	return a.db.SaveKpopArtistPlays(ctx, rows)
}

func (a *StoreAdapter) ListUnenrichedArtistIDs(ctx context.Context, limit int) ([]int64, error) {
	if a.db == nil {
		return nil, nil
	}
	return a.db.ListUnenrichedArtistIDs(ctx, limit)
}

func (a *StoreAdapter) RecordSyncRun(ctx context.Context, run SyncRun) error {
	if a.db == nil {
		return nil
	}
	summary, _ := json.Marshal(map[string]any{"status": run.Status, "items": run.Items})
	return a.db.FinishSyncRun(ctx, run.Source, run.Error, summary)
}

func fromStoreArtist(r store.KpopArtist) Artist {
	var slug, debut string
	if r.Slug != nil {
		slug = *r.Slug
	}
	if r.DebutYear != nil && *r.DebutYear > 0 {
		debut = fmt.Sprintf("%04d", *r.DebutYear)
	}
	if r.DebutDate != "" {
		debut = r.DebutDate
	}
	var parentID int64
	var gen, pop int
	if r.ParentArtistID != nil {
		parentID = *r.ParentArtistID
	}
	if r.SpotifyPop != nil {
		pop = *r.SpotifyPop
	}
	if r.Generation != nil {
		gen = *r.Generation
	}
	return Artist{
		ID:             r.ID,
		Slug:           slug,
		Name:           r.Name,
		NameKO:         r.NameKO,
		Aliases:        r.Aliases,
		ParentArtistID: parentID,
		AgencyName:     r.CompanyRaw,
		DebutDate:      debut,
		Generation:     gen,
		WikidataID:     r.WikidataID,
		MusicBrainzID:  r.MBID,
		Popularity:     pop,
		DisbandedDate:  r.DisbandedDate,
		Fandom:         r.Fandom,
		SpotifyID:      r.SpotifyID,
		YouTubeID:      r.YouTubeID,
		Source:         r.Source,
		ManualOverride: r.ManualOverride,
	}
}

type CatalogAdapter struct {
	cat         *Catalog
	albumTracks map[string][]kpopmaxxing.AlbumTrack
}

func NewCatalogAdapter(cat *Catalog) *CatalogAdapter {
	return NewCatalogAdapterWithMatches(cat, nil)
}

func NewCatalogAdapterWithMatches(cat *Catalog, matches []store.KpopSeasonMatch) *CatalogAdapter {
	var albums map[string][]kpopmaxxing.AlbumTrack
	if len(matches) > 0 {
		albums = make(map[string][]kpopmaxxing.AlbumTrack)
		for _, m := range matches {
			if m.Kind != "album" || len(m.Tracks) == 0 {
				continue
			}
			var tracks []kpopmaxxing.AlbumTrack
			if err := json.Unmarshal(m.Tracks, &tracks); err != nil || len(tracks) == 0 {
				continue
			}
			if key := Normalize(m.Key); key != "" {
				albums[key] = tracks
			}
		}
	}
	return &CatalogAdapter{cat: cat, albumTracks: albums}
}

func (c *CatalogAdapter) GroupsIn(text string) []kpopmaxxing.ArtistInfo {
	if c == nil || c.cat == nil || strings.TrimSpace(text) == "" {
		return nil
	}
	var out []kpopmaxxing.ArtistInfo
	seen := make(map[string]bool)
	for _, a := range ResolveGroupsIn(c.cat, text) {
		key := Normalize(a.Name)
		if key == "" || seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, kpopmaxxing.ArtistInfo{
			Key:    key,
			Name:   a.Name,
			Agency: a.AgencyName,
			Gen:    a.Generation,
			Photo:  a.Photo,
		})
	}
	return out
}

func (c *CatalogAdapter) StageGroup(squashedStage string) (string, bool) {
	if c == nil || c.cat == nil {
		return "", false
	}
	id, ok := c.cat.uniqueIdolByStage[Normalize(squashedStage)]
	if !ok || id.ArtistName == "" {
		return "", false
	}
	return id.ArtistName, true
}

func (c *CatalogAdapter) SoloCanonical(squashedName string) (string, bool) {
	if c == nil || c.cat == nil {
		return "", false
	}
	a, ok := c.cat.ResolveArtist(squashedName)
	if !ok {
		return "", false
	}
	return a.Name, true
}

func (c *CatalogAdapter) AgencyCanonical(squashedKey string) (string, bool) {
	if c == nil || c.cat == nil {
		return "", false
	}
	ag, ok := c.cat.ResolveAgency(squashedKey)
	if !ok {
		return "", false
	}
	return ag.Name, true
}

func (c *CatalogAdapter) AgencyLogo(name string) string {
	if c == nil || c.cat == nil {
		return ""
	}
	if ag, ok := c.cat.ResolveAgency(name); ok {
		return ag.Logo
	}
	return ""
}

func (c *CatalogAdapter) AgencyHolding(name string) string {
	if c == nil || c.cat == nil {
		return ""
	}
	if ag, ok := c.cat.ResolveAgency(name); ok {
		return ag.Holding
	}
	return ""
}

func (c *CatalogAdapter) PhotoFor(name string) string {
	if c == nil || c.cat == nil {
		return ""
	}
	if a, ok := c.cat.ResolveArtist(name); ok {
		return a.Photo
	}
	return ""
}

func (c *CatalogAdapter) IdolPhoto(fullName string) string {
	if c == nil || c.cat == nil {
		return ""
	}
	if id, ok := c.cat.ResolveIdol(fullName); ok {
		return id.Photo
	}
	return ""
}

func (c *CatalogAdapter) IdolFacts(stage, group string) (kpopmaxxing.IdolFacts, bool) {
	if c == nil || c.cat == nil {
		return kpopmaxxing.IdolFacts{}, false
	}
	id, ok := MatchIdol(c.cat, stage, group)
	if !ok {
		return kpopmaxxing.IdolFacts{}, false
	}
	return kpopmaxxing.IdolFacts{Born: id.BirthDate, Height: int(id.HeightCM), MBTI: id.MBTI, Country: id.Country}, true
}

func (c *CatalogAdapter) ArtistPopularity(name string) (int, bool) {
	if c == nil || c.cat == nil {
		return 0, false
	}
	a, ok := c.cat.ResolveArtist(name)
	if !ok || a.Popularity <= 0 {
		return 0, false
	}
	return a.Popularity, true
}

func (c *CatalogAdapter) AlbumTracks(songKey string) []kpopmaxxing.AlbumTrack {
	if c == nil || len(c.albumTracks) == 0 {
		return nil
	}
	return c.albumTracks[Normalize(songKey)]
}

func (c *CatalogAdapter) SongPlays(songKey string) (kpopmaxxing.PlayInfo, bool) {
	if c == nil || c.cat == nil {
		return kpopmaxxing.PlayInfo{}, false
	}
	t, ok := c.cat.trackByKey[songKey]
	if !ok || t.Plays <= 0 {
		return kpopmaxxing.PlayInfo{}, false
	}
	return kpopmaxxing.PlayInfo{Plays: t.Plays, Source: t.PlaysSource, Date: t.PlaysDate}, true
}
