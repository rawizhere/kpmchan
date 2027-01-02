package kpop

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"net/http"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/rawizhere/pabochan/internal/board"
	"github.com/rawizhere/pabochan/internal/kpopmaxxing"
)

const (
	maxEnrichBatch     = 50
	maxEnrichRetries   = 3
	defaultMissBackoff = 6 * time.Hour
	defaultEnrichWait  = 250 * time.Millisecond
	pollInterval       = time.Minute
	retryAfter         = time.Hour
	maxPhotoGroups     = 60 // groups checked for member photos per sync
	pageInterval       = time.Second

	// The names of background jobs in sync_runs.
	JobCatalog = "kpop_catalog"
	JobPlays   = "kpop_plays"
	JobSongs   = "kpop_songs"
)

type ServiceOptions struct {
	Wikidata    *WikidataClient
	MusicBrainz *MusicBrainzClient
	Kastden     *KastdenClient
	Kprofiles   *KprofilesClient
	Spotify     *SpotifyClient
	Plays       []PlaysProvider
	SongPlays   SongPlaysProvider
	HTTPClient  *http.Client
	MissBackoff time.Duration
	EnrichWait  time.Duration
	Enabled     func() bool
	SyncHours   func() int
	PlaysHours  func() int
	Now         func() time.Time
}

type Service struct {
	store   Store
	catalog atomic.Pointer[Catalog]

	wikidata    *WikidataClient
	musicbrainz *MusicBrainzClient
	kastden     *KastdenClient
	kprofiles   *KprofilesClient
	spotify     *SpotifyClient
	plays       []PlaysProvider
	songPlays   SongPlaysProvider

	missBackoff time.Duration
	enrichWait  time.Duration
	enabled     func() bool
	syncHours   func() int
	playsHours  func() int
	now         func() time.Time

	reload  sync.Mutex
	mu      sync.Mutex
	lookups map[int64]*lookup // by artist
	noPhoto map[int64]bool    // groups whose photos were looked for since the start
	wake    chan struct{}
	jobs    chan job
	running atomic.Pointer[string]
}

type job struct {
	name string
	run  func(context.Context) (int, error)
}

func NewService(store Store, opts ServiceOptions) *Service {
	if opts.Wikidata == nil {
		opts.Wikidata = NewWikidataClient("", opts.HTTPClient)
	}
	if opts.MusicBrainz == nil {
		opts.MusicBrainz = NewMusicBrainzClient("", opts.HTTPClient)
	}
	if opts.Kastden == nil {
		opts.Kastden = NewKastdenClient("", opts.HTTPClient)
	}
	if opts.Kprofiles == nil {
		opts.Kprofiles = NewKprofilesClient("", opts.HTTPClient)
	}
	if opts.MissBackoff <= 0 {
		opts.MissBackoff = defaultMissBackoff
	}
	if opts.EnrichWait <= 0 {
		opts.EnrichWait = defaultEnrichWait
	}
	if opts.Enabled == nil {
		opts.Enabled = func() bool { return true }
	}
	daily := func() int { return 24 }
	if opts.SyncHours == nil {
		opts.SyncHours = daily
	}
	if opts.PlaysHours == nil {
		opts.PlaysHours = daily
	}
	if opts.Now == nil {
		opts.Now = time.Now
	}
	s := &Service{
		store:       store,
		wikidata:    opts.Wikidata,
		musicbrainz: opts.MusicBrainz,
		kastden:     opts.Kastden,
		kprofiles:   opts.Kprofiles,
		spotify:     opts.Spotify,
		plays:       opts.Plays,
		songPlays:   opts.SongPlays,
		missBackoff: opts.MissBackoff,
		enrichWait:  opts.EnrichWait,
		enabled:     opts.Enabled,
		syncHours:   opts.SyncHours,
		playsHours:  opts.PlaysHours,
		now:         opts.Now,
		lookups:     make(map[int64]*lookup),
		noPhoto:     make(map[int64]bool),
		wake:        make(chan struct{}, 1),
		jobs:        make(chan job, 8),
	}
	s.catalog.Store(NewCatalog(Snapshot{}))
	return s
}

