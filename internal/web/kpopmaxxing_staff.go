package web

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"github.com/rawizhere/pabochan/internal/awards"
	"github.com/rawizhere/pabochan/internal/board"
	"github.com/rawizhere/pabochan/internal/kpop"
	"github.com/rawizhere/pabochan/internal/kpopmaxxing"
	"github.com/rawizhere/pabochan/internal/store"
	"github.com/rawizhere/pabochan/internal/web/view"
)

func (s *Server) showKpopSettings(w http.ResponseWriter, r *http.Request, v *visitor, status int, k board.KpopSettings, message string) error {
	runs, err := s.Store.SyncRuns(r.Context())
	if err != nil {
		return err
	}
	return s.show(w, r, status, view.StaffKpopSettings(s.page(v, "Kpopmaxxing"), k, runs, s.Kpop.Running(), message))
}

func (s *Server) staffKpopSettings(w http.ResponseWriter, r *http.Request, v *visitor) error {
	return s.showKpopSettings(w, r, v, http.StatusOK, s.Store.Settings().KpopSettings, "")
}

func (s *Server) staffSaveKpopSettings(w http.ResponseWriter, r *http.Request, v *visitor) error {
	if err := r.ParseForm(); err != nil {
		return err
	}
	var next board.KpopSettings
	board.ReadForm(r.PostForm.Get, &next)
	err := s.Store.SaveKpopSettings(r.Context(), v.staff, next)
	if invalid, ok := errors.AsType[board.Invalid](err); ok {
		return s.showKpopSettings(w, r, v, http.StatusUnprocessableEntity, next, invalid.Error())
	}
	if err != nil {
		return err
	}
	return seeOther(w, r, "/staff/kpopmaxxing")
}

const kpopQueueFull = board.Invalid("Other jobs are waiting. Try again when they finish.")

func (s *Server) staffKpopSync(w http.ResponseWriter, r *http.Request, _ *visitor) error {
	if !s.Kpop.SyncNow() {
		return kpopQueueFull
	}
	return seeOther(w, r, "/staff/kpopmaxxing")
}

// staffKpopPosters lists the ballots without a poster. The settings page draws and uploads them one by one.
func (s *Server) staffKpopPosters(w http.ResponseWriter, r *http.Request, _ *visitor) error {
	type poster struct {
		Upload  string                  `json:"upload"`
		Layout  string                  `json:"layout"`
		Version int                     `json:"version"`
		Shape   string                  `json:"shape"`
		State   kpopmaxxing.BallotState `json:"state"`
		Images  map[string]string       `json:"images"`
	}
	seasons, err := s.Store.ListSeasons(r.Context())
	if err != nil {
		return err
	}
	list := []poster{}
	for _, se := range seasons {
		in, err := s.Store.SeasonInputs(r.Context(), se.ID)
		if err != nil {
			return err
		}
		sc := decodeSeasonSchema(se)
		for _, b := range in.Ballots {
			if b.PosterFileID != nil {
				continue
			}
			state, err := awards.State(b)
			if err != nil {
				return err
			}
			p := poster{
				Upload: ballotPath(se, b), Layout: "/kpopmaxxing/" + se.Slug + "/layout.json?lang=en",
				Version: b.Version, Shape: kpopmaxxing.Shape(sc), State: state,
			}
			p.Images, _ = s.slotImages(sc, p.State, in.Files[b.ID])
			list = append(list, p)
		}
	}
	writeJSON(w, r, http.StatusOK, list)
	return nil
}

func (s *Server) staffKpopSeasons(w http.ResponseWriter, r *http.Request, v *visitor) error {
	form := awards.SeasonForm{Timezone: "UTC", MinFill: 85, AvatarOpenUntilPublish: true}
	return s.showKpopSeasons(w, r, v, http.StatusOK, "", "", form, "")
}

func (s *Server) showKpopSeasons(w http.ResponseWriter, r *http.Request, v *visitor, status int, slug, cloneFrom string, f awards.SeasonForm, message string) error {
	seasons, err := s.Store.ListSeasons(r.Context())
	if err != nil {
		return err
	}
	return s.show(w, r, status, view.StaffKpopSeasons(s.page(v, "Kpopmaxxing seasons"), seasons, slug, cloneFrom, f, message))
}

