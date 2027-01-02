package kpopmaxxing

import (
	"cmp"
	"fmt"
	"regexp"
	"slices"
	"sort"
	"strings"
)

type ArtistInfo struct {
	Key    string `json:"key"`
	Name   string `json:"name,omitempty"`
	Agency string `json:"agency,omitempty"`
	Gen    int    `json:"gen,omitempty"`
	Photo  string `json:"photo,omitempty"`
}

type IdolFacts struct {
	Born    string  `json:"born,omitempty"`
	Height  float64 `json:"height,omitempty"`
	MBTI    string  `json:"mbti,omitempty"`
	Country string  `json:"country,omitempty"`
}

type AlbumTrack struct {
	Artist string `json:"artist"`
	Name   string `json:"name"`
	URI    string `json:"uri,omitempty"` // on Spotify
}

type PlayInfo struct {
	Plays  int64  `json:"plays"`
	Source string `json:"source"`
	Date   string `json:"date"`
}

type CatalogLookup interface {
	GroupsIn(text string) []ArtistInfo
	StageGroup(squashedStage string) (groupName string, ok bool)
	SoloCanonical(squashedName string) (name string, ok bool)
	AgencyCanonical(squashedKey string) (name string, ok bool)
	AgencyLogo(name string) string
	AgencyHolding(name string) string
	PhotoFor(name string) string
	IdolPhoto(fullName string) string
	ReleaseCover(artist, name string) string
	IdolFacts(stage, group string) (IdolFacts, bool)
	ArtistPopularity(name string) (int, bool)
	AlbumTracks(songKey string) []AlbumTrack
	SongPlays(songKey string) (PlayInfo, bool)
}

type VoterRef struct {
	Nick  string `json:"nick"`
	Place int    `json:"place"`
}

type NoteRef struct {
	Nick  string `json:"nick"`
	Note  string `json:"note"`
	Image string `json:"img,omitempty"`
}

type RankedEntry struct {
	Key         string     `json:"key,omitempty"`
	Name        string     `json:"name"`
	Artist      string     `json:"artist,omitempty"`
	Stage       string     `json:"stage,omitempty"`
	Group       string     `json:"group,omitempty"`
	Gen         int        `json:"gen,omitempty"`
	Points      int        `json:"points"`
	Votes       int        `json:"votes"`
	Image       string     `json:"img,omitempty"`
	Photo       string     `json:"photo,omitempty"`
	Voters      []VoterRef `json:"voters"`
	Notes       []NoteRef  `json:"notes,omitempty"`
	Credit      []string   `json:"credit,omitempty"`
	Plays       int64      `json:"plays,omitempty"`
	PlaysSource string     `json:"plays_source,omitempty"`
	PlaysDate   string     `json:"plays_date,omitempty"`
	OutfitPick
}

type NominationResult struct {
	Slug         string        `json:"id"`
	Category     string        `json:"category"`
	Title        string        `json:"title"`
	ShortTitle   string        `json:"short_title,omitempty"`
	DetailsGroup string        `json:"details_group,omitempty"`
	Kind         string        `json:"kind"`
	AnswerType   AnswerType    `json:"answer_type"`
	Ranked       bool          `json:"ranked"`
	Slots        int           `json:"slots"`
	Weight       int           `json:"weight,omitempty"`
	Sentiment    Sentiment     `json:"sentiment"`
	Scale        []int         `json:"scale,omitempty"`
	Respondents  int           `json:"respondents"`
	Top          []RankedEntry `json:"top"`
	Picks        []string      `json:"picks,omitempty"`
}

type CatCount struct {
	Title string `json:"title"`
	Count int    `json:"count"`
}

type Share struct {
	Points int        `json:"points"`
	Cats   []CatCount `json:"cats"`
}

type ArtistResult struct {
	Key    string           `json:"-"`
	Name   string           `json:"name"`
	Votes  int              `json:"votes"`
	Points int              `json:"points"`
	People int              `json:"people"`
	Voters []string         `json:"voters"`
	Cats   []CatCount       `json:"cats"`
	Pts    map[string]int   `json:"pts"`
	By     map[string]Share `json:"by"`
	Gen    int              `json:"gen,omitempty"`
	Agency string           `json:"agency,omitempty"`
	Image  string           `json:"img,omitempty"`
}

type IdolResult struct {
	Name    string           `json:"name"`
	Group   string           `json:"group"`
	Gen     int              `json:"gen,omitempty"`
	Votes   int              `json:"votes"`
	Points  int              `json:"points"`
	Image   string           `json:"img,omitempty"`
	Voters  []string         `json:"voters"`
	Cats    []CatCount       `json:"cats"`
	By      map[string]Share `json:"by"`
	Born    string           `json:"born,omitempty"`
	Height  float64          `json:"height,omitempty"`
	MBTI    string           `json:"mbti,omitempty"`
	Country string           `json:"country,omitempty"`
}

type PopEntry struct {
	Name  string `json:"name"`
	Score int    `json:"score"`
}

// OwnPick records a unique answer given by only one participant.
type OwnPick struct {
	NomSlug string `json:"nom_id"`
	Label   string `json:"label"`
}

type PersonResult struct {
	Answers int        `json:"answers"`
	Noms    int        `json:"noms"`
	Own     []OwnPick  `json:"own"`
	Fav     string     `json:"fav,omitempty"`
	FavN    int        `json:"fav_count,omitempty"`
	Image   string     `json:"img,omitempty"`
	Pop     *int       `json:"pop,omitempty"`
	Hi      []PopEntry `json:"hi,omitempty"`
	Lo      []PopEntry `json:"lo,omitempty"`
	// Peer is the voter with the closest taste, also when the pair is too weak for Matches.
	Peer      string `json:"peer,omitempty"`
	PeerScore int    `json:"peer_score,omitempty"`
}