func (s *Service) Catalog() *Catalog {
	return s.catalog.Load()
}

func (s *Service) Reload(ctx context.Context) error {
	if s.store == nil {
		return nil
	}
	s.reload.Lock() // or a slow older read could replace a newer one
	defer s.reload.Unlock()
	snap, err := s.store.LoadCatalog(ctx)
	if err != nil {
		return err
	}
	s.catalog.Store(NewCatalog(snap))
	return nil
}

// lookup is the state of one artist in the search for its details.
type lookup struct {
	queued bool
	forced bool      // staff asked, so it runs with the sync switched off
	tries  int       // failed in a row
	wait   time.Time // not found lately, so the schedule asks again only after this
}

// EnrichArtist queues an artist for the next batch, unless it was not found lately or the sync is off.
func (s *Service) EnrichArtist(id int64) bool { return s.queueLookup(id, false) }

// ForceEnrichArtist queues an artist that staff asked for.
func (s *Service) ForceEnrichArtist(id int64) bool { return s.queueLookup(id, true) }

func (s *Service) queueLookup(id int64, forced bool) bool {
	if id <= 0 || !forced && !s.enabled() {
		return false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	l := s.lookups[id]
	if l == nil || forced {
		l = &lookup{forced: forced}
		s.lookups[id] = l
	}
	if l.queued || s.now().Before(l.wait) {
		return false
	}
	l.queued = true
	select {
	case s.wake <- struct{}{}:
	default:
	}
	return true
}

// takeLookups returns the next batch. Every artist of it must then go to doneLookup, retryLookup or missLookup.
func (s *Service) takeLookups(onlyForced bool) []int64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	var ids []int64
	for id, l := range s.lookups {
		if l.queued && (l.forced || !onlyForced) && len(ids) < maxEnrichBatch {
			l.queued = false
			ids = append(ids, id)
		}
	}
	return ids
}

func (s *Service) doneLookup(id int64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if l := s.lookups[id]; l != nil && !l.queued {
		delete(s.lookups, id)
	}
}

func (s *Service) missLookup(id int64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if l := s.lookups[id]; l == nil || !l.queued { // staff can ask again in the meantime
		s.lookups[id] = &lookup{wait: s.now().Add(s.missBackoff)}
	}
}

// retryLookup puts an artist back. A paused site was not asked, so that is not a failed try.
func (s *Service) retryLookup(id int64, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	l := s.lookups[id]
	if l == nil {
		return
	}
	if !errors.Is(err, ErrCircuitOpen) {
		l.tries++
	}
	l.queued = l.tries <= maxEnrichRetries
	if !l.queued {
		*l = lookup{wait: s.now().Add(s.missBackoff)}
	}
}

