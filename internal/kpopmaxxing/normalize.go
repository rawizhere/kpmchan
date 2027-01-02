package kpopmaxxing

import (
	"math"
	"regexp"
	"strings"
	"unicode"

	"golang.org/x/text/cases"
	"golang.org/x/text/unicode/norm"
)

var (
	featRE      = regexp.MustCompile(`(?i)\s*[(\[](?:feat|ft|with)\.?\s+([^)\]]+)[)\]]`)
	guestSplit  = regexp.MustCompile(`(?i)\s*(?:,|&| x | and )\s*`)
	commaSplit  = regexp.MustCompile(`\s*,\s*`)
	regionTagRE = regexp.MustCompile(`(?i)\s*\((?:JP|KR|CN|EN|JPN)\)\s*$`)
	bracketTail = regexp.MustCompile(`^(.*?)\s*(?:\(([^()\[\]]*)\)|\[([^()\[\]]*)\])\s*$`)
	dashTail    = regexp.MustCompile(`^(.*)\s+[-–—]\s+([^()\[\]]*?)\s*$`)
	versionRE   = regexp.MustCompile(`(?i)^(?:(?:.*[^\pL\pN_])?(?:inst|instrumental|ver|version|remix|edit|sped[ -]up|slowed|acoustic|a ?cap+ella)\.?|live|(?:sped[ -]up|slowed|live (?:at|from|in|on))(?:[^\pL\pN_].*)?)$`)
	soloRE      = regexp.MustCompile(`(?i)(?:^|[^\pL\pN_])solo(?:$|[^\pL\pN_])`)
	agencyTail  = []string{"entertainment", "corporation", "corp", "records", "music", "label", "media", "group", "company", "inc", "ltd", "ent"}
	folder      = cases.Fold()
)

// NormalizeText applies NFC normalization and Unicode case folding matching Python casefold.
func NormalizeText(s string) string {
	return folder.String(norm.NFC.String(strings.TrimSpace(s)))
}

// Squash strips whitespace and punctuation after NFC + case folding.
func Squash(s string) string {
	if key, ok := squashASCII(s); ok {
		return key
	}
	folded := NormalizeText(s)
	var b strings.Builder
	b.Grow(len(folded))
	for _, r := range folded {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
		}
	}
	return b.String()
}

func squashASCII(s string) (string, bool) {
	clean := true
	for i := range len(s) {
		c := s[i]
		if c >= 0x80 {
			return "", false
		}
		clean = clean && (c >= 'a' && c <= 'z' || c >= '0' && c <= '9')
	}
	if clean {
		return s, true
	}
	var b strings.Builder
	b.Grow(len(s))
	for i := range len(s) {
		switch c := s[i]; {
		case c >= 'A' && c <= 'Z':
			b.WriteByte(c + ('a' - 'A'))
		case c >= 'a' && c <= 'z' || c >= '0' && c <= '9':
			b.WriteByte(c)
		}
	}
	return b.String(), true
}

// AgencyVariants returns candidate agency keys: as written, without corporate suffixes, then with common ones.
func AgencyVariants(squashed string) []string {
	if squashed == "" {
		return nil
	}
	out := []string{squashed}
	for _, suf := range agencyTail {
		if trimmed, ok := strings.CutSuffix(squashed, suf); ok && trimmed != "" {
			out = append(out, trimmed)
		}
	}
	return append(out, squashed+"entertainment", squashed+"music", squashed+"corporation")
}

// StripRegionTag removes trailing market qualifiers such as "(JP)" or "(KR)".
func StripRegionTag(s string) string {
	return regionTagRE.ReplaceAllString(strings.TrimSpace(s), "")
}

// SplitSong builds a canonical "<artist>|<title>" key and strips duplicate guest credits.
func SplitSong(artist, name string, cat CatalogLookup) (key, who, title string) {
	rawParts := commaSplit.Split(strings.TrimSpace(artist), -1)
	parts := make([]string, 0, len(rawParts))
	for _, p := range rawParts {
		if p = strings.TrimSpace(p); p != "" {
			parts = append(parts, p)
		}
	}
	title = strings.TrimSpace(name)
	matches := featRE.FindAllStringSubmatch(title, -1)
	for _, m := range matches {
		guests := make(map[string]bool)
		for _, g := range guestSplit.Split(m[1], -1) {
			if sq := Squash(g); sq != "" {
				guests[sq] = true
			}
		}
		if len(parts) > 1 {
			hasGuest := false
			for _, p := range parts[1:] {
				if guests[Squash(p)] {
					hasGuest = true
					break
				}
			}
			if hasGuest {
				kept := []string{parts[0]}
				for _, p := range parts[1:] {
					if !guests[Squash(p)] {
						kept = append(kept, p)
					}
				}
				parts = kept
				title = strings.Replace(title, m[0], "", 1)
			}
		}
	}
	who = strings.Join(parts, ", ")
	title = strings.TrimSpace(title)
	mainKey := ""
	if cat != nil {
		if found := cat.GroupsIn(who); len(found) > 0 {
			mainKey = found[0].Key
		}
	}
	if mainKey == "" && len(parts) > 0 {
		mainKey = Squash(parts[0])
	}
	return mainKey + "|" + Squash(title), who, title
}

// CanonicalOriginal gives "Song (Inst.)" and "Song - English Ver." the key of "Song". A member's solo is a song of its own.
func CanonicalOriginal(songKey, name string) string {
	idx := strings.IndexByte(songKey, '|')
	if idx < 0 {
		return songKey
	}
	title := name
	for {
		rest, ok := cutVersion(title)
		if !ok {
			break
		}
		title = rest
	}
	if title = Squash(title); title == "" {
		return songKey
	}
	return songKey[:idx+1] + title
}

func cutVersion(title string) (string, bool) {
	rest, tail := "", ""
	if m := bracketTail.FindStringSubmatch(title); m != nil {
		rest, tail = m[1], m[2]+m[3]
	} else if m := dashTail.FindStringSubmatch(title); m != nil {
		rest, tail = m[1], m[2]
	} else {
		return title, false
	}
	return rest, versionRE.MatchString(tail) && !soloRE.MatchString(tail)
}

// PlacePoints scores a 0-based rank in a list of n slots from 100 down to 30.
func PlacePoints(place, n int) int {
	denom := max(n-1, 1)
	if place < 0 {
		place = 0
	}
	if place > denom {
		place = denom
	}
	return 100 - (70*place)/denom
}

// RoundToEvenInt matches Python's IEEE 754 round-half-to-even builtin.
func RoundToEvenInt(x float64) int {
	if math.IsNaN(x) || math.IsInf(x, 0) {
		return 0
	}
	return int(math.RoundToEven(x))
}
