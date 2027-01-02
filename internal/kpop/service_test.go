package kpop

import (
	"context"
	"net/http"
	"net/http/httptest"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

type memStore struct {
	mu      sync.Mutex
	artists map[int64]Artist
	idols   []Idol
	saved   []EnrichResult
	plays   map[string]int64
	runs    map[string]SyncRun
	started []string
}

func (m *memStore) LoadCatalog(context.Context) (Snapshot, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := Snapshot{Idols: m.idols, Artists: make([]Artist, 0, len(m.artists))}
	for _, a := range m.artists {
		out.Artists = append(out.Artists, a)
	}
	return out, nil
}

func (m *memStore) GetArtistsByIDs(_ context.Context, ids []int64) ([]Artist, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]Artist, 0, len(ids))
	for _, id := range ids {
		if a, ok := m.artists[id]; ok {
			out = append(out, a)
		}
	}
	return out, nil
}

func (m *memStore) SaveEnrichResults(_ context.Context, results []EnrichResult) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.saved = append(m.saved, results...)
	for _, r := range results {
		a := m.artists[r.ArtistID]
		if a.ManualOverride {
			continue
		}
		if r.Fandom != "" {
			a.Fandom = r.Fandom
		}
		a.Source = r.Source
		m.artists[r.ArtistID] = a
	}
	return nil
}

func (m *memStore) SaveIdols(_ context.Context, idols []Idol) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.idols = idols
	return nil
}
func (m *memStore) SaveArtistPlays(context.Context, []ArtistPlay) error { return nil }

func (m *memStore) SaveIdolPhoto(context.Context, int64, []byte) error { return nil }

func (m *memStore) SaveTrackPlays(_ context.Context, key string, p SongPlay) error {
	m.plays[key] = p.Plays
	return nil
}
func (m *memStore) UnenrichedArtistIDs(context.Context) ([]int64, error) { return nil, nil }
func (m *memStore) SyncRuns(context.Context) (map[string]SyncRun, error) { return m.runs, nil }
func (m *memStore) StartSyncRun(_ context.Context, job string) error {
	m.started = append(m.started, job)
	return nil
}
func (m *memStore) FinishSyncRun(context.Context, string, int, error) error { return nil }

func TestCoalescedEnrichArtist(t *testing.T) {
	var sparqlCalls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		sparqlCalls.Add(1)
		_, _ = w.Write([]byte(`{"results":{"bindings":[{
			"item":{"value":"http://www.wikidata.org/entity/Q1"},
			"itemLabel":{"value":"aespa"},
			"fandom":{"value":"MY"}
		}]}}`))
	}))
	defer srv.Close()

	st := &memStore{artists: map[int64]Artist{
		1: {ID: 1, Name: "aespa", WikidataID: "Q1"},
		2: {ID: 2, Name: "Missing", WikidataID: "Q2"},
		3: {ID: 3, Name: "Manual", WikidataID: "Q3", ManualOverride: true, Fandom: "StaffSet"},
	}}
	now := time.Now()
	svc := NewService(st, ServiceOptions{
		Wikidata:    NewWikidataClient(srv.URL, srv.Client()),
		MissBackoff: time.Hour,
		Now:         func() time.Time { return now },
	})

	if !svc.EnrichArtist(1) {
		t.Fatal("first EnrichArtist(1) should enqueue")
	}
	if svc.EnrichArtist(1) {
		t.Fatal("duplicate EnrichArtist(1) should be deduped")
	}
	svc.EnrichArtist(2)
	svc.EnrichArtist(3)

	if n, err := svc.drain(t.Context()); err != nil || n != 2 { // the manual one and the found one
		t.Fatalf("drain: %d, %v", n, err)
	}
	if sparqlCalls.Load() != 1 {
		t.Fatalf("expected 1 coalesced SPARQL call, got %d", sparqlCalls.Load())
	}
	if st.artists[1].Fandom != "MY" {
		t.Fatalf("expected artist 1 fandom updated to MY, got %q", st.artists[1].Fandom)
	}
	if st.artists[3].Fandom != "StaffSet" {
		t.Fatalf("manual_override artist 3 must not be overwritten, got %q", st.artists[3].Fandom)
	}
	if svc.EnrichArtist(2) {
		t.Fatal("artist 2 should be in negative-miss backoff")
	}
}

func TestForcedEnrichRetriesWithSyncOff(t *testing.T) {
	asked := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if asked++; asked == 1 {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		_, _ = w.Write([]byte(`{"results":{"bindings":[{"item":{"value":"http://www.wikidata.org/entity/Q1"},"fandom":{"value":"MY"}}]}}`))
	}))
	defer srv.Close()
	st := &memStore{artists: map[int64]Artist{1: {ID: 1, Name: "aespa", WikidataID: "Q1"}, 2: {ID: 2, Name: "æspa", WikidataID: "Q1"}}}
	svc := NewService(st, ServiceOptions{Wikidata: NewWikidataClient(srv.URL, srv.Client()), Enabled: func() bool { return false }})
	svc.ForceEnrichArtist(1)
	svc.ForceEnrichArtist(2)
	svc.tick(t.Context())
	svc.tick(t.Context())
	if asked != 2 || st.artists[1].Fandom != "MY" || st.artists[2].Fandom != "MY" {
		t.Fatalf("asked %d times, got %+v", asked, st.artists)
	}
}

func TestScheduleSurvivesRestart(t *testing.T) {
	now := time.Now()
	enabled := true
	st := &memStore{runs: map[string]SyncRun{
		JobCatalog: {StartedAt: now.Add(-2 * time.Hour)},
		JobPlays:   {StartedAt: now.Add(-2 * time.Hour), Error: "down"},
	}}
	svc := NewService(st, ServiceOptions{Enabled: func() bool { return enabled }, Now: func() time.Time { return now }})
	svc.runDue(t.Context())
	if !slices.Equal(st.started, []string{JobPlays}) {
		t.Fatalf("started %v, want only the failed job to be retried", st.started)
	}
	enabled, st.runs = false, nil
	svc.runDue(t.Context())
	if len(st.started) != 1 {
		t.Fatalf("a switched off sync started %v", st.started)
	}
	if !svc.SyncNow() || len(svc.jobs) != 2 {
		t.Fatal("staff must be able to sync with the schedule off")
	}
}

type songPages map[string][]SongPlay

func (p songPages) FetchSongs(_ context.Context, id string) ([]SongPlay, error) { return p[id], nil }

func TestSongPlays(t *testing.T) {
	st := &memStore{plays: map[string]int64{}}
	svc := NewService(st, ServiceOptions{SongPlays: songPages{"a": {
		{TrackID: "other", Title: "Drama", Plays: 5}, {TrackID: "t1", Title: "Drama", Plays: 3}, {TrackID: "x", Title: "Whiplash", Plays: 7},
	}}})
	svc.catalog.Store(NewCatalog(Snapshot{Tracks: []Track{
		{SongKey: "by id", SpotifyID: "t1", Title: "Drama", ArtistIDs: []string{"a"}},
		{SongKey: "by title", Title: "WHIPLASH", ArtistIDs: []string{"a"}},
		{SongKey: "by staff", SpotifyID: "x", Title: "Whiplash", ArtistIDs: []string{"a"}, ManualOverride: true},
	}}))
	if n, err := svc.refreshSongPlays(t.Context()); err != nil || n != 2 || st.plays["by id"] != 3 || st.plays["by title"] != 7 {
		t.Fatalf("updated %d, %v: %v", n, err, st.plays)
	}
}