// enrich asks Wikidata about a batch in one request. MusicBrainz finds the Wikidata ids that the catalog lacks, and its own facts fill the gaps.
func (s *Service) enrich(ctx context.Context, ids []int64) ([]EnrichResult, error) {
	artists, err := s.store.GetArtistsByIDs(ctx, ids)
	if err != nil {
		for _, id := range ids {
			s.retryLookup(id, err)
		}
		return nil, err
	}
	var results, found []EnrichResult
	var errs []error
	gone := slices.Clone(ids)
	byQID := make(map[string][]EnrichResult) // the calendar can have two rows for one group
	for _, a := range artists {
		gone = slices.DeleteFunc(gone, func(id int64) bool { return id == a.ID })
		if a.ManualOverride {
			results = append(results, EnrichResult{ArtistID: a.ID, ManualOverride: true, Source: SourceManual})
			s.doneLookup(a.ID)
			continue
		}
		known, ok, err := EnrichResult{ArtistID: a.ID, WikidataID: a.WikidataID}, true, error(nil)
		if a.WikidataID == "" {
			known, ok, err = s.discoverViaMusicBrainz(ctx, a)
			if errors.Is(err, ErrCircuitOpen) {
				errs = append(errs, err)
			}
		}
		switch {
		case err != nil:
			s.retryLookup(a.ID, err)
		case !ok:
			s.missLookup(a.ID)
		case known.WikidataID != "":
			byQID[known.WikidataID] = append(byQID[known.WikidataID], known)
		default:
			found = append(found, known)
		}
	}
	for _, id := range gone {
		s.missLookup(id)
	}
	if len(byQID) > 0 {
		rows, err := s.wikidata.FetchArtists(ctx, slices.Collect(maps.Keys(byQID)))
		errs = append(errs, err)
		for _, wa := range rows {
			for _, known := range byQID[wa.QID] {
				found = append(found, known.with(wa))
			}
			delete(byQID, wa.QID)
		}
		for _, left := range slices.Concat(slices.Collect(maps.Values(byQID))...) {
			switch {
			case err != nil:
				s.retryLookup(left.ArtistID, err)
			case left.Source != "": // MusicBrainz knows it
				found = append(found, left)
			default:
				s.missLookup(left.ArtistID)
			}
		}
	}
	if len(found) == 0 {
		return results, errors.Join(errs...)
	}
	for i := range found {
		found[i].Generation = Generation(found[i].DebutDate)
	}
	if err := s.store.SaveEnrichResults(ctx, found); err != nil {
		for _, res := range found {
			s.retryLookup(res.ArtistID, err)
		}
		return results, errors.Join(append(errs, err)...)
	}
	for _, res := range found {
		s.doneLookup(res.ArtistID)
	}
	return append(results, found...), errors.Join(append(errs, s.Reload(ctx))...)
}

// with adds what Wikidata knows. It wins where MusicBrainz says something else.
func (r EnrichResult) with(wa WikidataArtist) EnrichResult {
	r.Source, r.NameKO, r.Fandom = SourceWikidata, wa.NameKO, wa.Fandom
	r.DebutDate, r.DisbandedDate = cmp.Or(wa.DebutDate, r.DebutDate), cmp.Or(wa.DisbandedDate, r.DisbandedDate)
	r.CompanyRaw, r.MusicBrainzID = cmp.Or(wa.RecordLabel, r.CompanyRaw), cmp.Or(wa.MusicBrainzID, r.MusicBrainzID)
	r.SpotifyID, r.YouTubeID = cmp.Or(wa.SpotifyID, r.SpotifyID), cmp.Or(wa.YouTubeID, r.YouTubeID)
	return r
}

func (s *Service) discoverViaMusicBrainz(ctx context.Context, a Artist) (EnrichResult, bool, error) {
	if s.musicbrainz == nil {
		return EnrichResult{}, false, nil
	}
	mbid := a.MusicBrainzID
	if mbid == "" {
		if a.Name == "" {
			return EnrichResult{}, false, nil
		}
		found, err := s.musicbrainz.SearchArtistByName(ctx, a.Name)
		if err != nil {
			return EnrichResult{}, false, err
		}
		if found == "" {
			return EnrichResult{}, false, nil
		}
		mbid = found
	}
	mb, err := s.musicbrainz.LookupArtist(ctx, mbid)
	if err != nil {
		return EnrichResult{}, false, err
	}
	return EnrichResult{
		ArtistID:      a.ID,
		Aliases:       mb.Aliases,
		DebutDate:     mb.BeginDate,
		DisbandedDate: mb.EndDate,
		WikidataID:    mb.WikidataID,
		MusicBrainzID: mb.MBID,
		SpotifyID:     mb.SpotifyID,
		YouTubeID:     mb.YouTubeID,
		Source:        SourceMusicBrainz,
	}, true, nil
}

