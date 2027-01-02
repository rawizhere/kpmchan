// Package board holds the domain types and the rules that need no database.
package board

import (
	"cmp"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

const (
	MaxSubject     = 100
	MaxQuery       = 100
	MaxName        = 32
	MaxBody        = 5000
	MaxLines       = 300
	MaxReason      = 200
	MaxFiles       = 10
	ThreadsPerPage = 20
	PreviewReplies = 3
	CatalogSize    = 200
	SearchPageSize = 25

	// All is the slug of the page that merges every public board.
	All = "all"

	KpopmaxxingSlug = "kpopmaxxing"
)

// Accents lists the values of boards.accent. Each has a class in app.css.
var Accents = []string{"rose", "coral", "amber", "lime", "mint", "sky", "violet", "silver"}

var (
	slugPattern   = regexp.MustCompile(`^[a-z0-9]{1,10}$`)
	reservedSlugs = []string{All, "static", "media", "thumb", "sticker", "stickers", "posts", "threads", "staff", "events", "captcha", "healthz", "rules", "releases", "f", RoomsSlug, KpopmaxxingSlug}
)

type Board struct {
	Slug        string
	Title       string
	Description string
	Position    int
	Accent      string
	BumpLimit   int
	ThreadLimit int
	MaxFiles    int
	NSFW        bool `db:"nsfw"`
	ReadOnly    bool
	StaffOnly   bool
}

// Validate trims the text fields and checks every setting.
func (b *Board) Validate() error {
	b.Title = strings.TrimSpace(b.Title)
	b.Description = strings.TrimSpace(b.Description)
	switch {
	case !slugPattern.MatchString(b.Slug):
		return Invalid("The board address must have 1 to 10 Latin letters or digits.")
	case slices.Contains(reservedSlugs, b.Slug):
		return Invalid("The site itself uses this address.")
	case b.Title == "" || utf8.RuneCountInString(b.Title) > 100:
		return Invalid("The board title must have 1 to 100 characters.")
	case utf8.RuneCountInString(b.Description) > 300:
		return Invalid("The board description is longer than 300 characters.")
	case !slices.Contains(Accents, b.Accent):
		return Invalid("Unknown color.")
	case b.BumpLimit < 10 || b.BumpLimit > 5000:
		return Invalid("The bump limit must be from 10 to 5000.")
	case b.ThreadLimit < 10 || b.ThreadLimit > CatalogSize:
		return Invalid("The thread limit must be from 10 to 200.")
	case b.MaxFiles < 0 || b.MaxFiles > MaxFiles:
		return Invalid("Files per post must be from 0 to 10.")
	}
	return nil
}

// Thread carries only the posts that were asked for. Chat marks the thread that a Telegram chat shares.
type Thread struct {
	ID         int64
	Board      string
	Subject    string
	Sticky     bool
	Locked     bool
	ArchivedAt *time.Time
	PostCount  int
	FileCount  int
	BumpedAt   time.Time
	Chat       bool
	Topic      bool
	CanTopic   bool
	Posts      []Post `db:"-"`
}

type Card struct {
	Thread
	Body  string
	Cover *File `db:"-"`
}

// Closed reports whether ordinary visitors can no longer reply.
func (t Thread) Closed() bool { return t.Locked || t.ArchivedAt != nil }

// Omitted counts the posts hidden between the opening post and the preview.
func (t Thread) Omitted() int { return max(0, t.PostCount-len(t.Posts)) }

// Replies counts everything after the opening post.
func (t Thread) Replies() int { return max(0, t.PostCount-1) }

// Pages tells how many pages of this size the replies take.
func (t Thread) Pages(size int) int { return (t.Replies() + size - 1) / size }

// Source says where a post was written.
type Source string

const (
	SourceWeb      Source = "web"
	SourceTelegram Source = "telegram"
)

type Post struct {
	Reactions        []Reaction `db:"-"`
	ReactionsEnabled bool       `db:"-"`
	Poll             *Poll      `db:"-"`
	ID               int64
	ThreadID         int64
	Board            string
	Body             string
	Rolls            []int32
	Sage             bool
	ByOP             bool `db:"by_op"`
	Capcode          string
	Author           string
	Tripcode         string
	Icon             string
	StickerID        string `db:"sticker_id"`
	Source           Source
	CreatedAt        time.Time
	Files            []File         `db:"-"`
	Links            map[int64]Link `db:"-"`
	Replies          []Link         `db:"-"`
}

var ReactionChoices = []string{"👍", "👎", "❤", "🔥", "🥰", "👏", "😁", "🤣", "😢", "🤔", "🤡", "💀", "👀", "😭", "🤬", "💯", "🤮", "💔", "🤯", "😍", "🫡"}

func CanReact(emoji string) bool { return slices.Contains(ReactionChoices, emoji) }

type Reaction struct {
	PostID   int64
	Emoji    string
	Total    int
	Telegram int
}

func (p Post) IsOP() bool { return p.ID == p.ThreadID }

// Link points from one post to another.
type Link struct {
	PostID   int64
	ThreadID int64
	Board    string
}

// Path opens the page of a long thread that shows the post.
func (l Link) Path() string {
	return fmt.Sprintf("/%s/%d?post=%d#p%[3]d", l.Board, l.ThreadID, l.PostID)
}

type FileKind string

const (
	KindImage FileKind = "image"
	KindVideo FileKind = "video"
	KindAudio FileKind = "audio"
)

type File struct {
	Fingerprint int64  `db:"-" json:"-"`
	OriginalSHA string `db:"-" json:"-"`
	ID          int64
	SHA256      string `db:"sha256"`
	Kind        FileKind
	Ext         string
	Size        int64
	Width       int
	Height      int
	ThumbExt    string
	ThumbWidth  int
	ThumbHeight int
	DurationMS  int64 `db:"duration_ms"`
	Codec       string
	HasAudio    bool
	Name        string
	Spoiler     bool
}

func (f File) SourceName() string { return f.SHA256 + "." + f.Ext }

func (f File) ThumbName() string {
	if f.ThumbExt == "" {
		return ""
	}
	return f.SHA256 + "." + f.ThumbExt
}

// NormalizeBody converts line endings and drops control characters.
func NormalizeBody(s string) string {
	s = strings.ReplaceAll(strings.ToValidUTF8(s, ""), "\r\n", "\n")
	s = strings.Map(func(r rune) rune {
		if r != '\n' && r != '\t' && unicode.IsControl(r) {
			return -1
		}
		return r
	}, s)
	return strings.Trim(s, "\n\t ")
}

// NormalizeLine is NormalizeBody for one-line fields.
func NormalizeLine(s string) string {
	return strings.Join(strings.Fields(NormalizeBody(s)), " ")
}

// FitBody keeps the beginning of an imported post and reserves space for file notes.
func FitBody(body string, notes []string) string {
	body = NormalizeBody(body)
	suffix := ""
	if len(notes) > 0 {
		suffix = "\n" + strings.Join(notes, "\n")
	}
	lines := strings.SplitN(body, "\n", max(1, MaxLines-len(notes)))
	last := len(lines) - 1
	lines[last] = strings.ReplaceAll(lines[last], "\n", " ")
	text := []rune(strings.Join(lines, "\n"))
	budget := max(0, MaxBody-utf8.RuneCountInString(suffix))
	result := []rune(strings.TrimSpace(string(text[:min(len(text), budget)]) + suffix))
	return string(result[:min(len(result), MaxBody)])
}

// CutSubject shortens a generated subject to the limit.
func CutSubject(s string) string {
	runes := []rune(s)
	return string(runes[:min(len(runes), MaxSubject)])
}

func CutQuery(s string) string {
	runes := []rune(NormalizeLine(s))
	return string(runes[:min(len(runes), MaxQuery)])
}

// SplitName takes "name#password" apart. Direction marks go away, because they can disguise the text around a name.
func SplitName(s string) (name, password string, err error) {
	s = strings.Map(func(r rune) rune {
		if unicode.Is(unicode.Bidi_Control, r) {
			return -1
		}
		return r
	}, s)
	name, password, _ = strings.Cut(NormalizeLine(s), "#")
	name = strings.TrimSpace(name)
	if utf8.RuneCountInString(name) > MaxName {
		return "", "", Limit("The name is longer than %d characters.", MaxName)
	}
	return name, password, nil
}

// CheckText applies the length limits. New threads also need a subject.
func CheckText(newThread bool, subject, body string, files int) error {
	switch {
	case newThread && subject == "":
		return Invalid("Enter a subject.")
	case utf8.RuneCountInString(subject) > MaxSubject:
		return Invalid("Subject is longer than 100 characters.")
	case body == "" && files == 0:
		return Invalid("Write a comment or attach a file.")
	case utf8.RuneCountInString(body) > MaxBody:
		return Invalid("Comment is longer than 5000 characters.")
	case strings.Count(body, "\n") >= MaxLines:
		return Invalid("Comment has more than 300 lines.")
	}
	return nil
}

type SearchHit struct {
	Link
	Subject   string
	Body      string
	CreatedAt time.Time
}

type Ban struct {
	ID        int64
	Board     *string
	Reason    string
	CreatedBy string
	CreatedAt time.Time
	ExpiresAt time.Time
	PostID    *int64
}

type Report struct {
	PostID    int64
	ThreadID  int64
	Board     string
	Body      string
	Reasons   []string
	CreatedAt time.Time
}

type LogEntry struct {
	Staff     string
	Action    string
	Board     *string
	PostID    *int64
	Detail    string
	CreatedAt time.Time
}

// SortedRoles returns the board roles of a staff member in slug order.
func (s Staff) SortedRoles() []BoardRole {
	out := make([]BoardRole, 0, len(s.Roles))
	for slug, role := range s.Roles {
		out = append(out, BoardRole{slug, role})
	}
	slices.SortFunc(out, func(a, b BoardRole) int { return cmp.Compare(a.Board, b.Board) })
	return out
}
