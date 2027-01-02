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

	"golang.org/x/sync/semaphore"

	"github.com/rawizhere/pabochan/internal/kpopmaxxing"
)

const (
	maxEnrichBatch       = 50
	maxEnrichRetries     = 3
	maxMediaDownloads    = 4
	defaultMissBackoff   = 6 * time.Hour
	defaultEnrichWait    = 250 * time.Millisecond
	defaultSyncInterval  = 24 * time.Hour
	defaultPlaysInterval = 24 * time.Hour
	defaultThumbBase     = "https://i.ytimg.com/vi"
	defaultThumbTimeout  = 10 * time.Second
	maxThumbBytes        = 5 << 20
)

type unenrichedLister interface {
	ListUnenrichedArtistIDs(ctx context.Context, limit int) ([]int64, error)
}

type ServiceOptions struct {
	Wikidata     *WikidataClient
	MusicBrainz  *MusicBrainzClient
	Kastden      *KastdenClient
	Kprofiles    *KprofilesClient
	Spotify      *SpotifyClient
	Plays        []PlaysProvider
	HTTPClient   *http.Client
	ThumbBaseURL string
	MissBackoff  time.Duration
	EnrichWait   time.Duration
	SyncInterval time.Duration
	Enabled      func() bool
	SyncHours    func() int
	PlaysHours   func() int
	Now          func() time.Time
}

type Service struct {
	store   Store
	covers  CoverStore
	catalog atomic.Pointer[Catalog]

	wikidata    *WikidataClient
	musicbrainz *MusicBrainzClient
	kastden     *KastdenClient
	kprofiles   *KprofilesClient
	spotify     *SpotifyClient
	plays       []PlaysProvider
	httpClient  *http.Client
	thumbBase   string

	missBackoff  time.Duration
	enrichWait   time.Duration
	syncInterval time.Duration
	enabled      func() bool
	syncHours    func() int
	playsHours   func() int
	now          func() time.Time

	mediaSem *semaphore.Weighted

	mu      sync.Mutex
	pending map[int64]struct{}
	forced  map[int64]struct{}
	retries map[int64]int
	misses  map[int64]time.Time
	wake    chan struct{}
}

func NewService(store Store, covers CoverStore, opts ServiceOptions) *Service {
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
	if opts.HTTPClient == nil {
		opts.HTTPClient = &http.Client{Timeout: defaultThumbTimeout}
	}
	if opts.ThumbBaseURL == "" {
		opts.ThumbBaseURL = defaultThumbBase
	}
	if opts.MissBackoff <= 0 {
		opts.MissBackoff = defaultMissBackoff
	}
	if opts.EnrichWait <= 0 {
		opts.EnrichWait = defaultEnrichWait
	}
	if opts.SyncInterval <= 0 {
		opts.SyncInterval = defaultSyncInterval
	}
	if opts.Now == nil {
		opts.Now = time.Now
	}
	s := &Service{
		store:        store,
		covers:       covers,
		wikidata:     opts.Wikidata,
		musicbrainz:  opts.MusicBrainz,
		kastden:      opts.Kastden,
		kprofiles:    opts.Kprofiles,
		spotify:      opts.Spotify,
		plays:        opts.Plays,
		httpClient:   opts.HTTPClient,
		thumbBase:    opts.ThumbBaseURL,
		missBackoff:  opts.MissBackoff,
		enrichWait:   opts.EnrichWait,
		syncInterval: opts.SyncInterval,
		enabled:      opts.Enabled,
		syncHours:    opts.SyncHours,
		playsHours:   opts.PlaysHours,
		now:          opts.Now,
		mediaSem:     semaphore.NewWeighted(maxMediaDownloads),
		pending:      make(map[int64]struct{}),
		forced:       make(map[int64]struct{}),
		retries:      make(map[int64]int),
		misses:       make(map[int64]time.Time),
		wake:         make(chan struct{}, 1),
	}
	s.catalog.Store(NewCatalog(Snapshot{}))
	return s
}

// Catalog returns the current immutable catalog snapshot.
func (s *Service) Catalog() *Catalog {
	return s.catalog.Load()
}