type SumEntry struct {
	Name   string `json:"name"`
	Points int    `json:"points"`
}

type GenerationResult struct {
	Gen     int        `json:"gen"`
	Artists int        `json:"artists"`
	Votes   int        `json:"votes"`
	Points  int        `json:"points"`
	List    []SumEntry `json:"list"`
}

type AgencyResult struct {
	Name    string     `json:"name"`
	Image   string     `json:"img,omitempty"`
	Holding string     `json:"holding,omitempty"`
	Artists int        `json:"artists"`
	Votes   int        `json:"votes"`
	Points  int        `json:"points"`
	List    []SumEntry `json:"list"`
}

type MatchResult struct {
	Pair   [2]string `json:"pair"`
	Shared int       `json:"shared"`
	Same   int       `json:"same"`
	Score  int       `json:"score"`
	Names  []string  `json:"names"`
}

type SongResult struct {
	Key         string     `json:"key"`
	Artist      string     `json:"artist"`
	Name        string     `json:"name"`
	Gen         int        `json:"gen,omitempty"`
	Points      int        `json:"points"`
	Votes       int        `json:"votes"`
	Image       string     `json:"img,omitempty"`
	Voters      []VoterRef `json:"voters"`
	Plays       int64      `json:"plays,omitempty"`
	PlaysSource string     `json:"plays_source,omitempty"`
	PlaysDate   string     `json:"plays_date,omitempty"`
}

type ThemeCount struct {
	Theme string `json:"theme"`
	Count int    `json:"count"`
}

type WrappedResult struct {
	Forms       int                     `json:"forms"`
	MinFill     int                     `json:"min_fill"`
	Themes      []ThemeCount            `json:"themes"`
	Songs       []SongResult            `json:"songs"`
	Artists     []ArtistResult          `json:"artists"`
	Idols       []IdolResult            `json:"idols"`
	People      map[string]PersonResult `json:"people"`
	Nominations []NominationResult      `json:"nominations"`
	Generations []GenerationResult      `json:"generations"`
	Agencies    []AgencyResult          `json:"agencies"`
	Matches     []MatchResult           `json:"matches"`
}

type songAgg struct {
	key    string
	artist string
	name   string
	gen    int
	img    string
	byForm map[string]VoterRef
}

// typedIdolRE reads "Karina (aespa)", typed by hand instead of picked from the list.
var typedIdolRE = regexp.MustCompile(`^(.+?)\s*\((.+)\)$`)

type pickedIdol struct {
	stage string
	group string
}

func voteForSong(row *songAgg, formID, nick string, points int) {
	prev, ok := row.byForm[formID]
	if !ok || points > prev.Place {
		row.byForm[formID] = VoterRef{Nick: nick, Place: points}
	}
}