func (s *Service) refreshIdols(ctx context.Context) (int, error) {
	rows, err := s.kastden.FetchIdolList(ctx)
	if err != nil {
		return 0, err
	}
	cat := s.Catalog()
	groups := make(map[string]int64)
	for _, a := range cat.artists {
		if a.Slug != "" {
			groups[a.Slug] = a.ID
		}
	}
	var idols []Idol
	for _, r := range rows {
		group := groups[r.GroupSlug]
		if group == 0 {
			if a, ok := cat.ResolveArtist(r.GroupSlug); ok {
				group = a.ID
			}
		}
		if group == 0 || r.Stage == "" {
			continue
		}
		idols = append(idols, Idol{
			Slug: r.Slug, StageName: r.Stage, ArtistID: group, Source: SourceKastden,
			IdolProfile: IdolProfile{RealName: r.Real, RealNameKO: r.RealKO, BirthDate: r.Birth, HeightCM: r.HeightCM, MBTI: r.MBTI, DebutDate: r.Debut, Country: r.Country, City: r.City},
		})
	}
	if len(idols) == 0 {
		return 0, errors.New("kastden: no matching idols")
	}
	if err := s.store.SaveIdols(ctx, idols); err != nil {
		return 0, err
	}
	return len(idols), nil
}

// syncCatalog fills in artists that were never looked up, then members and their photos. A forced run works with the sync switched off.
func (s *Service) syncCatalog(ctx context.Context, force bool) (int, error) {
	ids, err := s.store.UnenrichedArtistIDs(ctx)
	if err != nil {
		return 0, err
	}
	for _, id := range ids {
		if force {
			s.ForceEnrichArtist(id)
		} else {
			s.EnrichArtist(id)
		}
	}
	items, err := s.drain(ctx)
	if len(s.Catalog().artists) == 0 {
		return items, err
	}
	n, idolErr := s.refreshIdols(ctx)
	err = errors.Join(err, idolErr, s.Reload(ctx))
	photos, photoErr := s.fetchPhotos(ctx)
	if photos > 0 {
		photoErr = errors.Join(photoErr, s.Reload(ctx))
	}
	return items + n + photos, errors.Join(err, photoErr)
}

func (s *Service) drain(ctx context.Context) (int, error) {
	items := 0
	for {
		if err := ctx.Err(); err != nil {
			return items, err
		}
		ids := s.takeLookups(!s.enabled())
		if len(ids) == 0 {
			return items, nil
		}
		res, err := s.enrich(ctx, ids)
		items += len(res)
		if err != nil {
			return items, err
		}
	}
}

// fetchPhotos looks for photos of members who have none, a few groups at a time.
func (s *Service) fetchPhotos(ctx context.Context) (int, error) {
	cat := s.Catalog()
	missing := make(map[int64][]*Idol)
	var groups []int64
	for i := range cat.idols {
		id := &cat.idols[i]
		if id.Photo != "" || id.ArtistID == 0 || s.noPhoto[id.ArtistID] {
			continue
		}
		if missing[id.ArtistID] == nil {
			groups = append(groups, id.ArtistID)
		}
		missing[id.ArtistID] = append(missing[id.ArtistID], id)
	}
	saved := 0
	for _, gid := range groups[:min(len(groups), maxPhotoGroups)] {
		group, ok := cat.ArtistByID(gid)
		if !ok {
			continue
		}
		photos, err := s.kprofiles.FetchGroupPhotos(ctx, group.Name)
		if errors.Is(err, ErrCircuitOpen) || ctx.Err() != nil {
			return saved, err
		}
		if err != nil {
			slog.WarnContext(ctx, "kpop: group photos", "group", group.Name, "err", err)
			continue
		}
		s.noPhoto[gid] = true
		for _, id := range missing[gid] {
			src := photos[Normalize(id.StageName)]
			if src == "" {
				continue
			}
			data, err := s.kprofiles.FetchPhoto(ctx, src)
			if err == nil {
				err = s.store.SaveIdolPhoto(ctx, id.ID, data)
			}
			if err != nil {
				if !errors.Is(err, errNoPage) {
					delete(s.noPhoto, gid) // it may work the next time
				}
				slog.WarnContext(ctx, "kpop: idol photo", "idol", id.Slug, "err", err)
				continue
			}
			saved++
		}
		if err := pause(ctx, pageInterval); err != nil {
			return saved, err
		}
	}
	return saved, nil
}

