package kpop

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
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
	pending map[int64]struct{}
	forced  map[int64]struct{}
	retries map[int64]int
	misses  map[int64]time.Time
	noPhoto map[int64]bool // groups whose photos were looked for since the start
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
		opts.Wikidata = NewWikidataClient("", defaultUserAgent, opts.HTTPClient)
	}
	if opts.MusicBrainz == nil {
		opts.MusicBrainz = NewMusicBrainzClient("", defaultUserAgent, opts.HTTPClient)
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
		pending:     make(map[int64]struct{}),
		forced:      make(map[int64]struct{}),
		retries:     make(map[int64]int),
		misses:      make(map[int64]time.Time),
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

// EnrichArtist queues an artist ID for coalesced batch enrichment, skipping negative-miss backoff.
func (s *Service) EnrichArtist(artistID int64) bool {
	if artistID <= 0 {
		return false
	}
	if !s.enabled() {
		return false
	}
	now := s.now()
	s.mu.Lock()
	if until, ok := s.misses[artistID]; ok && now.Before(until) {
		s.mu.Unlock()
		return false
	}
	if _, dup := s.pending[artistID]; dup {
		s.mu.Unlock()
		return false
	}
	s.pending[artistID] = struct{}{}
	s.mu.Unlock()
	select {
	case s.wake <- struct{}{}:
	default:
	}
	return true
}

// ForceEnrichArtist enqueues an artist ID for enrichment regardless of Enabled() or miss backoff.
func (s *Service) ForceEnrichArtist(artistID int64) bool {
	if artistID <= 0 {
		return false
	}
	s.mu.Lock()
	delete(s.misses, artistID)
	delete(s.retries, artistID)
	s.pending[artistID] = struct{}{}
	s.forced[artistID] = struct{}{}
	s.mu.Unlock()
	select {
	case s.wake <- struct{}{}:
	default:
	}
	return true
}

func (s *Service) DrainEnrichBatch(ctx context.Context) ([]EnrichResult, error) {
	onlyForced := !s.enabled()
	ids := s.popPending(maxEnrichBatch, onlyForced)
	if len(ids) == 0 {
		return nil, nil
	}
	artists, err := s.store.GetArtistsByIDs(ctx, ids)
	if err != nil {
		s.requeueFailed(ids)
		return nil, err
	}
	byID := make(map[int64]Artist, len(artists))
	for _, a := range artists {
		byID[a.ID] = a
	}

	var qids []string
	qidToID := make(map[string]int64, len(artists))
	mbFallback := make(map[int64]EnrichResult)
	var toSave []EnrichResult
	var lookupErr error
	results := make([]EnrichResult, 0, len(ids))
	for _, id := range ids {
		a, ok := byID[id]
		if !ok {
			s.markMiss(id)
			continue
		}
		if a.ManualOverride {
			results = append(results, EnrichResult{ArtistID: id, ManualOverride: true, Source: SourceManual})
			continue
		}
		if a.WikidataID == "" {
			mbRes, found, mbErr := s.discoverViaMusicBrainz(ctx, a)
			if !found {
				switch {
				case mbErr == nil:
					s.markMiss(id)
				case errors.Is(mbErr, ErrCircuitOpen): // nobody asked about this artist, so it is not a failed try
					s.requeue(id)
					lookupErr = mbErr
				default:
					s.requeueFailed([]int64{id})
				}
				continue
			}
			if mbRes.Generation == 0 && mbRes.DebutDate != "" {
				mbRes.Generation = Generation(mbRes.DebutDate)
			}
			if mbRes.WikidataID != "" {
				mbFallback[id] = mbRes
				qids = append(qids, mbRes.WikidataID)
				qidToID[mbRes.WikidataID] = a.ID
				continue
			}
			toSave = append(toSave, mbRes)
			results = append(results, mbRes)
			continue
		}
		qids = append(qids, a.WikidataID)
		qidToID[a.WikidataID] = a.ID
	}

	if len(qids) > 0 {
		fetched, err := s.wikidata.FetchArtists(ctx, qids)
		if err != nil {
			var failed []int64
			for qid, id := range qidToID {
				if mbRes, ok := mbFallback[id]; ok {
					toSave = append(toSave, mbRes)
					results = append(results, mbRes)
					delete(qidToID, qid)
				} else {
					failed = append(failed, id)
				}
			}
			if len(failed) > 0 {
				s.requeueFailed(failed)
			}
			if len(toSave) > 0 {
				if saveErr := s.store.SaveEnrichResults(ctx, toSave); saveErr != nil {
					for _, res := range toSave {
						s.requeueFailed([]int64{res.ArtistID})
					}
					err = errors.Join(err, saveErr)
				} else {
					err = errors.Join(err, s.Reload(ctx))
				}
			}
			return results, errors.Join(err, lookupErr)
		}

		seenQID := make(map[string]struct{}, len(fetched))
		for _, wa := range fetched {
			id, ok := qidToID[wa.QID]
			if !ok {
				continue
			}
			seenQID[wa.QID] = struct{}{}
			res := EnrichResult{
				ArtistID:      id,
				NameKO:        wa.NameKO,
				DebutDate:     wa.DebutDate,
				DisbandedDate: wa.DisbandedDate,
				CompanyRaw:    wa.RecordLabel,
				Fandom:        wa.Fandom,
				WikidataID:    wa.QID,
				MusicBrainzID: wa.MusicBrainzID,
				SpotifyID:     wa.SpotifyID,
				YouTubeID:     wa.YouTubeID,
				Source:        SourceWikidata,
			}
			if mbRes, ok := mbFallback[id]; ok {
				if res.MusicBrainzID == "" {
					res.MusicBrainzID = mbRes.MusicBrainzID
				}
				if len(res.Aliases) == 0 {
					res.Aliases = mbRes.Aliases
				}
				if res.DebutDate == "" {
					res.DebutDate = mbRes.DebutDate
				}
				if res.DisbandedDate == "" {
					res.DisbandedDate = mbRes.DisbandedDate
				}
				if res.CompanyRaw == "" {
					res.CompanyRaw = mbRes.CompanyRaw
				}
			}
			if res.Generation == 0 && res.DebutDate != "" {
				res.Generation = Generation(res.DebutDate)
			}
			toSave = append(toSave, res)
			results = append(results, res)
		}
		for qid, id := range qidToID {
			if _, found := seenQID[qid]; !found {
				if mbRes, ok := mbFallback[id]; ok {
					toSave = append(toSave, mbRes)
					results = append(results, mbRes)
				} else {
					s.markMiss(id)
				}
			}
		}
	}
	if len(toSave) > 0 {
		if err := s.store.SaveEnrichResults(ctx, toSave); err != nil {
			failed := make([]int64, 0, len(toSave))
			for _, res := range toSave {
				failed = append(failed, res.ArtistID)
			}
			s.requeueFailed(failed)
			return results, err
		}
		if err := s.Reload(ctx); err != nil {
			return results, err
		}
	}
	s.clearRetries(ids)
	return results, lookupErr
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

func (s *Service) hasPending() bool {
	s.mu.Lock()
	n := len(s.pending)
	s.mu.Unlock()
	return n > 0
}

func (s *Service) hasForced() bool {
	s.mu.Lock()
	n := len(s.forced)
	s.mu.Unlock()
	return n > 0
}

func (s *Service) popPending(limit int, onlyForced bool) []int64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.pending) == 0 {
		return nil
	}
	src := s.pending
	if onlyForced {
		if len(s.forced) == 0 {
			return nil
		}
		src = s.forced
	}
	ids := make([]int64, 0, min(len(src), limit))
	for id := range src {
		ids = append(ids, id)
		delete(s.pending, id)
		delete(s.forced, id)
		if len(ids) >= limit {
			break
		}
	}
	return ids
}