func ComputeWrapped(s SeasonSchema, ballots []Ballot, cat CatalogLookup, curations CurationConfig) (WrappedResult, error) {
	if err := ValidateSchema(s); err != nil {
		return WrappedResult{}, err
	}
	lang := s.DefaultLang
	if lang == "" {
		lang = "en"
	}
	counted := make([]Ballot, 0, len(ballots))
	named := make(map[string]bool)
	for _, b := range ballots {
		if !IsCounted(s, b) {
			continue
		}
		b.nick = Author(b.State)
		for i := 2; named[strings.ToLower(b.nick)]; i++ { // the results know voters by name, and two voters may have the same one
			b.nick = fmt.Sprintf("%s (%d)", Author(b.State), i)
		}
		named[strings.ToLower(b.nick)] = true
		counted = append(counted, b)
	}

	themeCounts := newTally[string]()
	for _, b := range counted {
		themeCounts.add(cmp.Or(strings.TrimSpace(b.State.Theme), "neon"))
	}
	themes := make([]ThemeCount, 0, len(themeCounts.n))
	for _, k := range themeCounts.ranked() {
		themes = append(themes, ThemeCount{Theme: k, Count: themeCounts.n[k]})
	}

	nomMeta := make(map[string]Nomination)
	noms := make([]NominationResult, 0)
	var allAnswers []Answer
	songs := make(map[string]*songAgg)
	spell := make(map[string]tally[string])
	songSpell := make(map[string]tally[[2]string])
	picked := make(map[string]pickedIdol)

	for _, c := range s.Categories {
		catName := c.Name.Resolve(lang)
		for _, n := range c.Nominations {
			if !n.Enabled {
				continue
			}
			nomMeta[n.Slug] = n
			keys := AnswerKeys(n)
			sent := n.Sentiment
			if sent == "" {
				sent = SentimentPositive
			}
			head := NominationResult{
				Slug:         n.Slug,
				Category:     catName,
				Title:        n.Title.Resolve(lang),
				ShortTitle:   n.ShortTitle.Resolve(lang),
				DetailsGroup: n.DetailsGroup,
				AnswerType:   n.AnswerType,
				Sentiment:    sent,
			}
			if n.AnswerType == AnswerTypeText {
				head.Kind = "free"
				top := make([]RankedEntry, 0)
				for _, b := range counted {
					for _, k := range keys {
						ans := strings.TrimSpace(b.State.Texts[k+"-cap"])
						pic := b.Images[k+"-img"]
						if ans == "" && pic == "" {
							continue
						}
						label := ans
						if label == "" {
							label = "photo"
						}
						entry := RankedEntry{
							Name:   label,
							Image:  pic,
							Voters: []VoterRef{{Nick: b.nick, Place: 1}},
						}
						if n.ScoreRole == ScoreRoleFeaturedOut {
							entry.OutfitPick = curations.Outfits[ans]
						}
						top = append(top, entry)
					}
				}
				head.Respondents = len(top)
				head.Top = top
				if n.ScoreRole == ScoreRoleTimeline && len(curations.Events) > 0 {
					head.Picks = append([]string(nil), curations.Events...)
				}
				noms = append(noms, head)
				continue
			}

			given := make([]Answer, 0)
			for _, b := range counted {
				seen := make(map[string]bool)
				for place, k := range keys {
					var ansKey, artist, name, who string
					if n.AnswerType == AnswerTypeRelease {
						rawArtist := strings.TrimSpace(b.State.Texts[k+"-artist"])
						rawName := strings.TrimSpace(b.State.Texts[k+"-name"])
						if rawName == "" {
							continue
						}
						ansKey, artist, name = SplitSong(rawArtist, rawName, cat)
						who = artist
					} else {
						rawAns := strings.TrimSpace(b.State.Texts[k+"-cap"])
						if rawAns == "" {
							continue
						}
						group := ""
						if n.AnswerType == AnswerTypeIdol {
							group = strings.TrimSpace(b.State.Texts[k+"-group"])
							if m := typedIdolRE.FindStringSubmatch(rawAns); m != nil && group == "" {
								rawAns, group = m[1], m[2]
							}
						}
						if group == "" && n.AnswerType == AnswerTypeIdol && cat != nil {
							if gName, ok := cat.StageGroup(Squash(rawAns)); ok {
								group = gName
							} else if solo, ok := cat.SoloCanonical(Squash(rawAns)); ok {
								rawAns = solo
								picked[rawAns] = pickedIdol{stage: rawAns, group: ""}
							}
						}
						if n.AnswerType == AnswerTypeAgency && cat != nil {
							for _, v := range AgencyVariants(Squash(rawAns)) {
								if canon, ok := cat.AgencyCanonical(v); ok {
									rawAns = canon
									break
								}
							}
						}
						who = rawAns
						if group != "" {
							who = group
							full := fmt.Sprintf("%s (%s)", rawAns, group)
							picked[full] = pickedIdol{stage: rawAns, group: group}
							rawAns = full
						}
						name = rawAns
						ansKey = Squash(rawAns)
						if ansKey == "" {
							ansKey = rawAns
						}
					}
					if seen[ansKey] {
						continue
					}
					seen[ansKey] = true
					pic := b.Images[k+"-img"]
					if pic != "" && n.AnswerType == AnswerTypeAgency && b.State.Slots[k+"-img"].Auto {
						pic = ""
					}
					note := ""
					if n.HasNote {
						note = strings.TrimSpace(b.State.Texts[k+"-note"])
					}
					var artists []ArtistInfo
					if n.AnswerType != AnswerTypeAgency && sent != SentimentNegative {
						if cat != nil {
							artists = cat.GroupsIn(who)
						}
						if len(artists) == 0 && (n.AnswerType == AnswerTypeRelease || n.AnswerType == AnswerTypeArtist) {
							if sq := Squash(who); sq != "" {
								artists = []ArtistInfo{{Key: sq}}
							}
						}
					}
					given = append(given, Answer{
						NomSlug: n.Slug,
						FormID:  b.ID,
						Nick:    b.nick,
						Place:   place + 1,
						Points:  PlacePoints(place, len(keys)),
						Key:     ansKey,
						Artist:  artist,
						Name:    name,
						Who:     who,
						Image:   pic,
						Note:    note,
						Artists: artists,
					})
				}
			}

			for _, a := range given {
				if n.AnswerType == AnswerTypeRelease {
					count(songSpell, a.Key, [2]string{a.Artist, a.Name})
					if n.ScoreRole == ScoreRoleAlbumChart && cat != nil {
						for _, tr := range cat.AlbumTracks(a.Key) {
							tk, ta, tn := SplitSong(tr.Artist, tr.Name, cat)
							count(songSpell, tk, [2]string{ta, tn})
						}
					}
				} else {
					count(spell, a.Key, a.Name)
				}
			}

			byKey := make(map[string][]Answer)
			for _, a := range given {
				byKey[a.Key] = append(byKey[a.Key], a)
			}
			keyOrder := make([]string, 0, len(byKey))
			ptsByKey := make(map[string]int, len(byKey))
			for k, same := range byKey {
				keyOrder = append(keyOrder, k)
				sum := 0
				for _, a := range same {
					sum += a.Points
				}
				ptsByKey[k] = sum
			}
			shown := make(map[string][2]string, len(byKey))
			for k := range byKey {
				if n.AnswerType == AnswerTypeRelease {
					shown[k] = songSpell[k].best()
				} else {
					shown[k] = [2]string{"", spell[k].best()}
				}
			}
			sort.Slice(keyOrder, func(i, j int) bool {
				ki, kj := keyOrder[i], keyOrder[j]
				if ptsByKey[ki] != ptsByKey[kj] {
					return ptsByKey[ki] > ptsByKey[kj]
				}
				if len(byKey[ki]) != len(byKey[kj]) {
					return len(byKey[ki]) > len(byKey[kj])
				}
				pi, pj := sortedPlaces(byKey[ki]), sortedPlaces(byKey[kj])
				for idx := 0; idx < len(pi) && idx < len(pj); idx++ {
					if pi[idx] != pj[idx] {
						return pi[idx] < pj[idx]
					}
				}
				if a, b := shown[ki], shown[kj]; a != b {
					return slices.Compare(a[:], b[:]) < 0
				}
				return ki < kj
			})

			respondents := make(map[string]bool)
			top := make([]RankedEntry, 0, len(keyOrder))
			for _, k := range keyOrder {
				same := byKey[k]
				entry := RankedEntry{
					Key:    k,
					Points: ptsByKey[k],
					Votes:  len(same),
				}
				entry.Artist, entry.Name = shown[k][0], shown[k][1]
				if n.AnswerType != AnswerTypeAgency && cat != nil {
					target := entry.Name
					if n.AnswerType == AnswerTypeRelease {
						target = entry.Artist
					}
					if gs := cat.GroupsIn(target); len(gs) > 0 {
						entry.Gen = gs[0].Gen
					}
				}
				for _, a := range same {
					respondents[a.FormID] = true
					if entry.Image == "" && a.Image != "" {
						entry.Image = a.Image
					}
				}
				if entry.Image == "" && cat != nil {
					switch n.AnswerType {
					case AnswerTypeRelease:
						entry.Image = cat.ReleaseCover(entry.Artist, entry.Name)
					case AnswerTypeAgency:
						entry.Image = cat.AgencyLogo(entry.Name)
					default:
						entry.Image = cat.PhotoFor(entry.Name)
					}
				}
				voters := make([]VoterRef, len(same))
				creditSet := make(map[string]bool)
				var notes []NoteRef
				for i, a := range same {
					voters[i] = VoterRef{Nick: a.Nick, Place: a.Place}
					for _, g := range a.Artists {
						creditSet[g.Key] = true
					}
					if a.Note != "" {
						notes = append(notes, NoteRef{Nick: a.Nick, Note: a.Note, Image: a.Image})
					}
				}
				sort.Slice(voters, func(i, j int) bool {
					if voters[i].Place != voters[j].Place {
						return voters[i].Place < voters[j].Place
					}
					return NormalizeText(voters[i].Nick) < NormalizeText(voters[j].Nick)
				})
				entry.Voters = voters
				if len(notes) > 0 {
					entry.Notes = notes
				}
				if len(creditSet) > 0 {
					credit := make([]string, 0, len(creditSet))
					for ck := range creditSet {
						credit = append(credit, ck)
					}
					sort.Strings(credit)
					entry.Credit = credit
				}
				if n.AnswerType != AnswerTypeRelease {
					if p, ok := picked[entry.Name]; ok {
						entry.Stage = p.stage
						entry.Group = p.group
						if cat != nil {
							entry.Photo = cat.IdolPhoto(entry.Name)
						}
					}
				}
				if n.IsChart && n.ScoreRole != ScoreRoleAlbumChart && cat != nil {
					if info, ok := cat.SongPlays(k); ok {
						entry.Plays = info.Plays
						entry.PlaysSource = info.Source
						entry.PlaysDate = info.Date
					}
				}
				top = append(top, entry)
			}

			if n.ScoreRole == ScoreRoleTrackChart || n.ScoreRole == ScoreRoleTitleChart {
				for _, a := range given {
					row := songs[a.Key]
					if row == nil {
						row = &songAgg{key: a.Key, byForm: make(map[string]VoterRef)}
						songs[a.Key] = row
					}
					voteForSong(row, a.FormID, a.Nick, a.Points)
				}
				for _, entry := range top {
					row := songs[entry.Key]
					if row == nil {
						continue
					}
					row.artist = entry.Artist
					row.name = entry.Name
					if entry.Gen > 0 {
						row.gen = entry.Gen
					}
					if row.img == "" {
						row.img = entry.Image
					}
				}
			}
			if n.ScoreRole == ScoreRoleAlbumChart && cat != nil {
				topByKey := make(map[string]RankedEntry, len(top))
				for _, entry := range top {
					topByKey[entry.Key] = entry
				}
				for _, a := range given {
					for _, tr := range cat.AlbumTracks(a.Key) {
						tk, ta, tn := SplitSong(tr.Artist, tr.Name, cat)
						row := songs[tk]
						if row == nil {
							gen := 0
							if gs := cat.GroupsIn(ta); len(gs) > 0 {
								gen = gs[0].Gen
							}
							row = &songAgg{key: tk, artist: ta, name: tn, gen: gen, byForm: make(map[string]VoterRef)}
							songs[tk] = row
						}
						voteForSong(row, a.FormID, a.Nick, a.Points/2)
						if row.img == "" {
							row.img = topByKey[a.Key].Image
						}
					}
				}
			}

			allAnswers = append(allAnswers, given...)
			head.Kind = string(n.LayoutKind)
			head.Ranked = n.SlotsCount > 1
			head.Slots = max(n.SlotsCount, 1)
			head.Weight = n.Weight
			head.Respondents = len(respondents)
			head.Top = top
			if n.SlotsCount > 1 {
				scale := make([]int, n.SlotsCount)
				for i := range n.SlotsCount {
					scale[i] = PlacePoints(i, n.SlotsCount)
				}
				head.Scale = scale
			}
			noms = append(noms, head)
		}
	}

	songLimit := s.Music.TopLimit
	if songLimit <= 0 {
		songLimit = 100
	}
	rankedSongs := rankSongs(songs, cat)
	if len(rankedSongs) > songLimit {
		rankedSongs = rankedSongs[:songLimit]
	}

	artists := rankArtists(allAnswers, nomMeta, lang)
	idols := rankIdols(noms, nomMeta, cat)
	people := countPeople(noms)
	addFavourites(people, allAnswers, artists)
	addAvatars(people, counted)
	addPopularity(people, artists, cat)
	matches := matchPeople(people, allAnswers, nomMeta, artists)
	gens, agencies := summarizeArtists(artists, cat)

	return WrappedResult{
		Forms:       len(counted),
		MinFill:     s.MinFill,
		Themes:      themes,
		Songs:       rankedSongs,
		Artists:     artists,
		Idols:       idols,
		People:      people,
		Nominations: noms,
		Generations: gens,
		Agencies:    agencies,
		Matches:     matches,
	}, nil
}

