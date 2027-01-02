package kpop

import (
	"regexp"
	"strings"
)

var (
	regionSuffixRe = regexp.MustCompile(`(?i)\s*\((?:JP|KR|CN|EN|JPN)\)\s*$`)
	artistSplitRe  = regexp.MustCompile(`(?i)\s*(?:,|&| x | feat\.? | with )\s*`)
	featuringRe    = regexp.MustCompile(`(?i)\s*[(\[](?:feat|ft|with)\.?\s+([^)\]]+)[)\]]`)
	guestSplitRe   = regexp.MustCompile(`(?i)\s*(?:,|&| x | and )\s*`)
	parenRe        = regexp.MustCompile(`^(.+?)\s*\((.+)\)$`)
)

var holdings = map[string]string{
	"bighitmusic":           "HYBE Corporation",
	"pledisentertainment":   "HYBE Corporation",
	"sourcemusic":           "HYBE Corporation",
	"beliftlab":             "HYBE Corporation",
	"kozentertainment":      "HYBE Corporation",
	"ador":                  "HYBE Corporation",
	"labelv":                "SM Entertainment",
	"screamrecords":         "SM Entertainment",
	"starshipentertainment": "Kakao Entertainment",
	"edamentertainment":     "Kakao Entertainment",
	"istentertainment":      "Kakao Entertainment",
	"antenna":               "Kakao Entertainment",
	"flexm":                 "Kakao Entertainment",
	"wakeone":               "CJ ENM",
	"laponeentertainment":   "CJ ENM",
}

// AgencyVariants expands short agency names like "JYP" or "HYBE" to common full forms.
func AgencyVariants(normKey string) []string {
	return []string{
		normKey,
		normKey + "entertainment",
		normKey + "music",
		normKey + "corporation",
	}
}

// HoldingOf returns the parent conglomerate for known K-pop labels.
func HoldingOf(agency string) string {
	return holdings[Normalize(agency)]
}

// StripFeaturing removes guests duplicated by Spotify in both artist and title fields.
func StripFeaturing(artist, title string) (string, string) {
	parts := make([]string, 0, 4)
	for p := range strings.SplitSeq(artist, ",") {
		if trimmed := strings.TrimSpace(p); trimmed != "" {
			parts = append(parts, trimmed)
		}
	}
	if len(parts) <= 1 {
		return strings.TrimSpace(artist), strings.TrimSpace(title)
	}
	cleanTitle := title
	for _, m := range featuringRe.FindAllStringSubmatch(title, -1) {
		guests := make(map[string]struct{}, 4)
		for _, g := range guestSplitRe.Split(m[1], -1) {
			if k := Normalize(g); k != "" {
				guests[k] = struct{}{}
			}
		}
		found := false
		for _, p := range parts[1:] {
			if _, ok := guests[Normalize(p)]; ok {
				found = true
				break
			}
		}
		if !found {
			continue
		}
		kept := parts[:1]
		for _, p := range parts[1:] {
			if _, ok := guests[Normalize(p)]; !ok {
				kept = append(kept, p)
			}
		}
		parts = kept
		cleanTitle = strings.Replace(cleanTitle, m[0], "", 1)
	}
	return strings.Join(parts, ", "), strings.TrimSpace(cleanTitle)
}

// TrackKey builds a canonical artist|title key using the main credited group.
func TrackKey(c *Catalog, artist, title string) string {
	cleanArtist, cleanTitle := StripFeaturing(artist, title)
	first := cleanArtist
	if head, _, ok := strings.Cut(cleanArtist, ","); ok {
		first = strings.TrimSpace(head)
	}
	groups := ResolveGroupsIn(c, cleanArtist)
	if len(groups) > 0 {
		return Normalize(groups[0].Name) + "|" + Normalize(cleanTitle)
	}
	return Normalize(first) + "|" + Normalize(cleanTitle)
}

// exactGroupMatch checks the full trimmed name first so groups with literal '&' stay intact.
func exactGroupMatch(c *Catalog, name string) (*Artist, bool) {
	a, ok := c.ResolveArtist(name)
	if !ok {
		return nil, false
	}
	return c.ParentArtist(a), true
}

// ResolveGroupsIn matches free-text answers to artists, crediting subunits to ParentArtistID.
func ResolveGroupsIn(c *Catalog, text string) []*Artist {
	if c == nil {
		return nil
	}
	trimmed := strings.TrimSpace(regionSuffixRe.ReplaceAllString(strings.TrimSpace(text), ""))
	if trimmed == "" {
		return nil
	}
	if a, ok := exactGroupMatch(c, trimmed); ok {
		return []*Artist{a}
	}
	var out []*Artist
	seen := make(map[int64]struct{}, 4)
	add := func(a *Artist) {
		p := c.ParentArtist(a)
		if p == nil {
			return
		}
		if p.ID != 0 {
			if _, dup := seen[p.ID]; dup {
				return
			}
			seen[p.ID] = struct{}{}
		}
		out = append(out, p)
	}
	for _, part := range artistSplitRe.Split(trimmed, -1) {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		if m := parenRe.FindStringSubmatch(part); m != nil {
			if a, ok := c.ResolveArtist(m[2]); ok {
				add(a)
				continue
			}
			matched := false
			for w := range strings.FieldsSeq(m[2]) {
				if a, ok := c.ResolveArtist(w); ok {
					add(a)
					matched = true
					break
				}
			}
			if matched {
				continue
			}
		}
		if a, ok := c.ResolveArtist(part); ok {
			add(a)
			continue
		}
		if id, ok := c.uniqueIdolByStage[Normalize(part)]; ok && id.ArtistID != 0 {
			if a, ok := c.ArtistByID(id.ArtistID); ok {
				add(a)
			}
		}
	}
	return out
}

// MatchSong looks up an MV by canonical artist and title/alias.
func MatchSong(c *Catalog, artist, title string) (*MV, bool) {
	if c == nil {
		return nil, false
	}
	tk := TrackKey(c, artist, title)
	if mv, ok := c.mvByTrackKey[tk]; ok {
		return mv, true
	}
	raw := Normalize(artist) + "|" + Normalize(title)
	mv, ok := c.mvByTrackKey[raw]
	return mv, ok
}

// MatchIdol resolves an idol by stage name and optional group name.
func MatchIdol(c *Catalog, stage, group string) (*Idol, bool) {
	if c == nil {
		return nil, false
	}
	sk := Normalize(stage)
	if sk == "" {
		return nil, false
	}
	gk := Normalize(group)
	if id, ok := c.idolByPair[idolPair{stage: sk, group: gk}]; ok {
		return id, true
	}
	if gk == "" {
		if id, ok := c.uniqueIdolByStage[sk]; ok {
			return id, true
		}
	}
	return c.ResolveIdol(stage)
}