func pause(ctx context.Context, d time.Duration) error {
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(d):
		return nil
	}
}

// RefreshPlays updates artist popularity and the play counts of known songs.
func (s *Service) RefreshPlays(ctx context.Context) (int, error) {
	if err := s.Reload(ctx); err != nil {
		return 0, err
	}
	total := 0
	var errs []error
	for _, p := range s.plays {
		n, err := s.refreshChart(ctx, p)
		total += n
		if err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", p.Name(), err))
		}
	}
	n, err := s.refreshSongPlays(ctx)
	total += n
	errs = append(errs, err)
	if total > 0 {
		errs = append(errs, s.Reload(ctx))
	}
	return total, errors.Join(errs...)
}

// refreshSongPlays reads the song page of every artist whose tracks are in the catalog.
func (s *Service) refreshSongPlays(ctx context.Context) (int, error) {
	if s.songPlays == nil {
		return 0, nil
	}
	cat := s.Catalog()
	byArtist := make(map[string][]*Track)
	var pages []string
	for i := range cat.tracks {
		tr := &cat.tracks[i]
		if tr.ManualOverride {
			continue
		}
		ids := tr.ArtistIDs
		if len(ids) == 0 {
			for _, a := range ResolveGroupsIn(cat, tr.Artist) {
				if a.SpotifyID != "" {
					ids = append(ids, a.SpotifyID)
				}
			}
		}
		for _, id := range ids {
			if byArtist[id] == nil {
				pages = append(pages, id)
			}
			byArtist[id] = append(byArtist[id], tr)
		}
	}
	updated := make(map[string]bool)
	for i, artist := range pages {
		if i > 0 {
			if err := pause(ctx, pageInterval); err != nil {
				return len(updated), err
			}
		}
		songs, err := s.songPlays.FetchSongs(ctx, artist)
		if errors.Is(err, ErrCircuitOpen) || ctx.Err() != nil {
			return len(updated), err
		}
		if err != nil {
			slog.WarnContext(ctx, "kpop: song plays", "artist", artist, "err", err)
			continue
		}
		for _, tr := range byArtist[artist] {
			found, ok := findSong(songs, tr)
			if !ok || updated[tr.SongKey] {
				continue
			}
			if err := s.store.SaveTrackPlays(ctx, tr.SongKey, found); err != nil {
				return len(updated), err
			}
			updated[tr.SongKey] = true
		}
	}
	return len(updated), nil
}

func findSong(songs []SongPlay, tr *Track) (SongPlay, bool) {
	var best SongPlay
	for _, so := range songs {
		if so.TrackID == tr.SpotifyID && tr.SpotifyID != "" {
			return so, true
		}
		if Normalize(so.Title) == Normalize(tr.Title) && so.Plays > best.Plays {
			best = so
		}
	}
	return best, best.Plays > 0
}

// ErrNoSpotify is what staff see when a job needs Spotify and the server has no keys for it.
var ErrNoSpotify = board.Invalid("Spotify is not configured on this server.")

func (s *Service) Spotify() (*SpotifyClient, error) {
	if s.spotify == nil {
		return nil, ErrNoSpotify
	}
	return s.spotify, nil
}