// Reload replaces the in-memory Catalog snapshot from Store.
func (s *Service) Reload(ctx context.Context) error {
	if s.store == nil {
		return nil
	}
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
	if s.enabled != nil && !s.enabled() {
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

// DrainEnrichBatch pops up to maxEnrichBatch queued IDs and enriches them in one Wikidata query.
func (s *Service) DrainEnrichBatch(ctx context.Context) ([]EnrichResult, error) {
	onlyForced := s.enabled != nil && !s.enabled()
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
				if mbErr == nil {
					s.markMiss(id)
				} else {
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
			return results, err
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
	return results, nil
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
		return EnrichResult{ArtistID: a.ID, MusicBrainzID: mbid, Source: SourceMusicBrainz}, mbid != a.MusicBrainzID, err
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

func (s *Service) seedUnenriched(ctx context.Context) {
	lister, ok := s.store.(unenrichedLister)
	if !ok || s.store == nil {
		return
	}
	ids, err := lister.ListUnenrichedArtistIDs(ctx, maxEnrichBatch)
	if err != nil {
		if ctx.Err() == nil {
			slog.WarnContext(ctx, "kpop: list unenriched artists failed", "err", err)
		}
		return
	}
	for _, id := range ids {
		s.EnrichArtist(id)
	}
}

// DownloadYouTubeThumb fetches maxresdefault.jpg, falls back to hqdefault.jpg, and saves via CoverStore.
func (s *Service) DownloadYouTubeThumb(ctx context.Context, videoID string) (string, error) {
	if s.covers == nil {
		return "", errors.New("kpop: cover store not configured")
	}
	if err := s.mediaSem.Acquire(ctx, 1); err != nil {
		return "", err
	}
	defer s.mediaSem.Release(1)
	for _, variant := range []string{"maxresdefault.jpg", "hqdefault.jpg"} {
		url := fmt.Sprintf("%s/%s/%s", s.thumbBase, videoID, variant)
		data, status, err := s.fetchBytes(ctx, url)
		if err != nil {
			continue
		}
		if status == http.StatusOK && len(data) > 0 {
			return s.covers.SaveCover(ctx, data)
		}
	}
	return "", fmt.Errorf("kpop: no thumbnail available for %s", videoID)
}

func (s *Service) fetchBytes(ctx context.Context, rawURL string) ([]byte, int, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, 0, err
	}
	req.Header.Set("User-Agent", defaultUserAgent)
	resp, err := s.httpClient.Do(req)
	if err != nil {
		return nil, 0, err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return nil, resp.StatusCode, nil
	}
	data, err := readLimited(resp.Body, maxThumbBytes)
	return data, resp.StatusCode, err
}

func (s *Service) currentSyncInterval() time.Duration {
	if s.syncHours != nil {
		if h := s.syncHours(); h > 0 {
			return time.Duration(h) * time.Hour
		}
	}
	return s.syncInterval
}

func (s *Service) currentPlaysInterval() time.Duration {
	if s.playsHours != nil {
		if h := s.playsHours(); h > 0 {
			return time.Duration(h) * time.Hour
		}
	}
	return defaultPlaysInterval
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

func (s *Service) syncCatalog(ctx context.Context) {
	started := s.now()
	s.seedUnenriched(ctx)
	items := 0
	var runErr error
	for s.hasPending() {
		if ctx.Err() != nil {
			return
		}
		if s.enabled != nil && !s.enabled() && !s.hasForced() {
			break
		}
		res, err := s.DrainEnrichBatch(ctx)
		items += len(res)
		if err != nil {
			runErr = err
			if ctx.Err() == nil {
				slog.WarnContext(ctx, "kpop: enrich batch failed", "err", err)
			}
			break
		}
	}
	if s.store != nil && (s.enabled == nil || s.enabled()) && len(s.Catalog().artists) > 0 {
		n, err := s.refreshIdols(ctx)
		items += n
		runErr = errors.Join(runErr, err)
	}
	if err := s.Reload(ctx); err != nil {
		if runErr == nil {
			runErr = err
		}
		if ctx.Err() == nil {
			slog.WarnContext(ctx, "kpop: catalog reload failed", "err", err)
		}
	}
	if s.store != nil {
		fin := s.now()
		status, errStr := "ok", ""
		if runErr != nil {
			status, errStr = "error", runErr.Error()
		}
		if err := s.store.RecordSyncRun(ctx, SyncRun{
			Source:     "kpop_catalog",
			StartedAt:  started,
			FinishedAt: &fin,
			Status:     status,
			Items:      items,
			Error:      errStr,
		}); err != nil && ctx.Err() == nil {
			slog.WarnContext(ctx, "kpop: record catalog sync failed", "err", err)
		}
	}
}

// RefreshPlays stores the chart rows of catalog artists and records a kpop_plays sync run.
func (s *Service) RefreshPlays(ctx context.Context) (int, error) {
	if len(s.plays) == 0 || s.store == nil {
		return 0, nil
	}
	started := s.now()
	total := 0
	var errs []error
	if err := s.Reload(ctx); err != nil {
		errs = append(errs, err)
	} else {
		for _, p := range s.plays {
			if p == nil {
				continue
			}
			n, err := s.refreshChart(ctx, p)
			total += n
			if err != nil {
				errs = append(errs, fmt.Errorf("%s: %w", p.Name(), err))
				if ctx.Err() == nil {
					slog.WarnContext(ctx, "kpop: plays provider failed", "provider", p.Name(), "err", err)
				}
			}
		}
		if total > 0 {
			errs = append(errs, s.Reload(ctx))
		}
	}
	runErr := errors.Join(errs...)
	fin := s.now()
	status, errStr := "ok", ""
	if runErr != nil {
		status, errStr = "error", runErr.Error()
	}
	err := s.store.RecordSyncRun(ctx, SyncRun{
		Source:     "kpop_plays",
		StartedAt:  started,
		FinishedAt: &fin,
		Status:     status,
		Items:      total,
		Error:      errStr,
	})
	return total, errors.Join(runErr, err)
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

// Run runs the coalesced enrichment loop, periodic catalog sync, and plays refresh until ctx is cancelled.
func (s *Service) Run(ctx context.Context) {
	if err := s.Reload(ctx); err != nil && ctx.Err() == nil {
		slog.WarnContext(ctx, "kpop: initial catalog load failed", "err", err)
	}
	if s.enabled == nil || s.enabled() {
		s.seedUnenriched(ctx)
	}
	syncInterval := s.currentSyncInterval()
	syncTicker := time.NewTicker(syncInterval)
	defer syncTicker.Stop()
	playsInterval := s.currentPlaysInterval()
	playsTicker := time.NewTicker(playsInterval)
	defer playsTicker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-s.wake:
			timer := time.NewTimer(s.enrichWait)
			select {
			case <-ctx.Done():
				timer.Stop()
				return
			case <-timer.C:
			}
			if s.enabled != nil && !s.enabled() && !s.hasForced() {
				continue
			}
			for s.hasPending() {
				if ctx.Err() != nil {
					return
				}
				if s.enabled != nil && !s.enabled() && !s.hasForced() {
					break
				}
				if _, err := s.DrainEnrichBatch(ctx); err != nil {
					if ctx.Err() == nil {
						slog.WarnContext(ctx, "kpop: enrich batch failed", "err", err)
					}
					break
				}
			}
		case <-syncTicker.C:
			if next := s.currentSyncInterval(); next != syncInterval {
				syncInterval = next
				syncTicker.Reset(syncInterval)
			}
			if s.enabled != nil && !s.enabled() {
				continue
			}
			s.syncCatalog(ctx)
		case <-playsTicker.C:
			if next := s.currentPlaysInterval(); next != playsInterval {
				playsInterval = next
				playsTicker.Reset(playsInterval)
			}
			if s.enabled != nil && !s.enabled() {
				continue
			}
			if len(s.plays) > 0 {
				if _, err := s.RefreshPlays(ctx); err != nil && ctx.Err() == nil {
					slog.WarnContext(ctx, "kpop: plays refresh failed", "err", err)
				}
			}
		}
	}
}