func readSeasonForm(r *http.Request) (awards.SeasonForm, error) {
	if err := r.ParseForm(); err != nil {
		return awards.SeasonForm{}, err
	}
	get := r.PostForm.Get
	minFill, err := strconv.Atoi(get("min_fill"))
	if err != nil {
		minFill = -1
	}
	return awards.SeasonForm{
		Title:    kpopmaxxing.LocalizedText{En: get("title_en"), Ru: get("title_ru"), Ko: get("title_ko")},
		Timezone: get("timezone"), Opens: get("opens_at"), Deadline: get("deadline_at"),
		MinFill: minFill, AvatarOpenUntilPublish: checked(r.PostForm, "avatar_open_until_publish"),
	}, nil
}

func (s *Server) staffKpopCreateSeason(w http.ResponseWriter, r *http.Request, v *visitor) error {
	form, err := readSeasonForm(r)
	if err != nil {
		return err
	}
	slug, cloneFrom := r.PostForm.Get("slug"), r.PostForm.Get("clone_from")
	se, err := awards.CreateSeason(r.Context(), s.Store, slug, cloneFrom, form)
	if invalid, ok := errors.AsType[board.Invalid](err); ok {
		return s.showKpopSeasons(w, r, v, http.StatusUnprocessableEntity, slug, cloneFrom, form, invalid.Error())
	}
	if err != nil {
		return err
	}
	return seeOther(w, r, "/staff/kpopmaxxing/builder?season="+se.Slug)
}

func (s *Server) staffKpopSeason(w http.ResponseWriter, r *http.Request, v *visitor) error {
	se, err := s.Store.SeasonBySlug(r.Context(), r.PathValue("slug"))
	if err != nil {
		return err
	}
	return s.show(w, r, http.StatusOK, view.StaffKpopSeason(s.page(v, "Kpopmaxxing seasons"), se, awards.FormOf(se), ""))
}

func (s *Server) staffKpopEditSeason(w http.ResponseWriter, r *http.Request, v *visitor) error {
	se, err := s.Store.SeasonBySlug(r.Context(), r.PathValue("slug"))
	if err != nil {
		return err
	}
	form, err := readSeasonForm(r)
	if err != nil {
		return err
	}
	se = atRevision(r, se)
	err = awards.EditSeason(r.Context(), s.Store, se, form)
	if invalid, ok := errors.AsType[board.Invalid](err); ok {
		return s.show(w, r, http.StatusUnprocessableEntity, view.StaffKpopSeason(s.page(v, "Kpopmaxxing seasons"), se, form, invalid.Error()))
	}
	if err != nil {
		return err
	}
	return seeOther(w, r, "/staff/kpopmaxxing/seasons/"+se.Slug)
}

func (s *Server) staffKpopSeasonStatus(w http.ResponseWriter, r *http.Request, _ *visitor) error {
	se, err := s.Store.SeasonBySlug(r.Context(), r.PathValue("slug"))
	if err != nil {
		return err
	}
	if err := awards.SetStatus(r.Context(), s.Store, atRevision(r, se), strings.TrimSpace(r.PostFormValue("status"))); err != nil {
		return err
	}
	return seeOther(w, r, "/staff/kpopmaxxing/seasons")
}

func (s *Server) staffKpopFreezeSeason(w http.ResponseWriter, r *http.Request, _ *visitor) error {
	se, err := s.Store.SeasonBySlug(r.Context(), r.PathValue("slug"))
	if err != nil {
		return err
	}
	if r.PostFormValue("action") == "unfreeze" {
		err = s.Store.DeleteSeasonSnapshot(r.Context(), se.ID, atRevision(r, se).SchemaRev)
	} else {
		_, err = awards.Save(r.Context(), s.Store, s.Kpop, atRevision(r, se), false)
	}
	if err != nil {
		return err
	}
	return seeOther(w, r, "/staff/kpopmaxxing/seasons")
}

func (s *Server) staffSeasonFromQuery(r *http.Request) (store.KpopSeason, error) {
	slug := strings.TrimSpace(r.URL.Query().Get("season"))
	if slug != "" {
		return s.Store.SeasonBySlug(r.Context(), slug)
	}
	seasons, err := s.Store.ListSeasons(r.Context())
	if err != nil {
		return store.KpopSeason{}, err
	}
	if len(seasons) == 0 {
		return store.KpopSeason{}, board.ErrNotFound
	}
	return seasons[0], nil
}

// atRevision is the season as the form showed it, so that a save refuses to undo edits made since.
func atRevision(r *http.Request, se store.KpopSeason) store.KpopSeason {
	if rev, err := strconv.Atoi(r.PostFormValue("rev")); err == nil {
		se.SchemaRev = rev
	}
	return se
}

