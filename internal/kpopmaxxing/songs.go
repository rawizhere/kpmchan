package kpopmaxxing

import (
	"slices"
	"sort"
	"strings"
)

type ExtractedSong struct {
	Key    string `json:"key"`
	Artist string `json:"artist"`
	Name   string `json:"name"`
	Count  int    `json:"count"`
	// Album tells that Name is an album. A song and an album may share a key.
	Album bool `json:"album,omitempty"`
}

// Kind is the match kind in the database.
func (s ExtractedSong) Kind() string {
	if s.Album {
		return "album"
	}
	return "song"
}

func ExtractSongs(s SeasonSchema, ballots []Ballot, cat CatalogLookup) []ExtractedSong {
	byKey := make(map[ExtractedSong]*ExtractedSong)
	for _, b := range ballots {
		if !IsCounted(s, b) {
			continue
		}
		for _, c := range s.Categories {
			for _, n := range c.Nominations {
				if !n.Enabled || n.AnswerType != AnswerTypeRelease {
					continue
				}
				if !n.IsChart && n.ScoreRole == ScoreRoleNone {
					continue
				}
				for _, k := range AnswerKeys(n) {
					artist := strings.TrimSpace(b.State.Texts[k+"-artist"])
					name := strings.TrimSpace(b.State.Texts[k+"-name"])
					if name == "" {
						name = strings.TrimSpace(b.State.Texts[k+"-cap"])
					}
					if name == "" {
						continue
					}
					key, who, title := SplitSong(artist, name, cat)
					id := ExtractedSong{Key: key, Album: n.ScoreRole == ScoreRoleAlbumChart}
					row := byKey[id]
					if row == nil {
						row = &ExtractedSong{Key: key, Artist: who, Name: title, Album: id.Album}
						byKey[id] = row
					}
					row.Count++
				}
			}
		}
	}
	out := make([]ExtractedSong, 0, len(byKey))
	for _, row := range byKey {
		out = append(out, *row)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Count != out[j].Count {
			return out[i].Count > out[j].Count
		}
		if out[i].Key != out[j].Key {
			return out[i].Key < out[j].Key
		}
		return !out[i].Album
	})
	return out
}

// PickTrack returns the index of the search result that is this song: the same artist and title, or the same title without its version tail.
func PickTrack(song ExtractedSong, found []ExtractedSong, cat CatalogLookup) int {
	loose := -1
	for i, f := range found {
		key, _, title := SplitSong(f.Artist, f.Name, cat)
		if key == song.Key {
			return i
		}
		if loose < 0 && CanonicalOriginal(key, title) == CanonicalOriginal(song.Key, song.Name) {
			loose = i
		}
	}
	return loose
}

// BuildPlaylist returns the matched tracks in the order of the ranking, each one once.
func BuildPlaylist(uriByKey map[string]string, ranked []SongResult) []string {
	var out []string
	for _, song := range ranked {
		if uri := uriByKey[song.Key]; uri != "" && !slices.Contains(out, uri) {
			out = append(out, uri)
		}
	}
	return out
}
