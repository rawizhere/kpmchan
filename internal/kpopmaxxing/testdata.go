package kpopmaxxing

import (
	"fmt"
	"math/rand"
	"strings"
)

// StaticCatalog is an in-memory CatalogLookup used by previews, tests, and benchmarks.
type StaticCatalog struct {
	Groups   map[string]ArtistInfo
	Stages   map[string]string
	Solos    map[string]string
	Agencies map[string]string
	Holdings map[string]string
	Logos    map[string]string
	Photos   map[string]string
	Facts    map[string]IdolFacts
	Pop      map[string]int
	Albums   map[string][]AlbumTrack
	Plays    map[string]PlayInfo
}

func (c *StaticCatalog) GroupsIn(text string) []ArtistInfo {
	if c == nil || text == "" {
		return nil
	}
	clean := StripRegionTag(text)
	if g, ok := c.Groups[Squash(clean)]; ok {
		return []ArtistInfo{g}
	}
	var out []ArtistInfo
	seen := make(map[string]bool)
	for _, part := range strings.Split(clean, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		var info ArtistInfo
		var ok bool
		if idx := strings.IndexByte(part, '('); idx >= 0 && strings.HasSuffix(part, ")") {
			inside := strings.TrimSpace(part[idx+1 : len(part)-1])
			info, ok = c.Groups[Squash(inside)]
		}
		if !ok {
			info, ok = c.Groups[Squash(part)]
		}
		if !ok {
			if gn, found := c.Stages[Squash(part)]; found {
				info, ok = c.Groups[Squash(gn)]
			}
		}
		if ok && !seen[info.Key] {
			seen[info.Key] = true
			out = append(out, info)
		}
	}
	return out
}

func (c *StaticCatalog) StageGroup(squashedStage string) (string, bool) {
	if c == nil {
		return "", false
	}
	g, ok := c.Stages[squashedStage]
	return g, ok
}

func (c *StaticCatalog) SoloCanonical(squashedName string) (string, bool) {
	if c == nil {
		return "", false
	}
	n, ok := c.Solos[squashedName]
	return n, ok
}

func (c *StaticCatalog) AgencyCanonical(squashedKey string) (string, bool) {
	if c == nil {
		return "", false
	}
	n, ok := c.Agencies[squashedKey]
	return n, ok
}

func (c *StaticCatalog) AgencyLogo(name string) string {
	if c == nil {
		return ""
	}
	return c.Logos[name]
}

func (c *StaticCatalog) AgencyHolding(name string) string {
	if c == nil {
		return ""
	}
	return c.Holdings[name]
}

func (c *StaticCatalog) PhotoFor(name string) string {
	if c == nil {
		return ""
	}
	return c.Photos[name]
}

func (c *StaticCatalog) IdolPhoto(fullName string) string {
	if c == nil {
		return ""
	}
	return c.Photos[fullName]
}

func (c *StaticCatalog) IdolFacts(stage, group string) (IdolFacts, bool) {
	if c == nil {
		return IdolFacts{}, false
	}
	f, ok := c.Facts[Squash(stage)+"|"+Squash(group)]
	return f, ok
}

func (c *StaticCatalog) ArtistPopularity(name string) (int, bool) {
	if c == nil {
		return 0, false
	}
	p, ok := c.Pop[name]
	return p, ok
}

func (c *StaticCatalog) AlbumTracks(songKey string) []AlbumTrack {
	if c == nil {
		return nil
	}
	return c.Albums[songKey]
}

func (c *StaticCatalog) SongPlays(songKey string) (PlayInfo, bool) {
	if c == nil {
		return PlayInfo{}, false
	}
	p, ok := c.Plays[songKey]
	return p, ok
}