func (s *Service) requeue(id int64) {
	s.mu.Lock()
	s.pending[id] = struct{}{}
	s.mu.Unlock()
}

func (s *Service) requeueFailed(ids []int64) {
	now := s.now()
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, id := range ids {
		s.retries[id]++
		if s.retries[id] > maxEnrichRetries {
			delete(s.retries, id)
			s.misses[id] = now.Add(s.missBackoff)
			continue
		}
		s.pending[id] = struct{}{}
	}
}

func (s *Service) clearRetries(ids []int64) {
	s.mu.Lock()
	for _, id := range ids {
		if _, stillPending := s.pending[id]; !stillPending {
			delete(s.retries, id)
		}
	}
	s.mu.Unlock()
}

func (s *Service) markMiss(id int64) {
	s.mu.Lock()
	delete(s.retries, id)
	s.misses[id] = s.now().Add(s.missBackoff)
	s.mu.Unlock()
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
	for s.hasPending() && (s.enabled() || s.hasForced()) {
		if err := ctx.Err(); err != nil {
			return items, err
		}
		res, err := s.DrainEnrichBatch(ctx)
		items += len(res)
		if err != nil {
			return items, err
		}
	}
	return items, nil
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
			if _, err := s.drain(ctx); err != nil && ctx.Err() == nil {
				slog.WarnContext(ctx, "kpop: enrich batch failed", "err", err)
			}
		case <-ticker.C:
			s.runDue(ctx)
		}
	}
}