func (s *Server) staffKpopBuilder(w http.ResponseWriter, r *http.Request, v *visitor) error {
	se, err := s.staffSeasonFromQuery(r)
	if err != nil {
		return err
	}
	sc, err := awards.Schema(se)
	if err != nil {
		return err
	}
	raw, err := json.Marshal(sc)
	if err != nil {
		return err
	}
	return s.show(w, r, http.StatusOK, view.StaffKpopBuilder(s.page(v, "Kpopmaxxing builder"), se, prettyJSON(raw), ""))
}

// staffKpopPreviewForm shows the ballot form of nominations that are not saved yet.
func (s *Server) staffKpopPreviewForm(w http.ResponseWriter, r *http.Request, v *visitor) error {
	se, err := s.staffSeasonFromQuery(r)
	if err != nil {
		return err
	}
	se.Schema = json.RawMessage(r.PostFormValue("schema"))
	sc, err := awards.Schema(se)
	if err == nil {
		err = kpopmaxxing.ValidateSchema(sc)
	}
	if err != nil {
		return board.Invalid(err.Error())
	}
	return s.showBallot(w, r, v, http.StatusOK, se, store.KpopBallot{State: json.RawMessage(`{}`)}, awards.Voter{}, "", "")
}

func (s *Server) staffKpopSaveBuilder(w http.ResponseWriter, r *http.Request, v *visitor) error {
	se, err := s.staffSeasonFromQuery(r)
	if err != nil {
		return err
	}
	if err := r.ParseForm(); err != nil {
		return err
	}
	raw := r.PostForm.Get("schema")
	err = awards.SetSchema(r.Context(), s.Store, atRevision(r, se), []byte(raw))
	status := http.StatusUnprocessableEntity
	locked, isLocked := errors.AsType[kpopmaxxing.Locked](err)
	if isLocked {
		err = board.Invalid(locked)
	}
	if isLocked || errors.Is(err, store.ErrSeasonChanged) {
		status = http.StatusConflict
	}
	if invalid, ok := errors.AsType[board.Invalid](err); ok {
		return s.show(w, r, status, view.StaffKpopBuilder(s.page(v, "Kpopmaxxing builder"), atRevision(r, se), raw, invalid.Error()))
	}
	if err != nil {
		return err
	}
	return seeOther(w, r, "/staff/kpopmaxxing/builder?season="+se.Slug)
}

