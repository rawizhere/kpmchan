package kpopmaxxing

import (
	"cmp"
	"slices"
	"sort"
	"strings"
)

type DetailsNomination struct {
	Slug        string        `json:"slug"`
	Title       string        `json:"title"`
	ShortTitle  string        `json:"short_title"`
	Category    string        `json:"category"`
	Kind        string        `json:"kind"`
	Weight      int           `json:"weight,omitempty"`
	Respondents int           `json:"respondents"`
	MaxPoints   int           `json:"max_points,omitempty"`
	Ranks       []int         `json:"ranks,omitempty"`
	Top         []RankedEntry `json:"top"`
}

type DetailsGroup struct {
	Key         string              `json:"key"`
	Title       string              `json:"title"`
	Nominations []DetailsNomination `json:"nominations"`
}

type DetailsPerson struct {
	Nick         string    `json:"nick"`
	Answers      int       `json:"answers"`
	Noms         int       `json:"noms"`
	Fav          string    `json:"fav,omitempty"`
	Image        string    `json:"img,omitempty"`
	Pop          *int      `json:"pop,omitempty"`
	ClosestPeer  string    `json:"closest_peer,omitempty"`
	ClosestScore int       `json:"closest_score,omitempty"`
	OwnCount     int       `json:"own_count"`
	Own          []OwnPick `json:"own,omitempty"`
}

type DetailsView struct {
	Forms   int             `json:"forms"`
	MinFill int             `json:"min_fill"`
	Groups  []DetailsGroup  `json:"groups"`
	People  []DetailsPerson `json:"people"`
	Artists []ArtistResult  `json:"artists"`
	Idols   []IdolResult    `json:"idols"`
	Songs   []SongResult    `json:"songs"`
	Matches []MatchResult   `json:"matches"`
}

// DetailsFilter picks the answers that mention all of it.
type DetailsFilter struct {
	Voter  string
	Artist string
	Idol   string
	Gen    int
	Query  string
}

// SearchText is what the artist and idol filters search in an entry. The page repeats it on its rows, so that details.js finds the same ones.
func (e RankedEntry) SearchText() (artist, idol string) {
	return strings.ToLower(e.Artist + " " + e.Group + " " + e.Name), strings.ToLower(e.Stage + " " + e.Name)
}

func (f DetailsFilter) matches(e RankedEntry) bool {
	artist, idol := e.SearchText()
	return (f.Gen <= 0 || e.Gen == f.Gen) &&
		strings.Contains(artist, strings.ToLower(f.Artist)) && strings.Contains(idol, strings.ToLower(f.Idol)) &&
		strings.Contains(artist+" "+idol, strings.ToLower(f.Query)) &&
		(f.Voter == "" || slices.ContainsFunc(e.Voters, func(v VoterRef) bool { return strings.EqualFold(v.Nick, f.Voter) }))
}

// Filter keeps the matching answers with the places that they have among all.
func (d DetailsView) Filter(f DetailsFilter) DetailsView {
	groups := d.Groups
	d.Groups = make([]DetailsGroup, len(groups))
	for i, g := range groups {
		noms := g.Nominations
		g.Nominations = make([]DetailsNomination, len(noms))
		for j, n := range noms {
			top, ranks := n.Top, n.Ranks
			n.Top, n.Ranks = nil, nil
			for k, e := range top {
				if f.matches(e) {
					n.Top, n.Ranks = append(n.Top, e), append(n.Ranks, ranks[k])
				}
			}
			g.Nominations[j] = n
		}
		d.Groups[i] = g
	}
	return d
}

func LocalizeDetails(s SeasonSchema, d DetailsView, lang string) DetailsView {
	loc := ResolveLocale(s, lang)
	catNames := make(map[string]string, len(loc.Categories))
	nomTitles := make(map[string]string)
	nomShorts := make(map[string]string)
	for _, cat := range loc.Categories {
		catNames[cat.Slug] = cat.Name
		for _, nom := range cat.Nominations {
			nomTitles[nom.Slug] = nom.Title
			if nom.ShortTitle != "" {
				nomShorts[nom.Slug] = nom.ShortTitle
			}
		}
	}
	groupLabels := map[string]LocalizedText{
		"music":     {En: "Music", Ru: "Музыка", Ko: "음악"},
		"artists":   {En: "Artists", Ru: "Артисты", Ko: "아티스트"},
		"idols":     {En: "Idols", Ru: "Айдолы", Ko: "아이돌"},
		"people":    {En: "People", Ru: "Люди", Ko: "인물"},
		"community": {En: "Community", Ru: "Сообщество", Ko: "커뮤니티"},
		"industry":  {En: "Industry", Ru: "Индустрия", Ko: "업계"},
		"lowlights": {En: "Lowlights", Ru: "Антирейтинг", Ko: "최악"},
		"confess":   {En: "Confessions", Ru: "Признания", Ko: "고백"},
		"awards":    {En: "Awards", Ru: "Номинации", Ko: "시상"},
		"other":     {En: "Other", Ru: "Другое", Ko: "기타"},
	}
	out := d
	out.Groups = make([]DetailsGroup, len(d.Groups))
	for i, g := range d.Groups {
		ng := g
		if lbl, ok := groupLabels[g.Key]; ok {
			ng.Title = lbl.Resolve(lang)
		} else if name, ok := catNames[g.Key]; ok && name != "" {
			ng.Title = name
		}
		ng.Nominations = make([]DetailsNomination, len(g.Nominations))
		for j, nm := range g.Nominations {
			nnm := nm
			if t, ok := nomTitles[nm.Slug]; ok && t != "" {
				nnm.Title = t
			}
			if st, ok := nomShorts[nm.Slug]; ok && st != "" {
				nnm.ShortTitle = st
			}
			ng.Nominations[j] = nnm
		}
		out.Groups[i] = ng
	}
	return out
}

