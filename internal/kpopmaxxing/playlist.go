package kpopmaxxing

// BuildPlaylist returns deduplicated track URIs ordered by the ranked song list.
func BuildPlaylist(matches []SongMatch, ranked []SongResult) []string {
	uriByKey := make(map[string]string, len(matches))
	for _, m := range matches {
		if m.Key != "" && m.URI != "" {
			uriByKey[m.Key] = m.URI
		}
	}
	seen := make(map[string]bool, len(ranked))
	out := make([]string, 0, len(ranked))
	for _, song := range ranked {
		uri := uriByKey[song.Key]
		if uri == "" || seen[uri] {
			continue
		}
		seen[uri] = true
		out = append(out, uri)
	}
	return out
}
