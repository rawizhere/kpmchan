package awards

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/rawizhere/pabochan/internal/board"
	"github.com/rawizhere/pabochan/internal/kpopmaxxing"
	"github.com/rawizhere/pabochan/internal/store"
)

var (
	seasonSlug   = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,31}$`)
	playlistLink = regexp.MustCompile(`^(?:https://open\.spotify\.com/(?:intl-[a-z]+/)?playlist/|spotify:playlist:)?([A-Za-z0-9]{22})(?:\?.*)?$`)
)

// SeasonForm is what staff enter about a season. Opens and Deadline are RFC 3339 or the local time of Timezone.
type SeasonForm struct {
	Title                  kpopmaxxing.LocalizedText
	Timezone               string
	Opens, Deadline        string
	MinFill                int
	AvatarOpenUntilPublish bool
}

const formTime = "2006-01-02T15:04"

// FormOf is the form of a stored season.
func FormOf(se store.KpopSeason) SeasonForm {
	f := SeasonForm{Timezone: se.Timezone, MinFill: se.MinFill, AvatarOpenUntilPublish: se.AvatarOpenUntilPub}
	_ = json.Unmarshal(se.Title, &f.Title)
	loc, err := time.LoadLocation(se.Timezone)
	if err != nil {
		loc = time.UTC
	}
	local := func(t *time.Time) string {
		if t == nil {
			return ""
		}
		return t.In(loc).Format(formTime)
	}
	f.Opens, f.Deadline = local(se.OpensAt), local(se.DeadlineAt)
	return f
}

func (f SeasonForm) apply(se *store.KpopSeason) error {
	for _, text := range []*string{&f.Title.En, &f.Title.Ru, &f.Title.Ko, &f.Timezone} {
		*text = strings.TrimSpace(*text)
	}
	if f.Title.En == "" {
		return board.Invalid("Enter an English title.")
	}
	if f.MinFill < 0 || f.MinFill > 100 {
		return board.Invalid("Min fill is from 0 to 100.")
	}
	if f.Timezone == "" {
		f.Timezone = "UTC"
	}
	loc, err := time.LoadLocation(f.Timezone)
	if err != nil || f.Timezone == "Local" {
		return board.Invalid("Unknown timezone. Use a name like Asia/Seoul.")
	}
	opens, err := parseTime(f.Opens, loc)
	if err != nil {
		return err
	}
	deadline, err := parseTime(f.Deadline, loc)
	if err != nil {
		return err
	}
	if opens != nil && deadline != nil && !opens.Before(*deadline) {
		return board.Invalid("The season must open before the deadline.")
	}
	title, err := json.Marshal(f.Title)
	if err != nil {
		return err
	}
	se.Title, se.Timezone, se.OpensAt, se.DeadlineAt = title, f.Timezone, opens, deadline
	se.MinFill, se.AvatarOpenUntilPub = f.MinFill, f.AvatarOpenUntilPublish
	return nil
}

func parseTime(text string, loc *time.Location) (*time.Time, error) {
	text = strings.TrimSpace(text)
	if text == "" {
		return nil, nil
	}
	for _, layout := range []string{time.RFC3339, formTime, "2006-01-02 15:04", time.DateOnly} {
		if t, err := time.ParseInLocation(layout, text, loc); err == nil {
			t = t.UTC()
			return &t, nil
		}
	}
	return nil, board.Invalid("Enter dates as YYYY-MM-DDTHH:MM.")
}

// CreateSeason adds a draft. A clone takes the nominations, the slides and the music of another season, but not its ballots or curations.
func CreateSeason(ctx context.Context, db *store.Store, slug, cloneFrom string, f SeasonForm) (store.KpopSeason, error) {
	slug, cloneFrom = strings.TrimSpace(slug), strings.TrimSpace(cloneFrom)
	if !seasonSlug.MatchString(slug) {
		return store.KpopSeason{}, board.Invalid("Season slug must be 1-32 lowercase letters, digits, or hyphens.")
	}
	if _, err := db.SeasonBySlug(ctx, slug); !errors.Is(err, board.ErrNotFound) {
		if err != nil {
			return store.KpopSeason{}, err
		}
		return store.KpopSeason{}, board.Invalid("A season with this slug exists.")
	}
	se := store.KpopSeason{Slug: slug}
	if err := f.apply(&se); err != nil {
		return se, err
	}
	sc := kpopmaxxing.SeasonSchema{Rev: 1}
	if cloneFrom != "" {
		src, err := db.SeasonBySlug(ctx, cloneFrom)
		if errors.Is(err, board.ErrNotFound) {
			return se, board.Invalid("Source season to clone was not found.")
		}
		if err != nil {
			return se, err
		}
		if sc, err = Schema(src); err != nil {
			return se, err
		}
		sc = kpopmaxxing.CloneSchema(sc, slug)
		se.SlidesConfig, se.MusicConfig = src.SlidesConfig, src.MusicConfig
	}
	sc.Slug, sc.MinFill = slug, se.MinFill
	if err := json.Unmarshal(se.Title, &sc.Title); err != nil {
		return se, err
	}
	var err error
	if se.Schema, err = json.Marshal(sc); err != nil {
		return se, err
	}
	id, err := db.CreateSeason(ctx, se)
	if err != nil {
		return se, err
	}
	return db.SeasonByID(ctx, id)
}

