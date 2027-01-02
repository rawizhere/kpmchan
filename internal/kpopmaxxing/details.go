package kpopmaxxing

import "sort"

// DetailsNomination is a pre-ranked nomination block for the details HTML and filter UI.
type DetailsNomination struct {
	Slug        string        `json:"slug"`
	Title       string        `json:"title"`
	ShortTitle  string        `json:"short_title"`
	Category    string        `json:"category"`
	Kind        string        `json:"kind"`
	Weight      int           `json:"weight,omitempty"`
	Respondents int           `json:"respondents"`
	Top         []RankedEntry `json:"top"`
}

// DetailsGroup bundles nominations belonging to one section on the details page.
type DetailsGroup struct {
	Key         string              `json:"key"`
	Title       string              `json:"title"`
	Nominations []DetailsNomination `json:"nominations"`
}

// DetailsPerson is one participant entry for the details filter bar.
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

// DetailsView is the pre-ranked, pre-grouped structure backing no-JS HTML and interactive JS filtering.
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

// BuildDetails transforms a WrappedResult into a pre-grouped DetailsView.
func BuildDetails(_ SeasonSchema, w WrappedResult) DetailsView {
	groupOrder := make([]string, 0)
	groupMap := make(map[string]*DetailsGroup)
	for _, nm := range w.Nominations {
		key := nm.DetailsGroup
		if key == "" {
			key = nm.Category
		}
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
		g.Nominations = append(g.Nominations, DetailsNomination{
			Slug:        nm.Slug,
			Title:       nm.Title,
			ShortTitle:  short,
			Category:    nm.Category,
			Kind:        nm.Kind,
			Weight:      nm.Weight,
			Respondents: nm.Respondents,
			Top:         nm.Top,
		})
	}
	groups := make([]DetailsGroup, 0, len(groupOrder))
	for _, k := range groupOrder {
		groups = append(groups, *groupMap[k])
	}

	// Rule #97: compute each participant's closest match across all pairs.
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
