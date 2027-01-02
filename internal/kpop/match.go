package kpop

import (
	"regexp"
	"strings"

	"github.com/rawizhere/pabochan/internal/kpopmaxxing"
)

var (
	artistSplitRe = regexp.MustCompile(`(?i)\s*(?:,|&| x | feat\.? | with )\s*`)
	parenRe       = regexp.MustCompile(`^(.+?)\s*\((.+)\)$`)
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

// HoldingOf returns the parent conglomerate for known K-pop labels.
func HoldingOf(agency string) string {
	return holdings[Normalize(agency)]
}

// TrackKey builds the same artist|title key that scoring uses.
func TrackKey(c *Catalog, artist, title string) string {
	key, _, _ := kpopmaxxing.SplitSong(artist, title, &CatalogAdapter{cat: c})
	return key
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
	trimmed := strings.TrimSpace(kpopmaxxing.StripRegionTag(text))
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
	mv, ok := c.mvByTrackKey[TrackKey(c, artist, title)]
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
