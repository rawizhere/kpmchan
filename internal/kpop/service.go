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
)

const (
	maxEnrichBatch      = 50
	maxMediaDownloads   = 4
	defaultMissBackoff  = 6 * time.Hour
	defaultEnrichWait   = 250 * time.Millisecond
	defaultSyncInterval = 24 * time.Hour
	defaultThumbBase    = "https://i.ytimg.com/vi"
	defaultThumbTimeout = 10 * time.Second
	maxThumbBytes       = 5 << 20
)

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
	now          func() time.Time

	mediaSem *semaphore.Weighted

	mu      sync.Mutex
	pending map[int64]struct{}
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
		now:          opts.Now,
		mediaSem:     semaphore.NewWeighted(maxMediaDownloads),
		pending:      make(map[int64]struct{}),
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

// DrainEnrichBatch pops up to maxEnrichBatch queued IDs and enriches them in one Wikidata query.
func (s *Service) DrainEnrichBatch(ctx context.Context) ([]EnrichResult, error) {
	ids := s.popPending(maxEnrichBatch)
	if len(ids) == 0 {
		return nil, nil
	}
	artists, err := s.store.GetArtistsByIDs(ctx, ids)
	if err != nil {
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
				}
				continue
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
			for qid, id := range qidToID {
				if mbRes, ok := mbFallback[id]; ok {
					toSave = append(toSave, mbRes)
					results = append(results, mbRes)
					delete(qidToID, qid)
				}
			}
			if len(toSave) > 0 {
				_ = s.store.SaveEnrichResults(ctx, toSave)
				_ = s.Reload(ctx)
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
				Name:          wa.Name,
				NameKO:        wa.NameKO,
				DebutDate:     wa.DebutDate,
				DisbandedDate: wa.DisbandedDate,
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
			return results, err
		}
		if err := s.Reload(ctx); err != nil {
			return results, err
		}
	}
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
		Name:          mb.Name,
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

func (s *Service) popPending(limit int) []int64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.pending) == 0 {
		return nil
	}
	ids := make([]int64, 0, min(len(s.pending), limit))
	for id := range s.pending {
		ids = append(ids, id)
		delete(s.pending, id)
		if len(ids) >= limit {
			break
		}
	}
	return ids
}

func (s *Service) markMiss(id int64) {
	s.mu.Lock()
	s.misses[id] = s.now().Add(s.missBackoff)
	s.mu.Unlock()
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

// Run runs the coalesced enrichment loop and periodic catalog reload until ctx is cancelled.
func (s *Service) Run(ctx context.Context) {
	if err := s.Reload(ctx); err != nil && ctx.Err() == nil {
		slog.WarnContext(ctx, "kpop: initial catalog load failed", "err", err)
	}
	interval := s.currentSyncInterval()
	syncTicker := time.NewTicker(interval)
	defer syncTicker.Stop()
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
			if s.enabled != nil && !s.enabled() {
				continue
			}
			for s.hasPending() {
				if ctx.Err() != nil {
					return
				}
				if s.enabled != nil && !s.enabled() {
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
			if next := s.currentSyncInterval(); next != interval {
				interval = next
				syncTicker.Reset(interval)
			}
			if s.enabled != nil && !s.enabled() {
				continue
			}
			if err := s.Reload(ctx); err != nil && ctx.Err() == nil {
				slog.WarnContext(ctx, "kpop: catalog reload failed", "err", err)
			}
		}
	}
}