func (s *Service) refreshChart(ctx context.Context, p PlaysProvider) (int, error) {
	rows, err := p.FetchChart(ctx)
	if err != nil {
		return 0, err
	}
	// an empty chart means the page layout changed
	if len(rows) == 0 {
		return 0, errors.New("kpop: chart has no rows")
	}
	cat := s.Catalog()
	matched := make([]ArtistPlay, 0, len(rows))
	seen := make(map[int64]bool)
	for _, row := range rows {
		a, ok := cat.ResolveArtist(kpopmaxxing.StripRegionTag(row.ArtistName))
		if !ok || seen[a.ID] || max(row.MonthlyPlays, row.DailyPlays, row.TotalPlays) <= 0 {
			continue
		}
		seen[a.ID] = true
		row.ArtistID, row.Source = a.ID, p.Name()
		matched = append(matched, row)
	}
	if len(matched) == 0 {
		return 0, errors.New("kpop: chart has no matching artists")
	}
	if err := s.store.SaveArtistPlays(ctx, matched); err != nil {
		return 0, err
	}
	return len(matched), nil
}

// Queue runs a job in the background after the ones already waiting. It reports false when too many wait.
func (s *Service) Queue(name string, run func(context.Context) (int, error)) bool {
	select {
	case s.jobs <- job{name, run}:
		return true
	default:
		return false
	}
}

// SyncNow starts the catalog and play checks even when the scheduled sync is off.
func (s *Service) SyncNow() bool {
	return s.Queue(JobCatalog, func(ctx context.Context) (int, error) { return s.syncCatalog(ctx, true) }) &&
		s.Queue(JobPlays, s.RefreshPlays)
}

// Running names the job at work, or returns an empty string.
func (s *Service) Running() string {
	if name := s.running.Load(); name != nil {
		return *name
	}
	return ""
}

func (s *Service) record(ctx context.Context, j job) {
	s.running.Store(&j.name)
	defer s.running.Store(nil)
	if err := s.store.StartSyncRun(ctx, j.name); err != nil {
		slog.WarnContext(ctx, "kpop: record job", "job", j.name, "err", err)
	}
	items, err := j.run(ctx)
	if ctx.Err() != nil {
		return // the run stays marked as interrupted
	}
	if err != nil {
		slog.WarnContext(ctx, "kpop: job failed", "job", j.name, "err", err)
	}
	if err := s.store.FinishSyncRun(ctx, j.name, items, err); err != nil {
		slog.WarnContext(ctx, "kpop: record job", "job", j.name, "err", err)
	}
}

// runDue starts scheduled jobs by the time of their last run in the database, so a restart does not reset the schedule.
func (s *Service) runDue(ctx context.Context) {
	if !s.enabled() {
		return
	}
	last, err := s.store.SyncRuns(ctx)
	if err != nil {
		if ctx.Err() == nil {
			slog.WarnContext(ctx, "kpop: list jobs", "err", err)
		}
		return
	}
	due := func(name string, hours int) bool {
		run := last[name]
		wait := time.Duration(hours) * time.Hour
		if run.Error != "" {
			wait = min(wait, retryAfter)
		}
		return s.now().Sub(run.StartedAt) >= wait
	}
	if due(JobCatalog, s.syncHours()) {
		s.record(ctx, job{JobCatalog, func(ctx context.Context) (int, error) { return s.syncCatalog(ctx, false) }})
	}
	if due(JobPlays, s.playsHours()) {
		s.record(ctx, job{JobPlays, s.RefreshPlays})
	}
}

func (s *Service) lookUp(ctx context.Context) {
	if _, err := s.drain(ctx); err != nil && ctx.Err() == nil {
		slog.WarnContext(ctx, "kpop: enrich batch failed", "err", err)
	}
}

// tick repeats the lookups that failed and starts the jobs that are due.
func (s *Service) tick(ctx context.Context) {
	s.lookUp(ctx)
	s.runDue(ctx)
}

func (s *Service) Run(ctx context.Context) {
	if err := s.Reload(ctx); err != nil && ctx.Err() == nil {
		slog.WarnContext(ctx, "kpop: initial catalog load failed", "err", err)
	}
	ticker := time.NewTicker(pollInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case j := <-s.jobs:
			s.record(ctx, j)
		case <-s.wake:
			if pause(ctx, s.enrichWait) != nil {
				return
			}
			s.lookUp(ctx)
		case <-ticker.C:
			s.tick(ctx)
		}
	}
}
