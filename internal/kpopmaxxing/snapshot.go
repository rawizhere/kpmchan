package kpopmaxxing

import (
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"sync/atomic"
)

// GzipArtifact holds a pre-compressed JSON payload and its strong ETag.
type GzipArtifact struct {
	Raw  []byte
	Gzip []byte
	ETag string
}

// FrozenSnapshot holds immutable pre-gzipped payloads for a published season.
type FrozenSnapshot struct {
	SeasonSlug string
	Rev        int
	Schema     GzipArtifact
	Layout     GzipArtifact
	Wrapped    GzipArtifact
	Details    GzipArtifact
	Deck       GzipArtifact
	Cues       GzipArtifact
}

// BuildFrozenSnapshot marshals and pre-gzips all read-heavy season artifacts once.
func BuildFrozenSnapshot(s SeasonSchema, layout LayoutPlan, w WrappedResult, details DetailsView, deck SlideDeck, cues CueSheet) (*FrozenSnapshot, error) {
	schemaArt, err := makeGzipArtifact(s)
	if err != nil {
		return nil, err
	}
	layoutArt, err := makeGzipArtifact(layout)
	if err != nil {
		return nil, err
	}
	wrappedArt, err := makeGzipArtifact(w)
	if err != nil {
		return nil, err
	}
	detailsArt, err := makeGzipArtifact(details)
	if err != nil {
		return nil, err
	}
	deckArt, err := makeGzipArtifact(deck)
	if err != nil {
		return nil, err
	}
	cuesArt, err := makeGzipArtifact(cues)
	if err != nil {
		return nil, err
	}
	return &FrozenSnapshot{
		SeasonSlug: s.Slug,
		Rev:        s.Rev,
		Schema:     schemaArt,
		Layout:     layoutArt,
		Wrapped:    wrappedArt,
		Details:    detailsArt,
		Deck:       deckArt,
		Cues:       cuesArt,
	}, nil
}

func makeGzipArtifact(v any) (GzipArtifact, error) {
	raw, err := json.Marshal(v)
	if err != nil {
		return GzipArtifact{}, err
	}
	var buf bytes.Buffer
	gw, err := gzip.NewWriterLevel(&buf, gzip.BestSpeed)
	if err != nil {
		return GzipArtifact{}, err
	}
	if _, err := gw.Write(raw); err != nil {
		_ = gw.Close()
		return GzipArtifact{}, err
	}
	if err := gw.Close(); err != nil {
		return GzipArtifact{}, err
	}
	sum := sha256.Sum256(raw)
	return GzipArtifact{
		Raw:  raw,
		Gzip: buf.Bytes(),
		ETag: `"` + hex.EncodeToString(sum[:8]) + `"`,
	}, nil
}

// SnapshotCache provides lock-free atomic reads for a season's FrozenSnapshot.
type SnapshotCache struct {
	ptr atomic.Pointer[FrozenSnapshot]
}

// Load returns the currently cached snapshot, or nil if unset.
func (c *SnapshotCache) Load() *FrozenSnapshot {
	return c.ptr.Load()
}

// Store atomically replaces the cached snapshot.
func (c *SnapshotCache) Store(snap *FrozenSnapshot) {
	c.ptr.Store(snap)
}
