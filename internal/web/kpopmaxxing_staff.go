package web

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/rawizhere/pabochan/internal/board"
	"github.com/rawizhere/pabochan/internal/kpopmaxxing"
	"github.com/rawizhere/pabochan/internal/store"
	"github.com/rawizhere/pabochan/internal/web/view"
)

var kpopSlugPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,31}$`)

func (s *Server) staffKpopSettings(w http.ResponseWriter, r *http.Request, v *visitor) error {
	runs, err := s.Store.SyncRuns(r.Context())
	if err != nil {
		return err
	}
	return s.show(w, r, http.StatusOK, view.StaffKpopSettings(s.page(v, "Kpopmaxxing"), s.Store.Settings().KpopSettings, runs, ""))
}

func (s *Server) staffSaveKpopSettings(w http.ResponseWriter, r *http.Request, v *visitor) error {
	if err := r.ParseForm(); err != nil {
		return err
	}
	var next board.KpopSettings
	board.ReadForm(r.PostForm.Get, &next)
	if err := s.Store.SaveKpopSettings(r.Context(), v.staff, next); err != nil {
		runs, _ := s.Store.SyncRuns(r.Context())
		return s.show(w, r, http.StatusUnprocessableEntity, view.StaffKpopSettings(s.page(v, "Kpopmaxxing"), next, runs, err.Error()))
	}
	return seeOther(w, r, "/staff/kpopmaxxing")
}

func (s *Server) staffKpopSync(w http.ResponseWriter, r *http.Request, _ *visitor) error {
	if s.Kpop != nil {
		if err := s.Kpop.Reload(r.Context()); err != nil {
			return err
		}
	}
	return seeOther(w, r, "/staff/kpopmaxxing")
}

func (s *Server) staffKpopSeasons(w http.ResponseWriter, r *http.Request, v *visitor) error {
	seasons, err := s.Store.ListSeasons(r.Context())
	if err != nil {
		return err
	}
	return s.show(w, r, http.StatusOK, view.StaffKpopSeasons(s.page(v, "Kpopmaxxing seasons"), seasons, ""))
}

func parseDeadline(raw, tz string) (*time.Time, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, nil
	}
	if t, err := time.Parse(time.RFC3339, raw); err == nil {
		u := t.UTC()
		return &u, nil
	}
	loc, err := time.LoadLocation(tz)
	if err != nil {
		loc = time.UTC
	}
	for _, layout := range []string{"2006-01-02T15:04", "2006-01-02 15:04", "2006-01-02"} {
		if t, err := time.ParseInLocation(layout, raw, loc); err == nil {
			u := t.UTC()
			return &u, nil
		}
	}
	return nil, board.Invalid("Invalid deadline date format.")
}

func (s *Server) staffKpopCreateSeason(w http.ResponseWriter, r *http.Request, v *visitor) error {
	if err := r.ParseForm(); err != nil {
		return err
	}
	slug := strings.TrimSpace(r.PostForm.Get("slug"))
	if !kpopSlugPattern.MatchString(slug) {
		return board.Invalid("Season slug must be 1-32 lowercase letters, digits, or hyphens.")
	}
	title := kpopmaxxing.LocalizedText{
		En: strings.TrimSpace(r.PostForm.Get("title_en")),
		Ru: strings.TrimSpace(r.PostForm.Get("title_ru")),
		Ko: strings.TrimSpace(r.PostForm.Get("title_ko")),
	}
	if title.En == "" {
		title.En = slug
	}
	titleRaw, _ := json.Marshal(title)
	tz := strings.TrimSpace(r.PostForm.Get("timezone"))
	if tz == "" {
		tz = "UTC"
	}
	deadline, err := parseDeadline(r.PostForm.Get("deadline_at"), tz)
	if err != nil {
		return err
	}
	minFill, _ := strconv.Atoi(r.PostForm.Get("min_fill"))
	if minFill <= 0 {
		minFill = 85
	}
	avatarOpenUntilPub := checked(r.PostForm, "avatar_open_until_publish")
	var sc kpopmaxxing.SeasonSchema
	if cloneFrom := strings.TrimSpace(r.PostForm.Get("clone_from")); cloneFrom != "" {
		src, err := s.Store.SeasonBySlug(r.Context(), cloneFrom)
		if err != nil {
			return board.Invalid("Source season to clone was not found.")
		}
		sc = kpopmaxxing.CloneSchema(decodeSeasonSchema(src), slug)
		sc.Title = title
		sc.MinFill = minFill
	} else {
		sc = kpopmaxxing.SeasonSchema{Slug: slug, Title: title, Rev: 1, MinFill: minFill}
	}
	schemaRaw, _ := json.Marshal(sc)
	_, err = s.Store.CreateSeason(r.Context(), store.KpopSeason{
		Slug:               slug,
		Title:              titleRaw,
		Status:             "draft",
		DeadlineAt:         deadline,
		Timezone:           tz,
		MinFill:            minFill,
		AvatarOpenUntilPub: avatarOpenUntilPub,
		Schema:             schemaRaw,
	})
	if err != nil {
		seasons, _ := s.Store.ListSeasons(r.Context())
		return s.show(w, r, http.StatusUnprocessableEntity, view.StaffKpopSeasons(s.page(v, "Kpopmaxxing seasons"), seasons, err.Error()))
	}
	return seeOther(w, r, "/staff/kpopmaxxing/seasons")
}

func (s *Server) staffKpopSeasonStatus(w http.ResponseWriter, r *http.Request, _ *visitor) error {
	se, err := s.Store.SeasonBySlug(r.Context(), r.PathValue("slug"))
	if err != nil {
		return err
	}
	status := strings.TrimSpace(r.PostFormValue("status"))
	switch status {
	case "draft", "open", "closed", "archived":
	case "published":
		return board.Invalid("Use the Wrapped tab to freeze and publish a season.")
	default:
		return board.Invalid("Unknown season status.")
	}
	if err := s.Store.SetSeasonStatus(r.Context(), se.ID, status, nil); err != nil {
		return err
	}
	s.kpopCache.clear(se.Slug)
	return seeOther(w, r, "/staff/kpopmaxxing/seasons")
}

func (s *Server) staffKpopFreezeSeason(w http.ResponseWriter, r *http.Request, _ *visitor) error {
	se, err := s.Store.SeasonBySlug(r.Context(), r.PathValue("slug"))
	if err != nil {
		return err
	}
	if r.PostFormValue("action") == "unfreeze" {
		if err := s.Store.DeleteSeasonSnapshot(r.Context(), se.ID); err != nil {
			return err
		}
		s.kpopCache.clear(se.Slug)
		return seeOther(w, r, "/staff/kpopmaxxing/seasons")
	}
	if err := s.freezeSeason(r, se); err != nil {
		return err
	}
	return seeOther(w, r, "/staff/kpopmaxxing/seasons")
}

func (s *Server) freezeSeason(r *http.Request, se store.KpopSeason) error {
	snap, _, err := s.buildSeasonSnapshot(r.Context(), se, "en")
	if err != nil {
		return err
	}
	err = s.Store.FreezeSeasonSnapshot(r.Context(), store.KpopSeasonSnapshot{
		SeasonID:     se.ID,
		RulesVersion: fmt.Sprintf("rev-%d", se.SchemaRev),
		SchemaJSON:   snap.Schema.Raw,
		LayoutJSON:   snap.Layout.Raw,
		WrappedJSON:  snap.Wrapped.Raw,
		DetailsJSON:  snap.Details.Raw,
		CuesJSON:     snap.Cues.Raw,
	})
	if err != nil {
		return err
	}
	// Only published snapshots may enter the public cache.
	s.kpopCache.clear(se.Slug)
	if se.Status == "published" {
		s.kpopCache.set(se.Slug, "en", snap)
	}
	return nil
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

func (s *Server) staffKpopBuilder(w http.ResponseWriter, r *http.Request, v *visitor) error {
	se, err := s.staffSeasonFromQuery(r)
	if err != nil {
		return err
	}
	return s.show(w, r, http.StatusOK, view.StaffKpopBuilder(s.page(v, "Kpopmaxxing builder"), se, prettyJSON(se.Schema), ""))
}

func (s *Server) staffKpopSaveBuilder(w http.ResponseWriter, r *http.Request, v *visitor) error {
	se, err := s.staffSeasonFromQuery(r)
	if err != nil {
		return err
	}
	if err := r.ParseForm(); err != nil {
		return err
	}
	raw := []byte(r.PostForm.Get("schema"))
	var next kpopmaxxing.SeasonSchema
	if err := json.Unmarshal(raw, &next); err != nil {
		return s.show(w, r, http.StatusUnprocessableEntity, view.StaffKpopBuilder(s.page(v, "Kpopmaxxing builder"), se, string(raw), "Invalid JSON: "+err.Error()))
	}
	if err := kpopmaxxing.ValidateSchema(next); err != nil {
		return s.show(w, r, http.StatusUnprocessableEntity, view.StaffKpopBuilder(s.page(v, "Kpopmaxxing builder"), se, string(raw), err.Error()))
	}
	answeredKeys, err := s.Store.AnsweredTextKeys(r.Context(), se.ID)
	if err != nil {
		return err
	}
	prev := decodeSeasonSchema(se)
	answered := kpopmaxxing.ResolveAnsweredSlugs(prev, answeredKeys)
	if err := kpopmaxxing.CanMutate(prev, next, kpopmaxxing.SeasonStatus(se.Status), answered); err != nil {
		if wantsJSON(r) {
			writeJSON(w, r, http.StatusConflict, map[string]string{"error": err.Error()})
			return nil
		}
		return s.show(w, r, http.StatusConflict, view.StaffKpopBuilder(s.page(v, "Kpopmaxxing builder"), se, string(raw), err.Error()))
	}
	next.Rev = se.SchemaRev + 1
	updated, err := json.Marshal(next)
	if err != nil {
		return err
	}
	if _, err := s.Store.UpdateSeasonSchema(r.Context(), se.ID, se.SchemaRev, updated); err != nil {
		if errors.Is(err, board.ErrNotFound) {
			const msg = "Schema was modified elsewhere. Reload and try again."
			if wantsJSON(r) {
				writeJSON(w, r, http.StatusConflict, map[string]string{"error": msg})
				return nil
			}
			return s.show(w, r, http.StatusConflict, view.StaffKpopBuilder(s.page(v, "Kpopmaxxing builder"), se, string(raw), msg))
		}
		return err
	}
	s.kpopCache.clear(se.Slug)
	return seeOther(w, r, "/staff/kpopmaxxing/builder?season="+se.Slug)
}

func (s *Server) staffKpopPreviewLayout(w http.ResponseWriter, r *http.Request, v *visitor) error {
	var sc kpopmaxxing.SeasonSchema
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&sc); err != nil {
		writeJSON(w, r, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return nil
	}
	if err := kpopmaxxing.ValidateSchema(sc); err != nil {
		writeJSON(w, r, http.StatusUnprocessableEntity, map[string]string{"error": err.Error()})
		return nil
	}
	loc := kpopmaxxing.ResolveLocale(sc, v.lang)
	plan, err := kpopmaxxing.BuildLayout(loc, kpopmaxxing.LayoutOptions{Strategy: sc.Layout.Strategy})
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
	ballots, err := s.Store.ListSeasonBallots(r.Context(), se.ID, true)
	if err != nil {
		return err
	}
	return s.show(w, r, http.StatusOK, view.StaffKpopBallots(s.page(v, "Kpopmaxxing ballots"), se, ballots, prettyJSON(se.Curations), ""))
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

func (s *Server) staffKpopSaveCurations(w http.ResponseWriter, r *http.Request, _ *visitor) error {
	se, err := s.staffSeasonFromQuery(r)
	if err != nil {
		return err
	}
	raw := []byte(r.PostFormValue("curations"))
	if !json.Valid(raw) {
		return board.Invalid("Curations must be valid JSON.")
	}
	if err := s.Store.UpdateSeasonCurations(r.Context(), se.ID, raw); err != nil {
		return err
	}
	s.kpopCache.clear(se.Slug)
	return seeOther(w, r, "/staff/kpopmaxxing/ballots?season="+se.Slug)
}

func (s *Server) staffKpopWrapped(w http.ResponseWriter, r *http.Request, v *visitor) error {
	se, err := s.staffSeasonFromQuery(r)
	if err != nil {
		return err
	}
	_, err = s.Store.SeasonSnapshot(r.Context(), se.ID)
	hasSnap := err == nil
	return s.show(w, r, http.StatusOK, view.StaffKpopWrapped(s.page(v, "Kpopmaxxing wrapped"), se, prettyJSON(se.SlidesConfig), hasSnap, ""))
}

func (s *Server) staffKpopSaveWrapped(w http.ResponseWriter, r *http.Request, _ *visitor) error {
	se, err := s.staffSeasonFromQuery(r)
	if err != nil {
		return err
	}
	raw := []byte(r.PostFormValue("slides_config"))
	if !json.Valid(raw) {
		return board.Invalid("Slides configuration must be valid JSON.")
	}
	if err := s.Store.UpdateSeasonSlides(r.Context(), se.ID, raw); err != nil {
		return err
	}
	s.kpopCache.clear(se.Slug)
	return seeOther(w, r, "/staff/kpopmaxxing/wrapped?season="+se.Slug)
}

func (s *Server) staffKpopPublishWrapped(w http.ResponseWriter, r *http.Request, _ *visitor) error {
	se, err := s.staffSeasonFromQuery(r)
	if err != nil {
		return err
	}
	snap, _, err := s.buildSeasonSnapshot(r.Context(), se, "en")
	if err != nil {
		return err
	}
	snapRow := store.KpopSeasonSnapshot{
		SeasonID:     se.ID,
		RulesVersion: fmt.Sprintf("rev-%d", se.SchemaRev),
		SchemaJSON:   snap.Schema.Raw,
		LayoutJSON:   snap.Layout.Raw,
		WrappedJSON:  snap.Wrapped.Raw,
		DetailsJSON:  snap.Details.Raw,
		CuesJSON:     snap.Cues.Raw,
	}
	if _, err := s.Store.PublishSeason(r.Context(), snapRow); err != nil {
		return err
	}
	s.kpopCache.clear(se.Slug)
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
	musicCfg := make(map[string]any)
	if len(se.MusicConfig) > 0 {
		_ = json.Unmarshal(se.MusicConfig, &musicCfg)
	}
	musicCfg["audio_file_id"] = fileID
	musicCfg["audio_url"] = "/media/" + staged.File.SourceName()
	raw, err := json.Marshal(musicCfg)
	if err != nil {
		return err
	}
	if err := s.Store.UpdateSeasonMusic(r.Context(), se.ID, raw); err != nil {
		return err
	}
	s.kpopCache.clear(se.Slug)
	return seeOther(w, r, "/staff/kpopmaxxing/wrapped?season="+se.Slug)
}

func (s *Server) staffKpopCatalog(w http.ResponseWriter, r *http.Request, v *visitor) error {
	artists, err := s.Store.ListKpopArtists(r.Context())
	if err != nil {
		return err
	}
	mvs, err := s.Store.ListKpopMVs(r.Context())
	if err != nil {
		return err
	}
	tracks, err := s.Store.ListKpopTracks(r.Context())
	if err != nil {
		return err
	}
	return s.show(w, r, http.StatusOK, view.StaffKpopCatalog(s.page(v, "Kpopmaxxing catalog"), artists, mvs, tracks, ""))
}

func (s *Server) staffKpopEnrichArtist(w http.ResponseWriter, r *http.Request, _ *visitor) error {
	id, err := strconv.ParseInt(r.PostFormValue("artist_id"), 10, 64)
	if err != nil || id <= 0 {
		return board.Invalid("Invalid artist ID.")
	}
	if s.Kpop != nil {
		s.Kpop.ForceEnrichArtist(id)
	}
	return seeOther(w, r, "/staff/kpopmaxxing/catalog")
}

func (s *Server) staffKpopOverridePlays(w http.ResponseWriter, r *http.Request, _ *visitor) error {
	key := strings.TrimSpace(r.PostFormValue("song_key"))
	plays, err := strconv.ParseInt(strings.TrimSpace(r.PostFormValue("plays")), 10, 64)
	if key == "" || err != nil || plays < 0 {
		return board.Invalid("Enter a valid play count.")
	}
	today := time.Now().UTC().Format(time.DateOnly)
	if err := s.Store.UpdateTrackPlays(r.Context(), store.TrackPlaysUpdate{
		SongKey:        key,
		Plays:          &plays,
		Status:         "ok",
		Source:         "manual",
		Date:           today,
		ManualOverride: true,
	}); err != nil {
		return err
	}
	return seeOther(w, r, "/staff/kpopmaxxing/catalog")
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
