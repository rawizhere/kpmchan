package kpopmaxxing

// TrackCandidate is a catalog or Spotify track eligible for matching.
type TrackCandidate struct {
	URI    string `json:"uri"`
	Artist string `json:"artist"`
	Name   string `json:"name"`
	Image  string `json:"img,omitempty"`
}

// SongMatch records the resolved URI and match provenance for a song key.
type SongMatch struct {
	Key string `json:"key"`
	URI string `json:"uri"`
	How string `json:"how"`
}

// MatchSongs resolves extracted songs using manual overrides, cover URL, then canonical name.
func MatchSongs(songs []ExtractedSong, candidates []TrackCandidate, overrides map[string]SongMatch, cat CatalogLookup) []SongMatch {
	byCover := make(map[string]TrackCandidate, len(candidates))
	byKey := make(map[string]TrackCandidate, len(candidates))
	byBase := make(map[string]TrackCandidate, len(candidates))
	for _, c := range candidates {
		if c.URI == "" {
			continue
		}
		if c.Image != "" {
			if _, exists := byCover[c.Image]; !exists {
				byCover[c.Image] = c
			}
		}
		k, _, title := SplitSong(c.Artist, c.Name, cat)
		if _, exists := byKey[k]; !exists {
			byKey[k] = c
		}
		base := CanonicalOriginal(k, title)
		if _, exists := byBase[base]; !exists {
			byBase[base] = c
		}
	}

	out := make([]SongMatch, 0, len(songs))
	for _, s := range songs {
		if ov, ok := overrides[s.Key]; ok && ov.URI != "" {
			how := ov.How
			if how == "" {
				how = "manual"
			}
			out = append(out, SongMatch{Key: s.Key, URI: ov.URI, How: how})
			continue
		}
		if s.Cover != "" {
			if cand, ok := byCover[s.Cover]; ok {
				out = append(out, SongMatch{Key: s.Key, URI: cand.URI, How: "cover"})
				continue
			}
		}
		if cand, ok := byKey[s.Key]; ok {
			out = append(out, SongMatch{Key: s.Key, URI: cand.URI, How: "name"})
			continue
		}
		base := CanonicalOriginal(s.Key, s.Name)
		if cand, ok := byBase[base]; ok {
			out = append(out, SongMatch{Key: s.Key, URI: cand.URI, How: "name"})
		}
	}
	return out
}
