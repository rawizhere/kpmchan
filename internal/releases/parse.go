package releases

import (
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/PuerkitoBio/goquery"

	"github.com/rawizhere/pabochan/internal/board"
)

var (
	emptyParens = strings.NewReplacer("( )", "", "()", "")
	datePattern = regexp.MustCompile(`(?i)(January|February|March|April|May|June|July|August|September|October|November|December)\s+(\d{1,2}),?\s+(\d{4})`)
	hourPattern = regexp.MustCompile(`(?i)(?:^|[^\d:])(\d{1,2})(?::(\d{2}))?\s*(AM|PM)?\s*(KST|JST|CST|ET|EST|EDT|UTC|GMT)\b`)
	prosePrefix = regexp.MustCompile(`(?i)^,?\s+at\s`)
	titleDash   = regexp.MustCompile(`\s+[–—-]\s+`)
	titleYear   = regexp.MustCompile(`\s*\((?:19|20)\d{2}\)$`)
	kindPattern = regexp.MustCompile(`(?i)\b(album|single|ep|ost|mixtape|lp|digital|pre-release|project|remake|collaboration)\b`)
	quotedAlbum = regexp.MustCompile(`(?i)^(.*\b(?:album|single|ep|ost|mixtape))\s*[“‘\[](.+)[”’\]]$`)
	wholeEvent  = regexp.MustCompile(`(?i)^(?:release details|release date|(?:single|digital|album|online|offline)? ?release)$`)
	bareEvent   = regexp.MustCompile(`(?i)^(?:pre-?release(?: single)?|mv(?: release)?|music video(?: release)?)$`)
	youtubeID   = regexp.MustCompile(`^[\w-]{6,64}$`)
)

var eastern, _ = time.LoadLocation("America/New_York")

var zones = map[string]*time.Location{
	"KST": board.Korea,
	"JST": time.FixedZone("JST", 9*3600),
	"CST": time.FixedZone("CST", 8*3600),
	"UTC": time.UTC,
	"GMT": time.UTC,
	"EST": time.FixedZone("EST", -5*3600),
	"EDT": time.FixedZone("EDT", -4*3600),
	"ET":  eastern,
}

const maxHourGap = 60

type moment struct {
	day time.Time
	at  *time.Time
}

type event struct {
	moment
	name string
	main bool
}

func momentsIn(line string) (found []moment, spans [][]int) {
	for _, span := range datePattern.FindAllStringSubmatchIndex(line, -1) {
		month := line[span[2]:span[3]]
		month = strings.ToUpper(month[:1]) + strings.ToLower(month[1:])
		day, err := time.Parse("January 2 2006", month+" "+line[span[4]:span[5]]+" "+line[span[6]:span[7]])
		if err != nil {
			continue
		}
		found = append(found, moment{day: day})
		spans = append(spans, span[:2])
	}
	for i := range found {
		end := len(line)
		if i+1 < len(spans) {
			end = spans[i+1][0]
		}
		found[i].at = hourOn(found[i].day, line[spans[i][1]:end])
	}
	return found, spans
}

func firstMoment(text string) (moment, bool) {
	found, _ := momentsIn(plain(text))
	if len(found) == 0 {
		return moment{}, false
	}
	return found[0], true
}

func hourOn(day time.Time, tail string) *time.Time {
	m := hourPattern.FindStringSubmatchIndex(tail)
	if m == nil || m[0] > maxHourGap {
		return nil
	}
	group := func(i int) string {
		if m[2*i] < 0 {
			return ""
		}
		return strings.ToUpper(tail[m[2*i]:m[2*i+1]])
	}
	hour, _ := strconv.Atoi(group(1))
	minute, _ := strconv.Atoi(group(2))
	switch half := group(3); {
	case half == "" && group(2) == "", hour > 23, minute > 59, half != "" && hour > 12:
		return nil
	case half == "PM" && hour < 12:
		hour += 12
	case half == "AM" && hour == 12:
		hour = 0
	}
	zone := zones[group(4)]
	if zone == nil {
		return nil
	}
	at := time.Date(day.Year(), day.Month(), day.Day(), hour, minute, 0, 0, zone).UTC()
	return &at
}

type page struct {
	artist, album, track string
	preRelease           string
	date                 *moment
	events               []event
	extras               []event
}