func rankSongs(entries map[string]*songAgg, cat CatalogLookup) []SongResult {
	versions := make(map[string][]*songAgg)
	for _, e := range entries {
		base := CanonicalOriginal(e.key, e.name)
		versions[base] = append(versions[base], e)
	}
	rows := make([]SongResult, 0, len(versions))
	for baseKey, same := range versions {
		sort.Slice(same, func(i, j int) bool {
			ai, aj := same[i], same[j]
			if (ai.key != baseKey) != (aj.key != baseKey) {
				return ai.key == baseKey
			}
			si, sj := sumVotePts(ai.byForm), sumVotePts(aj.byForm)
			if si != sj {
				return si > sj
			}
			if len(ai.byForm) != len(aj.byForm) {
				return len(ai.byForm) > len(aj.byForm)
			}
			return ai.key < aj.key
		})
		best := make(map[string]VoterRef)
		img := ""
		for _, e := range same {
			if img == "" && e.img != "" {
				img = e.img
			}
			for fid, v := range e.byForm {
				if prev, ok := best[fid]; !ok || v.Place > prev.Place {
					best[fid] = v
				}
			}
		}
		voters := make([]VoterRef, 0, len(best))
		totalPts := 0
		for _, v := range best {
			voters = append(voters, v)
			totalPts += v.Place
		}
		sort.Slice(voters, func(i, j int) bool {
			if voters[i].Place != voters[j].Place {
				return voters[i].Place > voters[j].Place
			}
			return NormalizeText(voters[i].Nick) < NormalizeText(voters[j].Nick)
		})
		lead := same[0]
		row := SongResult{
			Key:    lead.key,
			Artist: lead.artist,
			Name:   lead.name,
			Gen:    lead.gen,
			Points: totalPts,
			Votes:  len(voters),
			Image:  img,
			Voters: voters,
		}
		if cat != nil {
			if info, ok := cat.SongPlays(lead.key); ok {
				row.Plays = info.Plays
				row.PlaysSource = info.Source
				row.PlaysDate = info.Date
			}
		}
		rows = append(rows, row)
	}
	sort.Slice(rows, func(i, j int) bool {
		if rows[i].Points != rows[j].Points {
			return rows[i].Points > rows[j].Points
		}
		if rows[i].Votes != rows[j].Votes {
			return rows[i].Votes > rows[j].Votes
		}
		ai, aj := NormalizeText(rows[i].Artist), NormalizeText(rows[j].Artist)
		if ai != aj {
			return ai < aj
		}
		ni, nj := NormalizeText(rows[i].Name), NormalizeText(rows[j].Name)
		if ni != nj {
			return ni < nj
		}
		return rows[i].Key < rows[j].Key
	})
	return rows
}