func (s *Server) staffKpopPreviewLayout(w http.ResponseWriter, r *http.Request, v *visitor) error {
	var sc kpopmaxxing.SeasonSchema
	if err := json.NewDecoder(r.Body).Decode(&sc); err != nil {
		writeJSON(w, r, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return nil
	}
	if err := kpopmaxxing.ValidateSchema(sc); err != nil {
		writeJSON(w, r, http.StatusUnprocessableEntity, map[string]string{"error": err.Error()})
		return nil
	}
	plan, err := kpopmaxxing.BuildLayout(sc, v.lang)
	if err != nil {
		writeJSON(w, r, http.StatusUnprocessableEntity, map[string]string{"error": err.Error()})
		return nil
	}
	writeJSON(w, r, http.StatusOK, plan)
	return nil
}

func (s *Server) staffKpopBallots(w http.ResponseWriter, r *http.Request, v *visitor) error {
	se, err := s.staffSeasonFromQuery(r)
	if err != nil {
		return err
	}
	return s.showKpopBallots(w, r, v, http.StatusOK, se, prettyJSON(se.Curations), "")
}

func (s *Server) showKpopBallots(w http.ResponseWriter, r *http.Request, v *visitor, status int, se store.KpopSeason, curations, message string) error {
	rows, err := s.Store.ListSeasonBallots(r.Context(), se.ID, true)
	if err != nil {
		return err
	}
	songs, err := awards.Songs(r.Context(), s.Store, s.Kpop, se)
	if err != nil {
		return err
	}
	sc := decodeSeasonSchema(se)
	d := view.KpopBallotsData{Season: se, Songs: songs, Curations: curations, Message: message, Running: s.Kpop.Running() == kpop.JobSongs}
	for _, b := range rows {
		state, err := awards.State(b)
		if err != nil {
			return err
		}
		d.Ballots = append(d.Ballots, view.KpopStaffBallot{KpopBallot: b, Fill: kpopmaxxing.ComputeFillPercent(sc, state)})
	}
	return s.show(w, r, status, view.StaffKpopBallots(s.page(v, "Kpopmaxxing ballots"), d))
}

func (s *Server) staffKpopMatchSongs(w http.ResponseWriter, r *http.Request, _ *visitor) error {
	se, err := s.staffSeasonFromQuery(r)
	if err != nil {
		return err
	}
	if _, err := s.Kpop.Spotify(); err != nil {
		return err
	}
	if !s.Kpop.Queue(kpop.JobSongs, func(ctx context.Context) (int, error) { return awards.MatchSongs(ctx, s.Store, s.Kpop, se) }) {
		return kpopQueueFull
	}
	return seeOther(w, r, "/staff/kpopmaxxing/ballots?season="+se.Slug+"#songs")
}

func (s *Server) staffKpopSetMatch(w http.ResponseWriter, r *http.Request, _ *visitor) error {
	se, err := s.staffSeasonFromQuery(r)
	if err != nil {
		return err
	}
	if err := awards.SetMatch(r.Context(), s.Store, s.Kpop, se, r.PostFormValue("kind"), r.PostFormValue("key"), r.PostFormValue("link")); err != nil {
		return err
	}
	return seeOther(w, r, "/staff/kpopmaxxing/ballots?season="+se.Slug+"#songs")
}

func (s *Server) staffKpopPlaylist(w http.ResponseWriter, r *http.Request, _ *visitor) error {
	se, err := s.staffSeasonFromQuery(r)
	if err != nil {
		return err
	}
	if r.PostFormValue("action") == "fill" {
		if se.PlaylistID == "" {
			return board.Invalid("Save a link to the playlist first.")
		}
		if r.PostFormValue("playlist_id") != se.PlaylistID {
			return board.Invalid("The playlist was changed elsewhere. Reload the page and check the link.")
		}
		_, err = awards.FillPlaylist(r.Context(), s.Store, s.Kpop, se)
	} else {
		err = awards.SetPlaylist(r.Context(), s.Store, se, r.PostFormValue("playlist"))
	}
	if err != nil {
		return err
	}
	return seeOther(w, r, "/staff/kpopmaxxing/ballots?season="+se.Slug+"#songs")
}

func (s *Server) staffKpopBallotAction(w http.ResponseWriter, r *http.Request, v *visitor) error {
	id, err := pathID(r, "id")
	if err != nil {
		return err
	}
	season := r.PostFormValue("season")
	switch r.PostFormValue("action") {
	case "exclude":
		err = s.Store.SetBallotExcluded(r.Context(), v.staff, id, true)
	case "restore":
		err = s.Store.SetBallotExcluded(r.Context(), v.staff, id, false)
	case "delete":
		err = s.Store.SoftDeleteBallot(r.Context(), v.staff, id)
	default:
		return board.Invalid("Unknown ballot action.")
	}
	if err != nil {
		return err
	}
	return seeOther(w, r, "/staff/kpopmaxxing/ballots?season="+season)
}

func (s *Server) staffKpopSaveCurations(w http.ResponseWriter, r *http.Request, v *visitor) error {
	se, err := s.staffSeasonFromQuery(r)
	if err != nil {
		return err
	}
	se, raw := atRevision(r, se), r.PostFormValue("curations")
	err = awards.SetCurations(r.Context(), s.Store, se, []byte(raw))
	if invalid, ok := errors.AsType[board.Invalid](err); ok {
		return s.showKpopBallots(w, r, v, http.StatusUnprocessableEntity, se, raw, invalid.Error())
	}
	if err != nil {
		return err
	}
	return seeOther(w, r, "/staff/kpopmaxxing/ballots?season="+se.Slug)
}

func decodeSlides(raw json.RawMessage) kpopmaxxing.SlidesConfig {
	var c kpopmaxxing.SlidesConfig
	_ = json.Unmarshal(raw, &c)
	return c
}

func (s *Server) showKpopWrapped(w http.ResponseWriter, r *http.Request, v *visitor, status int, se store.KpopSeason, slides, message string) error {
	_, err := s.Store.SeasonSnapshot(r.Context(), se.ID)
	if err != nil && !errors.Is(err, board.ErrNotFound) {
		return err
	}
	return s.show(w, r, status, view.StaffKpopWrapped(s.page(v, "Kpopmaxxing wrapped"), view.KpopWrappedData{
		Season: se, Slides: kpopmaxxing.SlideSpecs(decodeSeasonSchema(se), decodeSlides(se.SlidesConfig)),
		SlidesJSON: slides, Frozen: err == nil, Message: message, OwnStory: kpopStoryCSS(se.Slug) != "",
	}))
}

func (s *Server) staffKpopWrapped(w http.ResponseWriter, r *http.Request, v *visitor) error {
	se, err := s.staffSeasonFromQuery(r)
	if err != nil {
		return err
	}
	return s.showKpopWrapped(w, r, v, http.StatusOK, se, prettyJSON(se.SlidesConfig), "")
}

// readSlides applies the table of slides to the stored ones, which keep what the table does not show.
func readSlides(se store.KpopSeason, form url.Values) (json.RawMessage, error) {
	c := decodeSlides(se.SlidesConfig)
	c.Order, c.Enabled = kpopmaxxing.SlideSpecs(decodeSeasonSchema(se), c), nil
	place := make(map[string]int, len(c.Order))
	for i := range c.Order {
		sp := &c.Order[i]
		n, err := strconv.Atoi(form.Get("place-" + sp.ID))
		if err != nil {
			return nil, board.Invalid("Enter a place for every slide.")
		}
		place[sp.ID] = n
		sp.Enabled = checked(form, "on-"+sp.ID)
		if preset := form.Get("preset-" + sp.ID); kpopmaxxing.IsBuiltinPreset(preset) {
			sp.Preset = preset
		}
		seconds, err := strconv.ParseFloat(cmp.Or(form.Get("seconds-"+sp.ID), "0"), 64)
		if err != nil || seconds < 0 || seconds > 120 {
			return nil, board.Invalid("A slide lasts from 0 to 120 seconds.")
		}
		sp.DurationMS = int(seconds * 1000)
	}
	slices.SortStableFunc(c.Order, func(a, b kpopmaxxing.SlideSpec) int { return place[a.ID] - place[b.ID] })
	kpopmaxxing.OwnTitles(decodeSeasonSchema(se), c.Order)
	return json.Marshal(c)
}

func (s *Server) staffKpopSaveWrapped(w http.ResponseWriter, r *http.Request, v *visitor) error {
	se, err := s.staffSeasonFromQuery(r)
	if err != nil {
		return err
	}
	if err := r.ParseForm(); err != nil {
		return err
	}
	se = atRevision(r, se)
	raw := json.RawMessage(r.PostForm.Get("slides_config"))
	switch r.PostForm.Get("action") {
	case "table":
		raw, err = readSlides(se, r.PostForm)
	case "reset":
		raw = json.RawMessage(`{}`)
	}
	if err == nil {
		err = awards.SetSlides(r.Context(), s.Store, se, raw)
	}
	if invalid, ok := errors.AsType[board.Invalid](err); ok {
		return s.showKpopWrapped(w, r, v, http.StatusUnprocessableEntity, se, cmp.Or(string(raw), prettyJSON(se.SlidesConfig)), invalid.Error())
	}
	if err != nil {
		return err
	}
	return seeOther(w, r, "/staff/kpopmaxxing/wrapped?season="+se.Slug)
}

func (s *Server) staffKpopPublishWrapped(w http.ResponseWriter, r *http.Request, _ *visitor) error {
	se, err := s.staffSeasonFromQuery(r)
	if err != nil {
		return err
	}
	if _, err := awards.Save(r.Context(), s.Store, s.Kpop, atRevision(r, se), true); err != nil {
		return err
	}
	return seeOther(w, r, "/staff/kpopmaxxing/wrapped?season="+se.Slug)
}

func (s *Server) staffKpopUploadAudio(w http.ResponseWriter, r *http.Request, _ *visitor) error {
	se, err := s.staffSeasonFromQuery(r)
	if err != nil {
		return err
	}
	if err := s.readUpload(w, r); err != nil {
		return err
	}
	defer func() { _ = r.MultipartForm.RemoveAll() }()
	files := r.MultipartForm.File["file"]
	if len(files) == 0 {
		return board.Invalid("Select an audio file.")
	}
	src, err := files[0].Open()
	if err != nil {
		return err
	}
	defer func() { _ = src.Close() }()
	staged, err := s.Library.Stage(r.Context(), src, files[0].Filename, s.Store.Settings())
	if err != nil {
		return err
	}
	defer staged.Discard()
	if staged.File.Kind != board.KindAudio {
		return board.Invalid("Only audio files are allowed.")
	}
	fileID, err := s.Store.SaveFile(r.Context(), staged.File, staged.Keep)
	if err != nil {
		return err
	}
	if err := awards.SetAudio(r.Context(), s.Store, se, fileID, "/media/"+staged.File.SourceName()); err != nil {
		return err
	}
	return seeOther(w, r, "/staff/kpopmaxxing/wrapped?season="+se.Slug)
}

func prettyJSON(raw json.RawMessage) string {
	if len(raw) == 0 {
		return "{}"
	}
	var buf bytes.Buffer
	if err := json.Indent(&buf, raw, "", "  "); err != nil {
		return string(raw)
	}
	return buf.String()
}
