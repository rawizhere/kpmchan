package kpop

import (
	"slices"
	"strconv"
	"strings"
	"unicode"

	"golang.org/x/text/cases"
	"golang.org/x/text/unicode/norm"
)

var folder = cases.Fold()

// Normalize matches kpopmaxxing's squash: NFC + case-fold + drop whitespace and punctuation.
func Normalize(s string) string {
	if s == "" {
		return ""
	}
	if isASCII(s) {
		return normalizeASCII(s)
	}
	folded := folder.String(norm.NFC.String(s))
	var b strings.Builder
	b.Grow(len(folded))
	for _, r := range folded {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
		}
	}
	return b.String()
}

func isASCII(s string) bool {
	for i := range len(s) {
		if s[i] >= 0x80 {
			return false
		}
	}
	return true
}

func normalizeASCII(s string) string {
	var b strings.Builder
	needsWrite := false
	for i := range len(s) {
		c := s[i]
		isLower := c >= 'a' && c <= 'z'
		isDigit := c >= '0' && c <= '9'
		if !isLower && !isDigit {
			needsWrite = true
			break
		}
	}
	if !needsWrite {
		return s
	}
	b.Grow(len(s))
	for i := range len(s) {
		c := s[i]
		switch {
		case c >= 'A' && c <= 'Z':
			b.WriteByte(c + ('a' - 'A'))
		case (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9'):
			b.WriteByte(c)
		}
	}
	return b.String()
}

// Generation maps a debut date string (YYYY or YYYY-MM-DD) to a K-pop generation.
func Generation(debut string) int {
	if len(debut) < 4 {
		return 0
	}
	year, err := strconv.Atoi(debut[:4])
	if err != nil {
		return 0
	}
	switch {
	case year >= 2023:
		return 5
	case year >= 2018:
		return 4
	case year >= 2012:
		return 3
	default:
		return 2
	}
}

type searchEntry struct {
	key  string
	hit  SearchHit
	rank int // lower wins ties (e.g. active before disbanded)
}

// Catalog is an immutable in-memory snapshot optimized for allocation-light autocomplete.
type Catalog struct {
	artists  []Artist
	idols    []Idol
	agencies []Agency
	mvs      []MV
	tracks   []Track

	artistEntries []searchEntry
	idolEntries   []searchEntry
	mvEntries     []searchEntry
	agencyEntries []searchEntry

	artistByKey   map[string]*Artist
	artistByID    map[int64]*Artist
	idolByKey     map[string]*Idol
	idolByStage   map[string]*Idol // unique stage names only
	idolByPair    map[idolPair]*Idol
	agencyByKey   map[string]*Agency
	mvByTrackKey  map[string]*MV
	trackByKey    map[string]*Track
	artistByAlias map[string]*Artist
}

type idolPair struct {
	stage string
	group string
}

// NewCatalog builds an immutable Catalog from a storage Snapshot.
func NewCatalog(snap Snapshot) *Catalog {
	c := &Catalog{
		artists:       slices.Clone(snap.Artists),
		idols:         slices.Clone(snap.Idols),
		agencies:      slices.Clone(snap.Agencies),
		mvs:           slices.Clone(snap.MVs),
		tracks:        slices.Clone(snap.Tracks),
		artistByKey:   make(map[string]*Artist, len(snap.Artists)*2),
		artistByID:    make(map[int64]*Artist, len(snap.Artists)),
		idolByKey:     make(map[string]*Idol, len(snap.Idols)*2),
		idolByPair:    make(map[idolPair]*Idol, len(snap.Idols)),
		agencyByKey:   make(map[string]*Agency, len(snap.Agencies)*2),
		mvByTrackKey:  make(map[string]*MV, len(snap.MVs)*2),
		trackByKey:    make(map[string]*Track, len(snap.Tracks)*2),
		artistByAlias: make(map[string]*Artist, len(snap.Artists)),
	}

	for i := range c.artists {
		a := &c.artists[i]
		if a.Generation == 0 {
			a.Generation = Generation(a.DebutDate)
		}
		if a.ID != 0 {
			c.artistByID[a.ID] = a
		}
	}

	// Active artists win key clashes over disbanded ones.
	artistOrder := make([]int, len(c.artists))
	for i := range artistOrder {
		artistOrder[i] = i
	}
	slices.SortStableFunc(artistOrder, func(i, j int) int {
		di := c.artists[i].DisbandedDate != ""
		dj := c.artists[j].DisbandedDate != ""
		if di != dj {
			if di {
				return 1
			}
			return -1
		}
		return strings.Compare(c.artists[i].Name, c.artists[j].Name)
	})

	c.artistEntries = make([]searchEntry, 0, len(c.artists)*2)
	for _, idx := range artistOrder {
		a := &c.artists[idx]
		rank := 0
		if a.DisbandedDate != "" {
			rank = 1
		}
		hit := SearchHit{
			Kind:      "artist",
			ID:        a.ID,
			Slug:      a.Slug,
			Name:      a.Name,
			Subtitle:  a.AgencyName,
			Secondary: a.NameKO,
			Photo:     a.Photo,
			External:  a.SpotifyID,
		}
		addKey := func(raw string, isAlias bool) {
			k := Normalize(raw)
			if k == "" {
				return
			}
			if _, exists := c.artistByKey[k]; !exists {
				c.artistByKey[k] = a
			}
			if isAlias {
				if _, exists := c.artistByAlias[k]; !exists {
					c.artistByAlias[k] = a
				}
			}
			c.artistEntries = append(c.artistEntries, searchEntry{key: k, hit: hit, rank: rank})
		}
		addKey(a.Name, false)
		addKey(a.NameKO, true)
		for _, alias := range a.Aliases {
			addKey(alias, true)
		}
	}
	sortEntries(c.artistEntries)

	stageCounts := make(map[string]int, len(c.idols))
	stageOwner := make(map[string]*Idol, len(c.idols))
	c.idolEntries = make([]searchEntry, 0, len(c.idols)*2)
	for i := range c.idols {
		id := &c.idols[i]
		groupName := id.ArtistName
		if groupName == "" && id.ArtistID != 0 {
			if g := c.artistByID[id.ArtistID]; g != nil {
				groupName = g.Name
				id.ArtistName = groupName
			}
		}
		hit := SearchHit{
			Kind:      "idol",
			ID:        id.ID,
			Slug:      id.Slug,
			Name:      id.StageName,
			Subtitle:  groupName,
			Secondary: id.RealName,
			Photo:     id.Photo,
		}
		stageKey := Normalize(id.StageName)
		groupKey := Normalize(groupName)
		if stageKey != "" {
			if _, exists := c.idolByKey[stageKey]; !exists {
				c.idolByKey[stageKey] = id
			}
			c.idolByPair[idolPair{stage: stageKey, group: groupKey}] = id
			if groupKey == "" {
				c.idolByPair[idolPair{stage: stageKey, group: ""}] = id
			}
			stageCounts[stageKey]++
			stageOwner[stageKey] = id
			c.idolEntries = append(c.idolEntries, searchEntry{key: stageKey, hit: hit})
		}
		for _, raw := range []string{id.RealName, id.RealNameKO} {
			if k := Normalize(raw); k != "" && k != stageKey {
				if _, exists := c.idolByKey[k]; !exists {
					c.idolByKey[k] = id
				}
				c.idolEntries = append(c.idolEntries, searchEntry{key: k, hit: hit, rank: 1})
			}
		}
		for _, alias := range id.Aliases {
			if k := Normalize(alias); k != "" && k != stageKey {
				if _, exists := c.idolByKey[k]; !exists {
					c.idolByKey[k] = id
				}
				c.idolEntries = append(c.idolEntries, searchEntry{key: k, hit: hit, rank: 1})
			}
		}
	}
	c.idolByStage = make(map[string]*Idol, len(stageCounts))
	for k, n := range stageCounts {
		if n == 1 {
			c.idolByStage[k] = stageOwner[k]
		}
	}
	sortEntries(c.idolEntries)

	c.agencyEntries = make([]searchEntry, 0, len(c.agencies)*2)
	for i := range c.agencies {
		ag := &c.agencies[i]
		hit := SearchHit{
			Kind:     "agency",
			ID:       ag.ID,
			Slug:     ag.Slug,
			Name:     ag.Name,
			Subtitle: ag.Holding,
			Photo:    ag.Logo,
		}
		add := func(raw string, rank int) {
			k := Normalize(raw)
			if k == "" {
				return
			}
			if _, exists := c.agencyByKey[k]; !exists {
				c.agencyByKey[k] = ag
			}
			c.agencyEntries = append(c.agencyEntries, searchEntry{key: k, hit: hit, rank: rank})
		}
		add(ag.Name, 0)
		for _, alias := range ag.Aliases {
			add(alias, 1)
		}
	}
	sortEntries(c.agencyEntries)

	c.mvEntries = make([]searchEntry, 0, len(c.mvs)*2)
	for i := range c.mvs {
		mv := &c.mvs[i]
		hit := SearchHit{
			Kind:     "mv",
			ID:       mv.ID,
			Name:     mv.Title,
			Subtitle: mv.Artist,
			Photo:    mv.Thumb,
			External: mv.YouTubeID,
		}
		artistKey := Normalize(mv.Artist)
		if mv.ArtistID != 0 {
			if a := c.artistByID[mv.ArtistID]; a != nil {
				artistKey = Normalize(a.Name)
			}
		}
		add := func(raw string, rank int) {
			k := Normalize(raw)
			if k == "" {
				return
			}
			tk := artistKey + "|" + k
			if _, exists := c.mvByTrackKey[tk]; !exists {
				c.mvByTrackKey[tk] = mv
			}
			c.mvEntries = append(c.mvEntries, searchEntry{key: k, hit: hit, rank: rank})
		}
		add(mv.Title, 0)
		for _, alias := range mv.Aliases {
			add(alias, 1)
		}
	}
	sortEntries(c.mvEntries)

	for i := range c.tracks {
		tr := &c.tracks[i]
		artistKey := Normalize(tr.Artist)
		if tk := artistKey + "|" + Normalize(tr.Title); tk != "|" {
			if _, exists := c.trackByKey[tk]; !exists {
				c.trackByKey[tk] = tr
			}
		}
		for _, alias := range tr.Aliases {
			if tk := artistKey + "|" + Normalize(alias); tk != "|" {
				if _, exists := c.trackByKey[tk]; !exists {
					c.trackByKey[tk] = tr
				}
			}
		}
	}

	return c
}

func sortEntries(entries []searchEntry) {
	slices.SortFunc(entries, func(a, b searchEntry) int {
		if a.key != b.key {
			return strings.Compare(a.key, b.key)
		}
		if a.rank != b.rank {
			return a.rank - b.rank
		}
		return strings.Compare(a.hit.Name, b.hit.Name)
	})
}

// SearchArtists returns prefix matches first, then substring matches, deduped by ID/Name.
func (c *Catalog) SearchArtists(q string, limit int) []SearchHit {
	return searchEntries(c.artistEntries, q, limit)
}

func (c *Catalog) SearchIdols(q string, limit int) []SearchHit {
	return searchEntries(c.idolEntries, q, limit)
}

func (c *Catalog) SearchMVs(q string, limit int) []SearchHit {
	return searchEntries(c.mvEntries, q, limit)
}

func (c *Catalog) SearchAgencies(q string, limit int) []SearchHit {
	return searchEntries(c.agencyEntries, q, limit)
}

func searchEntries(entries []searchEntry, q string, limit int) []SearchHit {
	if limit <= 0 || len(entries) == 0 {
		return nil
	}
	nq := Normalize(q)
	if nq == "" {
		return nil
	}
	out := make([]SearchHit, 0, limit)
	// Binary search lands at the first key >= nq so prefix hits require no full scan.
	start, _ := slices.BinarySearchFunc(entries, nq, func(e searchEntry, target string) int {
		return strings.Compare(e.key, target)
	})
	for i := start; i < len(entries) && len(out) < limit; i++ {
		if !strings.HasPrefix(entries[i].key, nq) {
			break
		}
		if !containsHit(out, entries[i].hit) {
			out = append(out, entries[i].hit)
		}
	}
	if len(out) >= limit {
		return out
	}
	for i := range entries {
		if len(out) >= limit {
			break
		}
		e := &entries[i]
		if !strings.Contains(e.key, nq) || strings.HasPrefix(e.key, nq) {
			continue
		}
		if !containsHit(out, e.hit) {
			out = append(out, e.hit)
		}
	}
	return out
}

func containsHit(out []SearchHit, h SearchHit) bool {
	for i := range out {
		if h.ID != 0 && out[i].ID == h.ID {
			return true
		}
		if h.ID == 0 && out[i].Name == h.Name && out[i].Subtitle == h.Subtitle {
			return true
		}
	}
	return false
}

// ResolveArtist looks up an artist by normalized name or alias.
func (c *Catalog) ResolveArtist(name string) (*Artist, bool) {
	if c == nil {
		return nil, false
	}
	k := Normalize(name)
	if k == "" {
		return nil, false
	}
	a, ok := c.artistByKey[k]
	return a, ok
}

// ResolveIdol looks up an idol by normalized stage, real name, or alias.
func (c *Catalog) ResolveIdol(name string) (*Idol, bool) {
	if c == nil {
		return nil, false
	}
	k := Normalize(name)
	if k == "" {
		return nil, false
	}
	id, ok := c.idolByKey[k]
	return id, ok
}

// ResolveAgency looks up an agency by normalized name or common suffix variants.
func (c *Catalog) ResolveAgency(name string) (*Agency, bool) {
	if c == nil {
		return nil, false
	}
	k := Normalize(name)
	if k == "" {
		return nil, false
	}
	for _, v := range AgencyVariants(k) {
		if ag, ok := c.agencyByKey[v]; ok {
			return ag, true
		}
	}
	return nil, false
}

// Artists returns a read-only view of all artists in the snapshot.
func (c *Catalog) Artists() []Artist {
	if c == nil {
		return nil
	}
	return c.artists
}

// Tracks returns a read-only view of all tracks in the snapshot.
func (c *Catalog) Tracks() []Track {
	if c == nil {
		return nil
	}
	return c.tracks
}

// ArtistByID returns the artist with the given ID, if present.
func (c *Catalog) ArtistByID(id int64) (*Artist, bool) {
	if c == nil {
		return nil, false
	}
	a, ok := c.artistByID[id]
	return a, ok
}

// ParentArtist returns the parent group for a subunit, or the artist itself.
func (c *Catalog) ParentArtist(a *Artist) *Artist {
	if a == nil || c == nil || a.ParentArtistID == 0 {
		return a
	}
	if p, ok := c.artistByID[a.ParentArtistID]; ok {
		return p
	}
	return a
}