func sumVotePts(m map[string]VoterRef) int {
	total := 0
	for _, v := range m {
		total += v.Place
	}
	return total
}

type artistAgg struct {
	info   ArtistInfo
	votes  int
	points int
	voters map[string]bool
	cats   tally[string]
	pts    map[string]int
	byPts  map[string]int
	byCats map[string]tally[string]
	img    string
	spell  tally[string]
}

func rankArtists(answers []Answer, nomMeta map[string]Nomination, lang string) []ArtistResult {
	found := make(map[string]*artistAgg)
	var keys []string
	for _, a := range answers {
		nom := nomMeta[a.NomSlug]
		title := nom.Title.Resolve(lang)
		worth := RoundToEvenInt(float64(a.Points*nom.Weight) / 100.0)
		for _, g := range a.Artists {
			x := found[g.Key]
			if x == nil {
				x = &artistAgg{
					info:   g,
					voters: make(map[string]bool),
					cats:   newTally[string](),
					pts:    make(map[string]int),
					byPts:  make(map[string]int),
					byCats: make(map[string]tally[string]),
					spell:  newTally[string](),
				}
				found[g.Key] = x
				keys = append(keys, g.Key)
			}
			x.votes++
			x.points += worth
			x.voters[a.Nick] = true
			x.cats.add(title)
			x.pts[title] += worth
			x.byPts[a.Nick] += worth
			count(x.byCats, a.Nick, title)
			if g.Name == "" {
				x.spell.add(a.Who)
			}
			if a.Image != "" && nom.AnswerType == AnswerTypeArtist && x.img == "" {
				x.img = a.Image
			}
		}
	}
	// Equal artists keep the order in which the answers named them.
	sort.SliceStable(keys, func(i, j int) bool {
		xi, xj := found[keys[i]], found[keys[j]]
		singleI, singleJ := len(xi.voters) < 2, len(xj.voters) < 2
		if singleI != singleJ {
			return !singleI
		}
		if xi.points != xj.points {
			return xi.points > xj.points
		}
		return xi.votes > xj.votes
	})
	out := make([]ArtistResult, 0, len(keys))
	for _, k := range keys {
		x := found[k]
		name := x.info.Name
		if name == "" {
			name = x.spell.best()
		}
		img := x.img
		if x.info.Photo != "" {
			img = x.info.Photo
		}
		voters := sortedNicks(x.voters)
		out = append(out, ArtistResult{
			Key:    k,
			Name:   name,
			Votes:  x.votes,
			Points: x.points,
			People: len(voters),
			Voters: voters,
			Cats:   titleCounts(x.cats),
			Pts:    x.pts,
			By:     buildShares(x.byPts, x.byCats),
			Gen:    x.info.Gen,
			Agency: x.info.Agency,
			Image:  img,
		})
	}
	return out
}

