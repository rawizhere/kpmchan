package kpop

import (
	"slices"
	"strconv"
	"strings"

	"github.com/rawizhere/pabochan/internal/kpopmaxxing"
)

// Normalize is the scoring text key, shared so search and scoring agree.
func Normalize(s string) string {
	return kpopmaxxing.Squash(s)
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
	rank int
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

	artistByKey  map[string]*Artist
	artistByID   map[int64]*Artist
	idolByKey    map[string]*Idol
	idolByPair   map[idolPair]*Idol
	stageIdol    map[string]*Idol // stage names that only one group has
	soloIdol     map[string]*Idol
	hasMembers   map[int64]bool
	agencyByKey  map[string]*Agency
	mvByTrackKey map[string]*MV
	trackByKey   map[string]*Track
}

type idolPair struct {
	stage string
	group string
}

func NewCatalog(snap Snapshot) *Catalog {
	c := &Catalog{
		artists:      slices.Clone(snap.Artists),
		idols:        slices.Clone(snap.Idols),
		agencies:     slices.Clone(snap.Agencies),
		mvs:          slices.Clone(snap.MVs),
		tracks:       slices.Clone(snap.Tracks),
		artistByKey:  make(map[string]*Artist, len(snap.Artists)*2),
		artistByID:   make(map[int64]*Artist, len(snap.Artists)),
		idolByKey:    make(map[string]*Idol, len(snap.Idols)*2),
		idolByPair:   make(map[idolPair]*Idol, len(snap.Idols)),
		stageIdol:    make(map[string]*Idol, len(snap.Idols)),
		soloIdol:     make(map[string]*Idol),
		hasMembers:   make(map[int64]bool),
		agencyByKey:  make(map[string]*Agency, len(snap.Agencies)*2),
		mvByTrackKey: make(map[string]*MV, len(snap.MVs)*2),
		trackByKey:   make(map[string]*Track, len(snap.Tracks)*2),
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

	artistOrder := make([]int, len(c.artists))
	for i := range artistOrder {
		artistOrder[i] = i
	}
	slices.SortStableFunc(artistOrder, func(i, j int) int {
		pi := artistPriority(c.artists[i])
		pj := artistPriority(c.artists[j])
		if pi != pj {
			return pi - pj
		}
		// A bare calendar row must not hide the catalogue row of the same name.
		if bi, bj := c.artists[i].AgencyName == "", c.artists[j].AgencyName == ""; bi != bj {
			if bi {
				return 1
			}
			return -1
		}
		return strings.Compare(c.artists[i].Name, c.artists[j].Name)
	})
	// Names go first, so an alias never takes the key of another artist's own name.
	for _, idx := range artistOrder {
		if k := Normalize(c.artists[idx].Name); k != "" && c.artistByKey[k] == nil {
			c.artistByKey[k] = &c.artists[idx]
		}
	}

	c.artistEntries = make([]searchEntry, 0, len(c.artists)*2)
	for _, idx := range artistOrder {
		a := &c.artists[idx]
		rank := artistPriority(*a)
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
		addKey := func(raw string) {
			k := Normalize(raw)
			if k == "" {
				return
			}
			if _, exists := c.artistByKey[k]; !exists {
				c.artistByKey[k] = a
			}
			c.artistEntries = append(c.artistEntries, searchEntry{key: k, hit: hit, rank: rank})
		}
		addKey(a.Name)
		addKey(a.NameKO)
		for _, alias := range a.Aliases {
			addKey(alias)
		}
	}
	sortEntries(c.artistEntries)

	sharedStage := make(map[string]bool)
	c.idolEntries = make([]searchEntry, 0, len(c.idols)*2)
	for i := range c.idols {
		id := &c.idols[i]
		main := c.artistByID[id.ArtistID]
		if id.ArtistName == "" && main != nil {
			id.ArtistName = main.Name
		}
		groups := []string{Normalize(id.ArtistName)}
		for _, gid := range id.GroupIDs {
			if g := c.artistByID[gid]; g != nil && gid != id.ArtistID {
				groups = append(groups, Normalize(g.Name))
			}
			c.hasMembers[gid] = true
		}
		c.hasMembers[id.ArtistID] = true
		if id.ArtistID == 0 {
			groups = append(groups, "") // a soloist is named without the group she left
		}
		addPairs := func(name string) {
			for _, g := range groups {
				if pair := (idolPair{stage: name, group: g}); c.idolByPair[pair] == nil {
					c.idolByPair[pair] = id
				}
			}
		}
		hit := SearchHit{
			Kind:     "idol",
			ID:       id.ID,
			Slug:     id.Slug,
			Name:     id.StageName,
			Subtitle: id.ArtistName,
			Photo:    id.Photo,
		}
		stageKey := Normalize(id.StageName)
		if stageKey != "" {
			if _, exists := c.idolByKey[stageKey]; !exists {
				c.idolByKey[stageKey] = id
			}
			addPairs(stageKey)
			switch {
			case id.ArtistID == 0:
				if c.soloIdol[stageKey] == nil {
					c.soloIdol[stageKey] = id
				}
			case main == nil || main.ParentArtistID != 0:
			case c.stageIdol[stageKey] == nil:
				c.stageIdol[stageKey] = id
			case c.stageIdol[stageKey].ArtistID != id.ArtistID:
				sharedStage[stageKey] = true
			}
			c.idolEntries = append(c.idolEntries, searchEntry{key: stageKey, hit: hit})
		}
		for _, name := range append([]string{id.RealName, id.RealNameKO}, id.Aliases...) {
			if k := Normalize(name); k != "" && k != stageKey {
				if _, exists := c.idolByKey[k]; !exists {
					c.idolByKey[k] = id
				}
				addPairs(k)
				c.idolEntries = append(c.idolEntries, searchEntry{key: k, hit: hit, rank: 1})
			}
		}
	}
	for k := range sharedStage {
		delete(c.stageIdol, k)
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
		artist := mv.Artist
		if a := c.artistByID[mv.ArtistID]; a != nil {
			artist = a.Name
		}
		add := func(raw string, rank int) {
			k := Normalize(raw)
			if k == "" {
				return
			}
			tk := TrackKey(c, artist, raw)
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
		tk := TrackKey(c, tr.Artist, tr.Title)
		if old, exists := c.trackByKey[tk]; !exists || old.Plays == 0 {
			c.trackByKey[tk] = tr
		}
	}

	return c
}

func artistPriority(a Artist) int {
	if a.DisbandedDate != "" {
		return 1
	}
	return 0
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

// ResolveAgency looks up an agency by normalized name or common suffix variants.
func (c *Catalog) ResolveAgency(name string) (*Agency, bool) {
	if c == nil {
		return nil, false
	}
	k := Normalize(name)
	if k == "" {
		return nil, false
	}
	for _, v := range kpopmaxxing.AgencyVariants(k) {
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
