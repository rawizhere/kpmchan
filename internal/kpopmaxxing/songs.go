package kpopmaxxing

import (
	"sort"
	"strings"
)

// ExtractedSong is a deduplicated song or album mention extracted from ballots.
type ExtractedSong struct {
	Key    string `json:"key"`
	Artist string `json:"artist"`
	Name   string `json:"name"`
	Count  int    `json:"count"`
	Cover  string `json:"cover,omitempty"`
}

// ExtractSongs pulls release nominations (driven by AnswerType and IsChart/ScoreRole) from ballots.
func ExtractSongs(s SeasonSchema, ballots []Ballot, cat CatalogLookup) []ExtractedSong {
	byKey := make(map[string]*ExtractedSong)
	for _, b := range ballots {
		if b.Excluded || !IsCounted(s, b.State, s.MinFill) {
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
					row := byKey[key]
					if row == nil {
						row = &ExtractedSong{Key: key, Artist: who, Name: title}
						byKey[key] = row
					}
					row.Count++
					if row.Cover == "" {
						row.Cover = b.Images[k+"-img"]
					}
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
		return out[i].Key < out[j].Key
	})
	return out
}
