package awards

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"slices"
	"strings"
	"time"

	"github.com/rawizhere/pabochan/internal/board"
	"github.com/rawizhere/pabochan/internal/kpopmaxxing"
	"github.com/rawizhere/pabochan/internal/store"
)

const (
	maxNickRunes  = 64
	maxFieldRunes = 200
)

const errSeasonClosed = board.Invalid("This season is closed for editing.")

// Voter is who changes a ballot: its owner while the season lets them, or an admin at any time.
type Voter struct {
	Actor []byte
	Staff *board.Staff
	Owner bool
}

// Access is what a voter may change in a ballot now.
type Access int

const (
	NoAccess Access = iota
	AvatarOnly
	FullAccess
)

// Open tells whether visitors can vote now.
func Open(se store.KpopSeason, now time.Time) bool {
	return se.Status == "open" && (se.OpensAt == nil || !now.Before(*se.OpensAt)) && !pastDeadline(se, now)
}

func pastDeadline(se store.KpopSeason, now time.Time) bool {
	return se.DeadlineAt != nil && !now.Before(*se.DeadlineAt)
}

func (v Voter) Access(se store.KpopSeason, now time.Time) Access {
	switch {
	case v.Staff != nil && v.Staff.IsAdmin, v.Owner && Open(se, now):
		return FullAccess
	case !v.Owner:
		return NoAccess
	case se.AvatarOpenUntilPub && (se.Status == "closed" || se.Status == "open" && pastDeadline(se, now)):
		return AvatarOnly
	}
	return NoAccess
}

// CreateBallot adds an empty ballot to an open season. The secret is the only way for its owner to edit it.
func CreateBallot(ctx context.Context, db *store.Store, season int64, nick string) (b store.KpopBallot, secret string, err error) {
	nick = cut(nick, maxNickRunes)
	if nick == "" {
		return b, "", board.Invalid("Enter a nickname.")
	}
	id := make([]byte, 8)
	if _, err := rand.Read(id); err != nil {
		return b, "", err
	}
	secret, hash, err := kpopmaxxing.GenerateEditSecret()
	if err != nil {
		return b, "", err
	}
	text, err := ballotText(kpopmaxxing.BallotState{Texts: map[string]string{"avatar-cap": nick}})
	if err != nil {
		return b, "", err
	}
	b, err = db.CreateBallot(ctx, store.KpopBallot{
		SeasonID: season, PublicID: hex.EncodeToString(id), EditSecretHash: hash, AuthorNick: nick, State: text.State, StateHash: text.Hash,
	}, func(se store.KpopSeason) error {
		if !Open(se, time.Now()) {
			return board.Invalid("This season is not open for new ballots.")
		}
		return nil
	})
	return b, secret, err
}

// BallotEdit is one change to a ballot, made on a page that can be outdated by now.
type BallotEdit struct {
	Version int    // of the ballot on that page
	Shape   string // kpopmaxxing.Shape of the nominations on that page

	Fields   map[string]string
	Bookmark *Bookmark
	Put      []store.KpopBallotFile
	Clear    []string // slots that lose their picture
	Poster   *int64
}

// Bookmark is a release for an empty place of a ballot.
type Bookmark struct{ Slot, Artist, Title string }

// EditBallot applies the whole edit or nothing. An outdated page gives store.ErrBallotConflict.
func EditBallot(ctx context.Context, db *store.Store, ballot int64, v Voter, e BallotEdit) (store.BallotWritten, error) {
	w := store.BallotWrite{ID: ballot, Actor: v.Actor, Version: &e.Version, Put: e.Put, Delete: e.Clear, Poster: e.Poster}
	if !v.Owner {
		w.By = v.Staff
	}
	w.Edit = func(se store.KpopSeason, b store.KpopBallot) (*store.BallotText, error) { return e.check(se, b, v) }
	return db.WriteBallot(ctx, w)
}

// check holds an edit against the season and the ballot as they are now and returns the new answers.
func (e BallotEdit) check(se store.KpopSeason, b store.KpopBallot, v Voter) (*store.BallotText, error) {
	sc, err := Schema(se)
	if err != nil {
		return nil, err
	}
	access := v.Access(se, time.Now())
	if access == NoAccess {
		return nil, errSeasonClosed
	}
	if e.Shape != kpopmaxxing.Shape(sc) {
		return nil, store.ErrBallotConflict
	}
	fields, slots := kpopmaxxing.BallotKeys(sc)
	refused := board.Invalid("This ballot has no such field.")
	if access == AvatarOnly {
		fields, slots = map[string]bool{"avatar-cap": true}, map[string]bool{"avatar": true}
		refused = errSeasonClosed
	}
	state, err := State(b)
	if err != nil {
		return nil, err
	}
	changed := slices.Clone(e.Clear)
	for _, f := range e.Put {
		changed = append(changed, f.Slot)
	}
	for _, slot := range changed {
		if !slots[slot] {
			return nil, refused
		}
		delete(state.Slots, slot+"-img") // the crop of the old picture
	}
	changes := e.Fields
	if m := e.Bookmark; m != nil {
		artist, title := m.Slot+"-artist", m.Slot+"-name"
		if state.Texts[artist] != "" || state.Texts[title] != "" {
			return nil, board.Invalid("This place is taken. Choose an empty one.")
		}
		changes = map[string]string{artist: m.Artist, title: m.Title}
	}
	for k, val := range changes {
		val = cut(val, maxFieldRunes)
		old := state.Texts[k]
		if k == "theme" {
			old = state.Theme
		}
		switch {
		case val == old:
		case !fields[k]:
			return nil, refused
		case k == "theme":
			state.Theme = val
		default:
			state.Texts[k] = val
		}
	}
	text, err := ballotText(state)
	if err != nil {
		return nil, err
	}
	if text.Nick == "" {
		text.Nick = b.AuthorNick
	}
	return &text, nil
}

// State decodes the answers of a ballot.
func State(b store.KpopBallot) (kpopmaxxing.BallotState, error) {
	var st kpopmaxxing.BallotState
	err := json.Unmarshal(b.State, &st)
	if st.Texts == nil {
		st.Texts = make(map[string]string)
	}
	return st, err
}

func ballotText(st kpopmaxxing.BallotState) (store.BallotText, error) {
	raw, err := json.Marshal(st)
	return store.BallotText{State: raw, Hash: kpopmaxxing.StateHash(st), Nick: cut(kpopmaxxing.Author(st), maxNickRunes)}, err
}

func cut(s string, runes int) string {
	s = strings.TrimSpace(s)
	if r := []rune(s); len(r) > runes {
		return string(r[:runes])
	}
	return s
}