// GenerateSyntheticBallots deterministically creates ballots for any SeasonSchema.
func GenerateSyntheticBallots(s SeasonSchema, count int, seed int64) ([]Ballot, *StaticCatalog) {
	rng := rand.New(rand.NewSource(seed))
	groupList := []ArtistInfo{
		{Key: "aespa", Name: "aespa", Agency: "SM Entertainment", Gen: 4},
		{Key: "ive", Name: "IVE", Agency: "Starship Entertainment", Gen: 4},
		{Key: "lesserafim", Name: "LE SSERAFIM", Agency: "Source Music", Gen: 4},
		{Key: "nmixx", Name: "NMIXX", Agency: "JYP Entertainment", Gen: 4},
		{Key: "illit", Name: "ILLIT", Agency: "Belift Lab", Gen: 5},
		{Key: "itzy", Name: "ITZY", Agency: "JYP Entertainment", Gen: 4},
		{Key: "babymonster", Name: "BABYMONSTER", Agency: "YG Entertainment", Gen: 5},
		{Key: "twice", Name: "TWICE", Agency: "JYP Entertainment", Gen: 3},
	}
	idolPairs := [][2]string{
		{"Karina", "aespa"},
		{"Winter", "aespa"},
		{"Wonyoung", "IVE"},
		{"Yujin", "IVE"},
		{"Chaewon", "LE SSERAFIM"},
		{"Haewon", "NMIXX"},
		{"Sullyoon", "NMIXX"},
		{"Wonhee", "ILLIT"},
		{"Yeji", "ITZY"},
		{"Ahyeon", "BABYMONSTER"},
		{"Nayeon", "TWICE"},
	}
	songs := []string{"Echo", "Pulse", "Spark", "Velvet", "Neon", "Orbit", "Bloom", "Horizon", "Mirage", "Nova", "Drift", "Signal"}
	agencies := []string{"SM Entertainment", "JYP Entertainment", "Starship Entertainment", "Source Music", "Belift Lab", "YG Entertainment"}
	themes := []string{"neon", "bubblegum", "gold", "y2k", "acid", "ocean"}

	cat := &StaticCatalog{
		Groups:   make(map[string]ArtistInfo, len(groupList)),
		Stages:   make(map[string]string, len(idolPairs)),
		Solos:    map[string]string{"iu": "IU"},
		Agencies: make(map[string]string, len(agencies)),
		Holdings: map[string]string{"Source Music": "HYBE", "Belift Lab": "HYBE"},
		Logos:    make(map[string]string, len(agencies)),
		Photos:   make(map[string]string, len(idolPairs)),
		Facts:    make(map[string]IdolFacts, len(idolPairs)),
		Pop:      make(map[string]int, len(groupList)),
		Albums:   make(map[string][]AlbumTrack),
		Plays:    make(map[string]PlayInfo),
	}
	for i, g := range groupList {
		cat.Groups[g.Key] = g
		cat.Pop[g.Name] = 90 - i*6
	}
	for i, pair := range idolPairs {
		cat.Stages[Squash(pair[0])] = pair[1]
		cat.Facts[Squash(pair[0])+"|"+Squash(pair[1])] = IdolFacts{
			Born:    fmt.Sprintf("200%d-0%d-1%d", i%5, (i%9)+1, i%9),
			Height:  160 + i,
			MBTI:    "ENFP",
			Country: "KR",
		}
	}
	for _, a := range agencies {
		cat.Agencies[Squash(a)] = a
		cat.Logos[a] = "/static/logos/" + Squash(a) + ".png"
	}

	ballots := make([]Ballot, 0, count)
	for i := range count {
		texts := map[string]string{
			"avatar-cap": fmt.Sprintf("user%03d", i+1),
		}
		images := map[string]string{}
		for _, c := range s.Categories {
			for _, n := range c.Nominations {
				if !n.Enabled {
					continue
				}
				for _, key := range AnswerKeys(n) {
					switch n.AnswerType {
					case AnswerTypeRelease:
						g := groupList[rng.Intn(len(groupList))]
						title := songs[rng.Intn(len(songs))]
						texts[key+"-artist"] = g.Name
						texts[key+"-name"] = title
					case AnswerTypeArtist:
						g := groupList[rng.Intn(len(groupList))]
						texts[key+"-cap"] = g.Name
					case AnswerTypeIdol:
						p := idolPairs[rng.Intn(len(idolPairs))]
						texts[key+"-cap"] = p[0]
						texts[key+"-group"] = p[1]
					case AnswerTypeAgency:
						texts[key+"-cap"] = agencies[rng.Intn(len(agencies))]
					case AnswerTypeText:
						texts[key+"-cap"] = fmt.Sprintf("moment-%d", rng.Intn(6)+1)
					}
					if n.HasNote && rng.Intn(3) == 0 {
						texts[key+"-note"] = "sample note"
					}
				}
			}
		}
		ballots = append(ballots, Ballot{
			ID: fmt.Sprintf("ballot-%04d", i+1),
			State: BallotState{
				Theme: themes[i%len(themes)],
				Texts: texts,
			},
			Images: images,
		})
	}
	return ballots, cat
}