func parse(title, content, excerpt string) []board.Release {
	doc, err := goquery.NewDocumentFromReader(strings.NewReader("<h1>" + title + "</h1><main>" + content + "</main><aside>" + excerpt + "</aside>"))
	if err != nil {
		return nil
	}
	var p page
	p.artist, p.album = splitTitle(plain(doc.Find("h1").First().Text()))
	titleAlbum := p.album
	p.readBlocks(doc)
	p.readTable(doc)
	events := p.collect()
	summary, dated := firstMoment(doc.Find("aside").Text())
	if len(events) == 0 && dated {
		events = []event{{moment: summary, main: true}}
	}
	if p.album == "" {
		p.album = titleAlbum
	}

	var hours map[time.Time]*time.Time
	youtube, spotify := videoLink(doc), spotifyLink(doc)
	kind, album := splitKind(p.album)
	var out []board.Release
	for _, e := range events {
		if e.at == nil && dated && summary.day.Equal(e.day) {
			e.at = summary.at
		}
		if e.at == nil {
			if hours == nil {
				hours = hoursInProse(plain(doc.Find("main").Text()))
			}
			e.at = hours[e.day]
		}
		r := board.Release{Day: e.day, At: e.at, Artist: cleanName(p.artist), YouTube: youtube, Spotify: spotify}
		r.Kind, r.Title, r.Track = e.describe(kind, album, p.track)
		if strings.EqualFold(r.Track, r.Title) || placeholder(r.Track) {
			r.Track = ""
		}
		if r.Artist != "" && r.Title != "" {
			out = append(out, r)
		}
	}
	return out
}

func (e event) describe(kind, album, track string) (string, string, string) {
	switch {
	case e.main || e.name == "" || wholeEvent.MatchString(e.name):
		return kind, album, track
	case bareEvent.MatchString(e.name):
		return e.name, album, ""
	}
	return album, unquote(e.name), ""
}

func (p *page) readBlocks(doc *goquery.Document) {
	doc.Find("main div.gspb_text").Each(func(_ int, s *goquery.Selection) {
		key := strings.ToLower(plain(s.Text()))
		if _, dated := firstMoment(key); dated {
			return
		}
		outer := s.Parent().Parent()
		value := plain(outer.Find("span.gspb_meta_value").First().Text())
		switch key {
		case "artist":
			if value != "" {
				p.artist = value
			}
		case "album":
			if value != "" {
				p.album = value
			}
			for _, e := range dateLines(outer, s) {
				if e.main {
					p.extras = append(p.extras, e)
				}
			}
		case "title track", "title":
			if value != "" {
				p.track = trackName(value)
			}
		case "tracklist":
			// The value looks like: Title – “Song”, Pre-release – “Song” or Pre-release Title – “Song”.
			kind, name, _ := strings.Cut(value, "–")
			kind, name = strings.ToLower(kind), trackName(name)
			if !strings.HasPrefix(kind, "pre-release") {
				p.track = name
				return
			}
			p.preRelease = name
			if strings.Contains(kind, "title") {
				p.track = name
			}
		default:
			if len(value) > 80 || !strings.Contains(key, "release") && !strings.Contains(key, "date") {
				return
			}
			if m, ok := firstMoment(value); ok {
				p.date = &m
			}
			p.extras = append(p.extras, dateLines(outer, s)...)
		}
	})
}

func (p *page) readTable(doc *goquery.Document) {
	doc.Find("main tr").Each(func(_ int, s *goquery.Selection) {
		cells := s.Find("td")
		if cells.Length() < 2 {
			return
		}
		name, value := cellText(cells.Eq(0)), cellText(cells.Eq(1))
		key := strings.ToLower(name)
		switch key {
		case "artist":
			p.artist = value
		case "album":
			p.album = value
		case "title track", "title":
			p.track = trackName(value)
		case "price":
		default:
			if strings.Contains(key, "buy") || strings.Contains(key, "source") || strings.Contains(key, "tracklist") {
				return
			}
			if m, ok := firstMoment(value); ok {
				main := strings.Contains(key, "release date") || strings.Contains(key, "album release") || key == "offline release"
				p.events = append(p.events, event{moment: m, name: name, main: main})
			}
		}
	})
}

func (p *page) collect() []event {
	if len(p.events) > 0 {
		return p.events
	}
	var out []event
	if p.date != nil {
		e := event{moment: *p.date, main: true}
		if p.preRelease != "" {
			e.main, e.name = false, "Pre-release “"+p.preRelease+"”"
		}
		out = append(out, e)
	}
	for _, extra := range p.extras {
		same := slices.IndexFunc(out, func(e event) bool { return e.day.Equal(extra.day) })
		if same < 0 {
			out = append(out, extra)
		} else if out[same].at == nil {
			out[same].at = extra.at
		}
	}
	return out
}

// Labels can appear on the date line, the line before it, or the line after.
func dateLines(outer, key *goquery.Selection) []event {
	var out []event
	outer.Find("div.gspb_text").Each(func(_ int, s *goquery.Selection) {
		if s.Get(0) == key.Get(0) {
			return
		}
		text := s.Clone()
		text.Find("br").ReplaceWithHtml("\n")
		pending, unnamed := "", -1
		name := func(i int, label string) {
			out[i].name, out[i].main = label, strings.Contains(strings.ToLower(label), "album release")
		}
		for line := range strings.SplitSeq(text.Text(), "\n") {
			line = plain(line)
			label := strings.Trim(line, " \t:·-–—")
			found, spans := momentsIn(line)
			if len(found) == 0 {
				if unnamed >= 0 && label != "" {
					name(unnamed, label)
					unnamed = -1
				} else if label != "" {
					pending = label
				}
				continue
			}
			label = strings.Trim(line[:spans[0][0]], " \t:·-–—")
			rest := line[spans[0][1]:]
			for _, sep := range []string{": ", "–"} {
				if _, after, ok := strings.Cut(rest, sep); ok && label == "" {
					label = strings.TrimSpace(after)
				}
			}
			if label == "" {
				label = pending
			}
			pending, unnamed = "", -1
			out = append(out, event{moment: found[0]})
			name(len(out)-1, label)
			if label == "" {
				unnamed = len(out) - 1
			}
		}
	})
	return out
}

