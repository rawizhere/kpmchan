// Package markup parses post bodies into a tree that the site and Telegram render differently.
package markup

import (
	"crypto/rand"
	"math/big"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

type Kind int

const (
	Text Kind = iota
	Break
	Quote
	Bold
	Italic
	Strike
	Spoiler
	Code
	CodeBlock
	URL
	Ref
	Roll
	Flip
)

// Node is one element. Leaves use Text, Ref uses ID, Roll and Flip use ID as the index of their result.
type Node struct {
	Kind     Kind
	Text     string
	ID       int64
	Children []Node
}

const (
	maxRefs  = 30
	maxRolls = 5
	fence    = "```"
)

var (
	rollLine   = regexp.MustCompile(`^/roll (\d{1,3})-(\d{1,3})$`)
	flipLine   = regexp.MustCompile(`^/flip (\d{1,2})%$`)
	maskedName = regexp.MustCompile(`^@[A-Za-z0-9_]{2}\*+[A-Za-z0-9_]`)
	refStart   = regexp.MustCompile(`^>>(\d{1,18})`)
	urlStart   = regexp.MustCompile(`^https?://[^\s<>"]+`)

	pairs = []struct {
		mark string
		kind Kind
	}{
		{"**", Bold}, {"~~", Strike}, {"||", Spoiler}, {"%%", Spoiler}, {"*", Italic},
	}
)

// Parse never fails: text that is not markup stays text.
func Parse(body string) []Node {
	p := &parser{}
	lines := strings.Split(body, "\n")
	for i := 0; i < len(lines); i++ {
		if strings.HasPrefix(lines[i], fence) {
			if end := closingFence(lines[i+1:]); end >= 0 {
				p.out = append(p.out, Node{Kind: CodeBlock, Text: strings.Join(lines[i+1:i+1+end], "\n")})
				i += end + 1
				continue
			}
		}
		p.line(lines[i])
		if i < len(lines)-1 {
			p.out = append(p.out, Node{Kind: Break})
		}
	}
	return p.out
}

func closingFence(lines []string) int {
	for i, l := range lines {
		if strings.TrimSpace(l) == fence {
			return i
		}
	}
	return -1
}

type parser struct {
	out   []Node
	rolls int64
}

func (p *parser) line(s string) {
	if kind, ok := dice(s); ok && p.rolls < maxRolls {
		p.out = append(p.out, Node{Kind: kind, Text: s[len("/roll "):], ID: p.rolls})
		p.rolls++
		return
	}
	if strings.HasPrefix(s, ">") && !refStart.MatchString(s) {
		p.out = append(p.out, Node{Kind: Quote, Children: inline(s, 0)})
		return
	}
	p.out = append(p.out, inline(s, 0)...)
}

func dice(s string) (Kind, bool) {
	if m := rollLine.FindStringSubmatch(s); m != nil {
		from, _ := strconv.Atoi(m[1])
		to, _ := strconv.Atoi(m[2])
		return Roll, from < to
	}
	return Flip, flipLine.MatchString(s)
}

// inline parses one line. open is a bit set of the marks already open around it.
func inline(s string, open int) []Node {
	var out []Node
	start := 0
	flush := func(end int) {
		if end > start {
			out = append(out, Node{Kind: Text, Text: s[start:end]})
		}
	}
	for i := 0; i < len(s); {
		if s[i] == '@' {
			if name := maskedName.FindString(s[i:]); name != "" {
				i += len(name)
				continue
			}
		}
		node, size := match(s, i, open)
		if size == 0 {
			_, w := utf8.DecodeRuneInString(s[i:])
			i += w
			continue
		}
		flush(i)
		out = append(out, node)
		i += size
		start = i
	}
	flush(len(s))
	return out
}

func match(s string, i, open int) (Node, int) {
	rest := s[i:]
	switch rest[0] {
	case '`':
		if end := strings.IndexByte(rest[1:], '`'); end > 0 {
			return Node{Kind: Code, Text: rest[1 : 1+end]}, end + 2
		}
	case '>':
		if m := refStart.FindStringSubmatch(rest); m != nil {
			id, _ := strconv.ParseInt(m[1], 10, 64)
			return Node{Kind: Ref, ID: id}, len(m[0])
		}
	case 'h':
		if link := findURL(s, i); link != "" {
			return Node{Kind: URL, Text: link}, len(link)
		}
	}
	for n, pair := range pairs {
		bit := 1 << n
		if open&bit != 0 || !strings.HasPrefix(rest, pair.mark) {
			continue
		}
		inner := rest[len(pair.mark):]
		end := closingMark(inner, pair.mark)
		if end <= 0 {
			continue
		}
		first, _ := utf8.DecodeRuneInString(inner)
		last, _ := utf8.DecodeLastRuneInString(inner[:end])
		if unicode.IsSpace(first) || unicode.IsSpace(last) {
			continue
		}
		return Node{Kind: pair.kind, Children: inline(inner[:end], open|bit)}, end + 2*len(pair.mark)
	}
	return Node{}, 0
}

// Stars inside masked usernames cannot close surrounding emphasis.
func closingMark(s, mark string) int {
	start := 0
	for {
		idx := strings.Index(s[start:], mark)
		if idx < 0 {
			return -1
		}
		idx += start
		if mark[0] != '*' || idx < 3 || s[idx-3] != '@' {
			return idx
		}
		name := maskedName.FindString(s[idx-3:])
		if name == "" {
			return idx
		}
		start = idx - 3 + len(name)
	}
}

func findURL(s string, i int) string {
	if before, _ := utf8.DecodeLastRuneInString(s[:i]); i > 0 && (unicode.IsLetter(before) || unicode.IsDigit(before)) {
		return ""
	}
	link := urlStart.FindString(s[i:])
	for _, mark := range []string{"**", "~~", "||", "%%"} {
		link, _, _ = strings.Cut(link, mark)
	}
	link = strings.TrimRight(link, ".,:;!?'*`")
	if strings.HasSuffix(link, ")") && !strings.Contains(link, "(") {
		link = strings.TrimRight(link, ").,")
	}
	if u, err := url.Parse(link); err != nil || u.Host == "" {
		return ""
	}
	return link
}

func walk(nodes []Node, visit func(Node)) {
	for _, n := range nodes {
		visit(n)
		walk(n.Children, visit)
	}
}

// Refs returns the distinct post numbers the body links to.
func Refs(nodes []Node) []int64 {
	seen := map[int64]bool{}
	out := []int64{}
	walk(nodes, func(n Node) {
		if n.Kind == Ref && !seen[n.ID] && len(out) < maxRefs {
			seen[n.ID] = true
			out = append(out, n.ID)
		}
	})
	return out
}

// Throw draws a result for each dice line. A flip gives 1 for a hit and 0 for a miss.
func Throw(nodes []Node) []int32 {
	out := []int32{}
	walk(nodes, func(n Node) {
		switch n.Kind {
		case Roll:
			from, to, _ := strings.Cut(n.Text, "-")
			lo, _ := strconv.ParseInt(from, 10, 32)
			hi, _ := strconv.ParseInt(to, 10, 32)
			out = append(out, int32(lo+random(hi-lo+1)))
		case Flip:
			chance, _ := strconv.ParseInt(strings.TrimSuffix(n.Text, "%"), 10, 32)
			hit := int32(0)
			if random(100) < chance {
				hit = 1
			}
			out = append(out, hit)
		}
	})
	return out
}

func random(n int64) int64 {
	v, err := rand.Int(rand.Reader, big.NewInt(n))
	if err != nil {
		panic(err)
	}
	return v.Int64()
}

// Plain returns the text without markup, for previews and page titles.
func Plain(nodes []Node) string {
	var b strings.Builder
	walk(nodes, func(n Node) {
		switch n.Kind {
		case Break:
			b.WriteByte(' ')
		case Ref:
			b.WriteString(">>" + strconv.FormatInt(n.ID, 10))
		default:
			b.WriteString(n.Text)
		}
	})
	return strings.TrimSpace(b.String())
}

// EditRolls keeps matching expressions in occurrence order, even when other lines move.
func EditRolls(nodes []Node, oldBody string, old []int32) []int32 {
	type expression struct {
		kind Kind
		text string
	}
	saved := map[expression][]int32{}
	for _, n := range Parse(oldBody) {
		if (n.Kind == Roll || n.Kind == Flip) && n.ID < int64(len(old)) {
			k := expression{n.Kind, n.Text}
			saved[k] = append(saved[k], old[n.ID])
		}
	}
	out := []int32{}
	for _, n := range nodes {
		if n.Kind != Roll && n.Kind != Flip {
			continue
		}
		k := expression{n.Kind, n.Text}
		if values := saved[k]; len(values) > 0 {
			out = append(out, values[0])
			saved[k] = values[1:]
		} else {
			out = append(out, Throw([]Node{n})...)
		}
	}
	return out
}