type idolAgg struct {
	name   string
	group  string
	gen    int
	votes  int
	points int
	img    string
	voters map[string]bool
	cats   []CatCount
	byPts  map[string]int
	byCats map[string]tally[string]
}

func rankIdols(noms []NominationResult, nomMeta map[string]Nomination, cat CatalogLookup) []IdolResult {
	found := make(map[string]*idolAgg)
	var list []*idolAgg
	for _, nm := range noms {
		meta := nomMeta[nm.Slug]
		if meta.AnswerType != AnswerTypeIdol {
			continue
		}
		for _, t := range nm.Top {
			if t.Stage == "" && t.Group == "" {
				continue
			}
			x := found[t.Name]
			if x == nil {
				x = &idolAgg{
					name:   t.Stage,
					group:  t.Group,
					gen:    t.Gen,
					voters: make(map[string]bool),
					byPts:  make(map[string]int),
					byCats: make(map[string]tally[string]),
				}
				found[t.Name] = x
				list = append(list, x)
			}
			x.votes += t.Votes
			if x.img == "" && t.Image != "" {
				x.img = t.Image
			}
			x.cats = append(x.cats, CatCount{Title: nm.Title, Count: t.Votes})
			for _, v := range t.Voters {
				x.voters[v.Nick] = true
				worth := RoundToEvenInt(float64(PlacePoints(v.Place-1, nm.Slots)*meta.Weight) / 100.0)
				x.points += worth
				x.byPts[v.Nick] += worth
				count(x.byCats, v.Nick, nm.Title)
			}
		}
	}
	sort.SliceStable(list, func(i, j int) bool {
		xi, xj := list[i], list[j]
		singleI, singleJ := len(xi.voters) < 2, len(xj.voters) < 2
		if singleI != singleJ {
			return !singleI
		}
		if xi.points != xj.points {
			return xi.points > xj.points
		}
		if xi.votes != xj.votes {
			return xi.votes > xj.votes
		}
		return len(xi.cats) > len(xj.cats)
	})
	out := make([]IdolResult, 0, len(list))
	for _, x := range list {
		var facts IdolFacts
		if cat != nil {
			facts, _ = cat.IdolFacts(x.name, x.group)
		}
		out = append(out, IdolResult{
			Name:    x.name,
			Group:   x.group,
			Gen:     x.gen,
			Votes:   x.votes,
			Points:  x.points,
			Image:   x.img,
			Voters:  sortedNicks(x.voters),
			Cats:    x.cats,
			By:      buildShares(x.byPts, x.byCats),
			Born:    facts.Born,
			Height:  facts.Height,
			MBTI:    facts.MBTI,
			Country: facts.Country,
		})
	}
	return out
}

func countPeople(noms []NominationResult) map[string]PersonResult {
	type pAgg struct {
		answers int
		own     []OwnPick
		noms    map[string]bool
	}
	agg := make(map[string]*pAgg)
	for _, nm := range noms {
		for _, t := range nm.Top {
			label := t.Name
			if t.Artist != "" {
				label = t.Artist + " - " + t.Name
			}
			for _, v := range t.Voters {
				p := agg[v.Nick]
				if p == nil {
					p = &pAgg{noms: make(map[string]bool)}
					agg[v.Nick] = p
				}
				p.noms[nm.Slug] = true
				if nm.Kind == "free" {
					continue
				}
				p.answers++
				if len(t.Voters) == 1 {
					p.own = append(p.own, OwnPick{NomSlug: nm.Slug, Label: label})
				}
			}
		}
	}
	out := make(map[string]PersonResult, len(agg))
	for nick, p := range agg {
		out[nick] = PersonResult{
			Answers: p.answers,
			Noms:    len(p.noms),
			Own:     p.own,
		}
	}
	return out
}

func addFavourites(people map[string]PersonResult, answers []Answer, artists []ArtistResult) {
	nameOf := make(map[string]string, len(artists))
	for _, a := range artists {
		nameOf[a.Key] = a.Name
	}
	counts := make(map[string]tally[string])
	for _, a := range answers {
		for _, g := range a.Artists {
			count(counts, a.Nick, g.Key)
		}
	}
	for nick, m := range counts {
		p, ok := people[nick]
		if !ok {
			continue
		}
		fav := m.best()
		p.Fav, p.FavN = nameOf[fav], m.n[fav]
		people[nick] = p
	}
}

func addAvatars(people map[string]PersonResult, ballots []Ballot) {
	for _, b := range ballots {
		pic := b.Images["avatar-img"]
		if pic == "" {
			continue
		}
		if p, ok := people[b.nick]; ok {
			p.Image = pic
			people[b.nick] = p
		}
	}
}