// LocalizeWrapped puts the nomination titles of one language into results that were counted in another. Artists and idols hold titles too.
func LocalizeWrapped(s SeasonSchema, w WrappedResult, lang string) WrappedResult {
	type names struct{ category, title, short string }
	bySlug := make(map[string]names)
	for _, cat := range ResolveLocale(s, lang).Categories {
		for _, nom := range cat.Nominations {
			bySlug[nom.Slug] = names{cat.Name, nom.Title, nom.ShortTitle}
		}
	}
	titles := make(map[string]string)
	noms := make([]NominationResult, len(w.Nominations))
	for i, nm := range w.Nominations {
		if n, ok := bySlug[nm.Slug]; ok {
			titles[nm.Title] = cmp.Or(n.title, nm.Title)
			nm.Category, nm.Title, nm.ShortTitle = cmp.Or(n.category, nm.Category), cmp.Or(n.title, nm.Title), cmp.Or(n.short, nm.ShortTitle)
		}
		noms[i] = nm
	}
	cats := func(list []CatCount) []CatCount {
		out := make([]CatCount, len(list))
		for i, c := range list {
			out[i] = CatCount{Title: cmp.Or(titles[c.Title], c.Title), Count: c.Count}
		}
		return out
	}
	by := func(shares map[string]Share) map[string]Share {
		out := make(map[string]Share, len(shares))
		for nick, sh := range shares {
			out[nick] = Share{Points: sh.Points, Cats: cats(sh.Cats)}
		}
		return out
	}
	w.Nominations = noms
	w.Artists, w.Idols = slices.Clone(w.Artists), slices.Clone(w.Idols)
	for i, a := range w.Artists {
		pts := make(map[string]int, len(a.Pts))
		for title, n := range a.Pts {
			pts[cmp.Or(titles[title], title)] += n
		}
		w.Artists[i].Cats, w.Artists[i].By, w.Artists[i].Pts = cats(a.Cats), by(a.By), pts
	}
	for i, x := range w.Idols {
		w.Idols[i].Cats, w.Idols[i].By = cats(x.Cats), by(x.By)
	}
	return w
}

func BuildDetails(s SeasonSchema, w WrappedResult) DetailsView {
	categories := make(map[string]string)
	for _, cat := range s.Categories {
		for _, n := range cat.Nominations {
			categories[n.Slug] = cat.Slug
		}
	}
	groupOrder := make([]string, 0)
	groupMap := make(map[string]*DetailsGroup)
	for _, nm := range w.Nominations {
		key := cmp.Or(nm.DetailsGroup, categories[nm.Slug])
		g := groupMap[key]
		if g == nil {
			g = &DetailsGroup{Key: key, Title: key}
			groupMap[key] = g
			groupOrder = append(groupOrder, key)
		}
		short := nm.ShortTitle
		if short == "" {
			short = nm.Title
		}
		var maxPts int
		var ranks []int
		if len(nm.Top) > 0 {
			ranks = make([]int, len(nm.Top))
			for i, e := range nm.Top {
				ranks[i] = i + 1
				if e.Points > maxPts {
					maxPts = e.Points
				}
			}
		}
		g.Nominations = append(g.Nominations, DetailsNomination{
			Slug:        nm.Slug,
			Title:       nm.Title,
			ShortTitle:  short,
			Category:    nm.Category,
			Kind:        nm.Kind,
			Weight:      nm.Weight,
			Respondents: nm.Respondents,
			MaxPoints:   maxPts,
			Ranks:       ranks,
			Top:         nm.Top,
		})
	}
	groups := make([]DetailsGroup, 0, len(groupOrder))
	for _, k := range groupOrder {
		groups = append(groups, *groupMap[k])
	}

	people := make([]DetailsPerson, 0, len(w.People))
	for nick, p := range w.People {
		people = append(people, DetailsPerson{
			Nick:         nick,
			Answers:      p.Answers,
			Noms:         p.Noms,
			Fav:          p.Fav,
			Image:        p.Image,
			Pop:          p.Pop,
			ClosestPeer:  p.Peer,
			ClosestScore: p.PeerScore,
			OwnCount:     len(p.Own),
			Own:          p.Own,
		})
	}
	sort.Slice(people, func(i, j int) bool {
		return NormalizeText(people[i].Nick) < NormalizeText(people[j].Nick)
	})

	return DetailsView{
		Forms:   w.Forms,
		MinFill: w.MinFill,
		Groups:  groups,
		People:  people,
		Artists: w.Artists,
		Idols:   w.Idols,
		Songs:   w.Songs,
		Matches: w.Matches,
	}
}
