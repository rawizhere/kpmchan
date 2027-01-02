package kpopmaxxing

import (
	"cmp"
	"sort"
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

	closestPeer := make(map[string]string)
	closestScore := make(map[string]int)
	for _, m := range w.Matches {
		a, b := m.Pair[0], m.Pair[1]
		if _, ok := closestPeer[a]; !ok || m.Score > closestScore[a] {
			closestPeer[a] = b
			closestScore[a] = m.Score
		}
		if _, ok := closestPeer[b]; !ok || m.Score > closestScore[b] {
			closestPeer[b] = a
			closestScore[b] = m.Score
		}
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
			ClosestPeer:  closestPeer[nick],
			ClosestScore: closestScore[nick],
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