func addPopularity(people map[string]PersonResult, artists []ArtistResult, cat CatalogLookup) {
	if cat == nil {
		return
	}
	popByArtist := make(map[string]int)
	named := make(map[string]map[string]int)
	for _, a := range artists {
		score, ok := cat.ArtistPopularity(a.Name)
		if !ok {
			continue
		}
		popByArtist[a.Name] = score
		for nick, sh := range a.By {
			cnt := 0
			for _, cc := range sh.Cats {
				cnt += cc.Count
			}
			if cnt == 0 {
				continue
			}
			m := named[nick]
			if m == nil {
				m = make(map[string]int)
				named[nick] = m
			}
			m[a.Name] = cnt
		}
	}
	for nick, m := range named {
		p, ok := people[nick]
		if !ok {
			continue
		}
		total, weighted := 0, 0
		keys := make([]string, 0, len(m))
		for name, cnt := range m {
			total += cnt
			weighted += popByArtist[name] * cnt
			keys = append(keys, name)
		}
		if total < 10 {
			continue
		}
		avg := RoundToEvenInt(float64(weighted) / float64(total))
		p.Pop = &avg
		sort.Slice(keys, func(i, j int) bool {
			pi, pj := popByArtist[keys[i]], popByArtist[keys[j]]
			if pi != pj {
				return pi > pj
			}
			return keys[i] < keys[j]
		})
		hiLen := min(3, len(keys))
		for i := range hiLen {
			p.Hi = append(p.Hi, PopEntry{Name: keys[i], Score: popByArtist[keys[i]]})
		}
		loLen := min(3, len(keys))
		for i := range loLen {
			k := keys[len(keys)-1-i]
			p.Lo = append(p.Lo, PopEntry{Name: k, Score: popByArtist[k]})
		}
		people[nick] = p
	}
}

// matchPeople ranks the pairs of voters by taste and tells each voter the closest one.
func matchPeople(people map[string]PersonResult, answers []Answer, nomMeta map[string]Nomination, artists []ArtistResult) []MatchResult {
	liked := make(map[string]map[string]bool)
	taste := make(map[string]map[string]bool)
	for _, a := range answers {
		if nomMeta[a.NomSlug].Sentiment == SentimentNegative {
			continue
		}
		tm := taste[a.Nick]
		if tm == nil {
			tm = make(map[string]bool)
			taste[a.Nick] = tm
		}
		tm[a.NomSlug+"\x00"+a.Key] = true
		lm := liked[a.Nick]
		if lm == nil {
			lm = make(map[string]bool)
			liked[a.Nick] = lm
		}
		for _, g := range a.Artists {
			lm[g.Key] = true
		}
	}
	nicks := make([]string, 0, len(liked))
	for nick := range liked {
		nicks = append(nicks, nick)
	}
	sort.Slice(nicks, func(i, j int) bool {
		return NormalizeText(nicks[i]) < NormalizeText(nicks[j])
	})

	artistIdx := make(map[string]int, len(artists))
	artistName := make([]string, len(artists))
	for i, a := range artists {
		artistIdx[a.Key] = i
		artistName[i] = a.Name
	}
	nextArt := len(artists)
	tasteIdx := make(map[string]int)

	n := len(nicks)
	likedSets := make([][]int, n)
	tasteSets := make([][]int, n)
	for i, nick := range nicks {
		ls := make([]int, 0, len(liked[nick]))
		for k := range liked[nick] {
			id, ok := artistIdx[k]
			if !ok {
				id = nextArt
				nextArt++
				artistIdx[k] = id
				artistName = append(artistName, k)
			}
			ls = append(ls, id)
		}
		sort.Ints(ls)
		likedSets[i] = ls

		ts := make([]int, 0, len(taste[nick]))
		for k := range taste[nick] {
			id, ok := tasteIdx[k]
			if !ok {
				id = len(tasteIdx)
				tasteIdx[k] = id
			}
			ts = append(ts, id)
		}
		sort.Ints(ts)
		tasteSets[i] = ts
	}

	normNick := make(map[string]string, len(nicks))
	for _, nick := range nicks {
		normNick[nick] = NormalizeText(nick)
	}
	var sharedBuf []int
	matches := make([]MatchResult, 0)
	bestFor := make([]MatchResult, n)
	hasBest := make([]bool, n)
	inLeaderboard := make([]bool, n)
	betterMatch := func(a, b MatchResult) bool {
		if a.Score != b.Score {
			return a.Score > b.Score
		}
		if a.Shared != b.Shared {
			return a.Shared > b.Shared
		}
		if normNick[a.Pair[0]] != normNick[b.Pair[0]] {
			return normNick[a.Pair[0]] < normNick[b.Pair[0]]
		}
		return normNick[a.Pair[1]] < normNick[b.Pair[1]]
	}
	for i := range n {
		li, ti := likedSets[i], tasteSets[i]
		if len(li) == 0 {
			continue
		}
		for j := i + 1; j < n; j++ {
			lj, tj := likedSets[j], tasteSets[j]
			if len(lj) == 0 {
				continue
			}
			sharedBuf = sharedBuf[:0]
			shared := intersectSorted(li, lj, &sharedBuf)
			if shared == 0 {
				continue
			}
			same := countIntersectSorted(ti, tj)
			inter := shared + same
			union := len(li) + len(lj) - shared + len(ti) + len(tj) - same
			names := make([]string, len(sharedBuf))
			for k, aid := range sharedBuf {
				names[k] = artistName[aid]
			}
			m := MatchResult{
				Pair:   [2]string{nicks[i], nicks[j]},
				Shared: shared,
				Same:   same,
				Score:  RoundToEvenInt(100 * float64(inter) / float64(union)),
				Names:  names,
			}
			if !hasBest[i] || betterMatch(m, bestFor[i]) {
				bestFor[i] = m
				hasBest[i] = true
			}
			if !hasBest[j] || betterMatch(m, bestFor[j]) {
				bestFor[j] = m
				hasBest[j] = true
			}
			if len(li) >= 3 && len(lj) >= 3 && shared >= 3 {
				matches = append(matches, m)
				inLeaderboard[i] = true
				inLeaderboard[j] = true
			}
		}
	}
	for i, nick := range nicks {
		if p, ok := people[nick]; ok && hasBest[i] {
			pair := bestFor[i].Pair
			p.Peer, p.PeerScore = pair[0], bestFor[i].Score
			if p.Peer == nick {
				p.Peer = pair[1]
			}
			people[nick] = p
		}
	}
	seenPair := make(map[[2]string]bool, len(matches))
	for _, m := range matches {
		seenPair[m.Pair] = true
	}
	for i := range n {
		if inLeaderboard[i] || !hasBest[i] {
			continue
		}
		if seenPair[bestFor[i].Pair] {
			continue
		}
		seenPair[bestFor[i].Pair] = true
		matches = append(matches, bestFor[i])
	}
	sort.Slice(matches, func(i, j int) bool {
		return betterMatch(matches[i], matches[j])
	})
	return matches
}