func hoursInProse(text string) map[time.Time]*time.Time {
	found, spans := momentsIn(text)
	hours := make(map[time.Time]*time.Time)
	for i, m := range found {
		if m.at != nil && hours[m.day] == nil && prosePrefix.MatchString(text[spans[i][1]:]) {
			hours[m.day] = m.at
		}
	}
	return hours
}

func videoLink(doc *goquery.Document) string {
	src, _ := doc.Find("main iframe[src*='youtube']").Attr("src")
	u, err := url.Parse(src)
	if err != nil {
		return ""
	}
	_, id, _ := strings.Cut(u.Path, "/embed/")
	if id == "videoseries" {
		if list := u.Query().Get("list"); youtubeID.MatchString(list) {
			return "https://www.youtube.com/playlist?list=" + list
		}
		return ""
	}
	if !youtubeID.MatchString(id) {
		return ""
	}
	return "https://www.youtube.com/watch?v=" + id
}

func spotifyLink(doc *goquery.Document) string {
	for _, target := range []struct{ selector, attr string }{{"main a[href*='open.spotify.com']", "href"}, {"main iframe[src*='open.spotify.com']", "src"}} {
		for _, s := range doc.Find(target.selector).EachIter() {
			link, _ := s.Attr(target.attr)
			u, err := url.Parse(strings.TrimSpace(link))
			if err != nil || u.Scheme != "https" || u.Host != "open.spotify.com" {
				continue
			}
			path := strings.TrimPrefix(u.Path, "/embed")
			if strings.Contains(path, "/album/") || strings.Contains(path, "/track/") || strings.Contains(path, "/playlist/") {
				return "https://open.spotify.com" + path
			}
		}
	}
	return ""
}

func plain(s string) string { return strings.Join(strings.Fields(s), " ") }

func cellText(cell *goquery.Selection) string {
	if cell.Find("a").Length() == 0 {
		return plain(emptyParens.Replace(cell.Text()))
	}
	cell = cell.Clone()
	cell.Find("a").Each(func(_ int, a *goquery.Selection) {
		text := strings.ToLower(a.Text())
		if slices.ContainsFunc([]string{"view", "details", "amazon", "shop"}, func(word string) bool { return strings.Contains(text, word) }) {
			a.Remove()
		}
	})
	return plain(emptyParens.Replace(cell.Text()))
}

func trackName(s string) string {
	var names []string
	for _, part := range strings.FieldsFunc(s, func(r rune) bool { return r == '“' || r == '”' }) {
		if part = strings.Trim(part, " \"'[]"); strings.Trim(part, ",/& ") != "" {
			names = append(names, part)
		}
	}
	return strings.Join(names, " / ")
}

func splitTitle(title string) (artist, album string) {
	title = strings.TrimSpace(titleYear.ReplaceAllString(title, ""))
	parts := titleDash.Split(title, 2)
	if len(parts) < 2 {
		return title, ""
	}
	return parts[0], parts[1]
}

func splitKind(album string) (kind, name string) {
	album = unquote(strings.TrimSuffix(strings.TrimSpace(album), "[]"))
	if m := quotedAlbum.FindStringSubmatch(album); m != nil {
		return m[1], strings.TrimSpace(m[2])
	}
	if span := titleDash.FindStringIndex(album); span != nil && kindPattern.MatchString(album[:span[0]]) {
		return album[:span[0]], unquote(album[span[1]:])
	}
	return "", album
}

func unquote(s string) string {
	s = strings.Trim(strings.TrimSpace(s), "{}")
	for _, pair := range [][2]string{{"“", "”"}, {`"`, `"`}, {"'", "'"}, {"[", "]"}} {
		inner, open := strings.CutPrefix(s, pair[0])
		inner, closed := strings.CutSuffix(inner, pair[1])
		if open && closed && !strings.Contains(inner, pair[0]) {
			return strings.TrimSpace(inner)
		}
	}
	return s
}

func placeholder(s string) bool {
	s = strings.ToLower(s)
	return s == "tba" || s == "n/a" || strings.HasPrefix(s, "to be announced")
}

func cleanName(s string) string {
	return strings.TrimSpace(strings.Map(func(r rune) rune {
		switch {
		case r == '’' || r == '‘':
			return '\''
		case unicode.Is(unicode.Cf, r) || unicode.IsControl(r) || unicode.IsSymbol(r):
			return -1
		}
		return r
	}, s))
}
