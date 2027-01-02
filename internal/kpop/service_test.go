package kpop

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

type memStore struct {
	mu      sync.Mutex
	artists map[int64]Artist
	saved   []EnrichResult
}

func (m *memStore) LoadCatalog(context.Context) (Snapshot, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := Snapshot{Artists: make([]Artist, 0, len(m.artists))}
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

func (m *memStore) SaveArtists(context.Context, []Artist) error  { return nil }
func (m *memStore) SaveIdols(context.Context, []Idol) error      { return nil }
func (m *memStore) SaveAgencies(context.Context, []Agency) error { return nil }
func (m *memStore) RecordSyncRun(context.Context, SyncRun) error { return nil }

type fakeCovers struct {
	saved []byte
}

func (f *fakeCovers) SaveCover(_ context.Context, src []byte) (string, error) {
	f.saved = append([]byte(nil), src...)
	return "abc123.jpg", nil
}

func TestCoalescedEnrichArtist(t *testing.T) {
	var sparqlCalls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		sparqlCalls.Add(1)
		// Return Q1 only; Q2 is a negative miss.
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
	svc := NewService(st, nil, ServiceOptions{
		Wikidata:    NewWikidataClient(srv.URL, "test", srv.Client()),
		MissBackoff: time.Hour,
		Now:         func() time.Time { return now },
	})

	// Queue ID 1 twice to verify deduping.
	if !svc.EnrichArtist(1) {
		t.Fatal("first EnrichArtist(1) should enqueue")
	}
	if svc.EnrichArtist(1) {
		t.Fatal("duplicate EnrichArtist(1) should be deduped")
	}
	svc.EnrichArtist(2)
	svc.EnrichArtist(3)

	results, err := svc.DrainEnrichBatch(context.Background())
	if err != nil {
		t.Fatalf("DrainEnrichBatch: %v", err)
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
	if len(results) != 2 {
		t.Fatalf("expected 2 results (manual + updated), got %+v", results)
	}
	// Artist 2 missed; re-enqueueing within backoff must be skipped.
	if svc.EnrichArtist(2) {
		t.Fatal("artist 2 should be in negative-miss backoff")
	}
}

func TestDownloadYouTubeThumbFallback(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "maxresdefault.jpg") {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		if strings.HasSuffix(r.URL.Path, "hqdefault.jpg") {
			_, _ = w.Write([]byte("fake-hq-jpeg"))
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	defer srv.Close()

	covers := &fakeCovers{}
	svc := NewService(&memStore{artists: map[int64]Artist{}}, covers, ServiceOptions{
		ThumbBaseURL: srv.URL,
		HTTPClient:   srv.Client(),
	})
	name, err := svc.DownloadYouTubeThumb(context.Background(), "dQw4w9WgXcQ")
	if err != nil || name != "abc123.jpg" || string(covers.saved) != "fake-hq-jpeg" {
		t.Fatalf("unexpected thumb fallback result: name=%q saved=%q err=%v", name, string(covers.saved), err)
	}
}