func intersectSorted(a, b []int, dst *[]int) int {
	i, j, n := 0, 0, 0
	for i < len(a) && j < len(b) {
		switch {
		case a[i] < b[j]:
			i++
		case a[i] > b[j]:
			j++
		default:
			*dst = append(*dst, a[i])
			n++
			i++
			j++
		}
	}
	return n
}

func countIntersectSorted(a, b []int) int {
	i, j, n := 0, 0, 0
	for i < len(a) && j < len(b) {
		switch {
		case a[i] < b[j]:
			i++
		case a[i] > b[j]:
			j++
		default:
			n++
			i++
			j++
		}
	}
	return n
}

func summarizeArtists(artists []ArtistResult, cat CatalogLookup) ([]GenerationResult, []AgencyResult) {
	byGen := make(map[int][]ArtistResult)
	byAgency := make(map[string][]ArtistResult)
	var agencyOrder []string
	for _, a := range artists {
		if a.Gen > 0 {
			byGen[a.Gen] = append(byGen[a.Gen], a)
		}
		if a.Agency != "" {
			if byAgency[a.Agency] == nil {
				agencyOrder = append(agencyOrder, a.Agency)
			}
			byAgency[a.Agency] = append(byAgency[a.Agency], a)
		}
	}
	gens := make([]GenerationResult, 0, len(byGen))
	for g, xs := range byGen {
		votes, pts := 0, 0
		list := make([]SumEntry, len(xs))
		for i, a := range xs {
			votes += a.Votes
			pts += a.Points
			list[i] = SumEntry{Name: a.Name, Points: a.Points}
		}
		gens = append(gens, GenerationResult{Gen: g, Artists: len(xs), Votes: votes, Points: pts, List: list})
	}
	sort.Slice(gens, func(i, j int) bool { return gens[i].Gen > gens[j].Gen })

	agencies := make([]AgencyResult, 0, len(byAgency))
	for _, name := range agencyOrder {
		xs := byAgency[name]
		votes, pts := 0, 0
		list := make([]SumEntry, len(xs))
		for i, a := range xs {
			votes += a.Votes
			pts += a.Points
			list[i] = SumEntry{Name: a.Name, Points: a.Points}
		}
		img, holding := "", ""
		if cat != nil {
			img = cat.AgencyLogo(name)
			holding = cat.AgencyHolding(name)
		}
		agencies = append(agencies, AgencyResult{Name: name, Image: img, Holding: holding, Artists: len(xs), Votes: votes, Points: pts, List: list})
	}
	sort.SliceStable(agencies, func(i, j int) bool { return agencies[i].Points > agencies[j].Points })
	return gens, agencies
}

func sortedPlaces(same []Answer) []int {
	places := make([]int, len(same))
	for i, a := range same {
		places[i] = a.Place
	}
	sort.Ints(places)
	return places
}

func sortedNicks(m map[string]bool) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Slice(out, func(i, j int) bool { return NormalizeText(out[i]) < NormalizeText(out[j]) })
	return out
}

func buildShares(byPts map[string]int, byCats map[string]tally[string]) map[string]Share {
	out := make(map[string]Share, len(byPts))
	for nick, pts := range byPts {
		out[nick] = Share{Points: pts, Cats: titleCounts(byCats[nick])}
	}
	return out
}

// tally counts values and remembers which came first, so ties do not depend on map order.
type tally[K comparable] struct {
	n     map[K]int
	first *[]K
}

func newTally[K comparable]() tally[K] {
	return tally[K]{n: make(map[K]int), first: new([]K)}
}

func (t tally[K]) add(k K) {
	if t.n[k] == 0 {
		*t.first = append(*t.first, k)
	}
	t.n[k]++
}

// ranked lists the most frequent values first. Equal ones keep their first appearance.
func (t tally[K]) ranked() []K {
	if t.first == nil {
		return nil
	}
	out := slices.Clone(*t.first)
	slices.SortStableFunc(out, func(a, b K) int { return t.n[b] - t.n[a] })
	return out
}

func (t tally[K]) best() K {
	var best K
	if r := t.ranked(); len(r) > 0 {
		best = r[0]
	}
	return best
}

func count[K comparable](by map[string]tally[K], key string, val K) {
	if _, ok := by[key]; !ok {
		by[key] = newTally[K]()
	}
	by[key].add(val)
}

func titleCounts(t tally[string]) []CatCount {
	ranked := t.ranked()
	out := make([]CatCount, len(ranked))
	for i, k := range ranked {
		out[i] = CatCount{Title: k, Count: t.n[k]}
	}
	return out
}