func EditSeason(ctx context.Context, db *store.Store, se store.KpopSeason, f SeasonForm) error {
	if err := f.apply(&se); err != nil {
		return err
	}
	return db.UpdateSeason(ctx, se)
}

// SetStatus moves a season along. Only a season that people can fill in opens.
func SetStatus(ctx context.Context, db *store.Store, se store.KpopSeason, status string) error {
	if status == "open" {
		sc, err := Schema(se)
		if err != nil {
			return err
		}
		if err := kpopmaxxing.ValidateSchema(sc); err != nil {
			return board.Invalid("Finish the nominations in the builder first: " + err.Error() + ".")
		}
	}
	return db.SetSeasonStatus(ctx, se.ID, se.SchemaRev, status)
}

// SetSchema saves the nominations. Those that people answered keep their slugs, answer types and slots.
func SetSchema(ctx context.Context, db *store.Store, se store.KpopSeason, raw []byte) error {
	var next kpopmaxxing.SeasonSchema
	if err := json.Unmarshal(raw, &next); err != nil {
		return board.Invalid("Invalid JSON: " + err.Error())
	}
	return db.UpdateSeasonSchema(ctx, se.ID, se.SchemaRev, func(se store.KpopSeason, answered []string) (json.RawMessage, error) {
		prev, err := Schema(se)
		if err != nil {
			return nil, err
		}
		next.SeasonID, next.Slug, next.Title, next.MinFill = prev.SeasonID, prev.Slug, prev.Title, prev.MinFill
		err = kpopmaxxing.CanMutate(prev, next, kpopmaxxing.SeasonStatus(se.Status), answered)
		if _, locked := errors.AsType[kpopmaxxing.Locked](err); err != nil && !locked {
			err = board.Invalid(err.Error())
		}
		if err != nil {
			return nil, err
		}
		next.Rev = se.SchemaRev + 1
		return json.Marshal(next)
	})
}

// SetAudio sets the soundtrack of the slides.
func SetAudio(ctx context.Context, db *store.Store, se store.KpopSeason, fileID int64, link string) error {
	var music kpopmaxxing.MusicConfig
	if err := json.Unmarshal(se.MusicConfig, &music); err != nil {
		return err
	}
	music.AudioFileID, music.AudioURL = fileID, link
	raw, err := json.Marshal(music)
	if err != nil {
		return err
	}
	return db.UpdateSeasonMusic(ctx, se.ID, raw)
}

// SetPlaylist takes a Spotify link or id. An empty one removes the playlist.
func SetPlaylist(ctx context.Context, db *store.Store, se store.KpopSeason, link string) error {
	link = strings.TrimSpace(link)
	if link == "" {
		return db.SetSeasonPlaylist(ctx, se.ID, "", "")
	}
	m := playlistLink.FindStringSubmatch(link)
	if m == nil {
		return board.Invalid("Enter a link to a Spotify playlist.")
	}
	return db.SetSeasonPlaylist(ctx, se.ID, m[1], "https://open.spotify.com/playlist/"+m[1])
}

// SetCurations saves the JSON with outfits and events that staff wrote by hand.
func SetCurations(ctx context.Context, db *store.Store, se store.KpopSeason, raw []byte) error {
	var c kpopmaxxing.CurationConfig
	if err := decodeStrict(raw, &c); err != nil {
		return board.Invalid("Curations: " + err.Error())
	}
	return db.UpdateSeasonCurations(ctx, se.ID, se.SchemaRev, raw)
}

// SetSlides saves the order and the looks of the slides. An empty config brings the default ones back.
func SetSlides(ctx context.Context, db *store.Store, se store.KpopSeason, raw []byte) error {
	var c kpopmaxxing.SlidesConfig
	if err := decodeStrict(raw, &c); err != nil {
		return board.Invalid("Slides: " + err.Error())
	}
	sc, err := Schema(se)
	if err != nil {
		return err
	}
	if err := checkSlides(sc, c); err != nil {
		return err
	}
	seen := make(map[string]bool)
	for _, sp := range c.Order {
		if sp.ID == "" || seen[sp.ID] {
			return board.Invalid("Slides: every slide needs an id of its own.")
		}
		seen[sp.ID] = true
	}
	return db.UpdateSeasonSlides(ctx, se.ID, se.SchemaRev, raw)
}

// checkSlides refuses an empty Wrapped. Edits of the nominations can take away the last slide as well.
func checkSlides(sc kpopmaxxing.SeasonSchema, c kpopmaxxing.SlidesConfig) error {
	if !slices.ContainsFunc(kpopmaxxing.SlideSpecs(sc, c), func(sp kpopmaxxing.SlideSpec) bool { return sp.Enabled }) {
		return board.Invalid("Show at least one slide.")
	}
	return nil
}

// decodeStrict rejects unknown names, because a typo in them would silently do nothing.
func decodeStrict(raw []byte, into any) error {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(into); err != nil {
		return err
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return errors.New("text after the JSON")
	}
	return nil
}
