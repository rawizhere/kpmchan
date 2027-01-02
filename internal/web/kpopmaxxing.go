package web

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/a-h/templ"
	"golang.org/x/sync/singleflight"

	"github.com/rawizhere/pabochan/internal/board"
	"github.com/rawizhere/pabochan/internal/kpop"
	"github.com/rawizhere/pabochan/internal/kpopmaxxing"
	"github.com/rawizhere/pabochan/internal/store"
	"github.com/rawizhere/pabochan/internal/web/view"
)

const kpopCookiePrefix = "kpop_edit_"

type kpopSnapshots struct {
	mu      sync.RWMutex
	bySlug  map[string]*kpopmaxxing.SnapshotCache
	flights singleflight.Group
	pending sync.Map // publicID -> one-time recovery secret shown right after creation
}

func newKpopSnapshots() *kpopSnapshots {
	return &kpopSnapshots{bySlug: make(map[string]*kpopmaxxing.SnapshotCache)}
}

func (k *kpopSnapshots) cache(slug string) *kpopmaxxing.SnapshotCache {
	k.mu.RLock()
	c := k.bySlug[slug]
	k.mu.RUnlock()
	if c != nil {
		return c
	}
	k.mu.Lock()
	defer k.mu.Unlock()
	if c = k.bySlug[slug]; c == nil {
		c = &kpopmaxxing.SnapshotCache{}
		k.bySlug[slug] = c
	}
	return c
}

func (k *kpopSnapshots) set(slug string, snap *kpopmaxxing.FrozenSnapshot) {
	k.cache(slug).Store(snap)
}

func (k *kpopSnapshots) get(slug string) *kpopmaxxing.FrozenSnapshot {
	k.mu.RLock()
	c := k.bySlug[slug]
	k.mu.RUnlock()
	if c == nil {
		return nil
	}
	return c.Load()
}

func (k *kpopSnapshots) clear(slug string) {
	k.mu.Lock()
	delete(k.bySlug, slug)
	k.mu.Unlock()
}

func (s *Server) kpopOnly(next handler) handler {
	return func(w http.ResponseWriter, r *http.Request, v *visitor) error {
		if !s.Store.Settings().Kpopmaxxing {
			return board.ErrNotFound
		}
		return next(w, r, v)
	}
}

func (s *Server) kpopHomeCard(ctx context.Context) (templ.Component, error) {
	settings := s.Store.Settings()
	if !settings.Kpopmaxxing || !settings.KpopmaxxingHome {
		return nil, nil
	}
	seasons, err := s.Store.ListSeasons(ctx)
	if err != nil || len(seasons) == 0 {
		return nil, err
	}
	lang := view.LangOf(ctx)
	items := make([]view.KpopSeasonSummary, 0, min(len(seasons), 3))
	for _, se := range seasons {
		if se.Status == "draft" || se.Status == "archived" {
			continue
		}
		ballots, _ := s.Store.ListSeasonBallots(ctx, se.ID, false)
		items = append(items, view.KpopSeasonSummary{
			Slug:        se.Slug,
			Title:       resolveSeasonTitle(se, lang),
			Status:      se.Status,
			BallotCount: len(ballots),
			MinFill:     se.MinFill,
		})
		if len(items) == 3 {
			break
		}
	}
	if len(items) == 0 {
		return nil, nil
	}
	return view.KpopHomeCard(items), nil
}

func resolveSeasonTitle(se store.KpopSeason, lang string) string {
	var t kpopmaxxing.LocalizedText
	if len(se.Title) > 0 && json.Unmarshal(se.Title, &t) == nil {
		if v := t.Resolve(lang); v != "" {
			return v
		}
	}
	return se.Slug
}

func decodeSeasonSchema(se store.KpopSeason) kpopmaxxing.SeasonSchema {
	var sc kpopmaxxing.SeasonSchema
	if len(se.Schema) > 0 {
		_ = json.Unmarshal(se.Schema, &sc)
	}
	if sc.Slug == "" {
		sc.Slug = se.Slug
	}
	if sc.SeasonID == "" {
		sc.SeasonID = strconv.FormatInt(se.ID, 10)
	}
	if sc.Rev <= 0 {
		sc.Rev = se.SchemaRev
	}
	if sc.MinFill <= 0 {
		sc.MinFill = se.MinFill
	}
	return sc
}

func decodeBallotState(raw json.RawMessage) kpopmaxxing.BallotState {
	var st kpopmaxxing.BallotState
	if len(raw) > 0 {
		_ = json.Unmarshal(raw, &st)
	}
	if st.Texts == nil {
		st.Texts = make(map[string]string)
	}
	return st
}

func newPublicID() (string, error) {
	var buf [8]byte
	if _, err := rand.Read(buf[:]); err != nil {
		return "", err
	}
	return hex.EncodeToString(buf[:]), nil
}

func (s *Server) setBallotCookie(w http.ResponseWriter, season, publicID, secret string) {
	http.SetCookie(w, &http.Cookie{
		Name:     kpopCookiePrefix + publicID,
		Value:    secret,
		Path:     "/kpopmaxxing/" + season + "/edit/" + publicID,
		MaxAge:   int((365 * 24 * time.Hour).Seconds()),
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		Secure:   s.Config.BaseURL.Scheme == "https",
	})
}

func (s *Server) canEditBallot(r *http.Request, v *visitor, b store.KpopBallot) bool {
	if v.staff != nil && v.staff.IsAdmin {
		return true
	}
	c, err := r.Cookie(kpopCookiePrefix + b.PublicID)
	if err != nil || c.Value == "" {
		return false
	}
	return kpopmaxxing.VerifyEditSecret(c.Value, b.EditSecretHash)
}

func (s *Server) kpopCatalogLookup() kpopmaxxing.CatalogLookup {
	if s.Kpop == nil {
		return nil
	}
	return kpop.NewCatalogAdapter(s.Kpop.Catalog())
}

func (s *Server) buildSeasonSnapshot(ctx context.Context, se store.KpopSeason, lang string) (*kpopmaxxing.FrozenSnapshot, kpopmaxxing.DetailsView, error) {
	sc := decodeSeasonSchema(se)
	if lang == "" {
		lang = "en"
	}
	loc := kpopmaxxing.ResolveLocale(sc, lang)
	var layoutPlan kpopmaxxing.LayoutPlan
	var err error
	if s.KpopLayouts != nil {
		layoutPlan, err = s.KpopLayouts.GetOrBuild(loc, kpopmaxxing.LayoutOptions{Strategy: sc.Layout.Strategy})
	} else {
		layoutPlan, err = kpopmaxxing.BuildLayout(loc, kpopmaxxing.LayoutOptions{Strategy: sc.Layout.Strategy})
	}
	if err != nil {
		return nil, kpopmaxxing.DetailsView{}, err
	}
	rows, err := s.Store.ListSeasonBallots(ctx, se.ID, false)
	if err != nil {
		return nil, kpopmaxxing.DetailsView{}, err
	}
	ballots := make([]kpopmaxxing.Ballot, 0, len(rows))
	for _, r := range rows {
		ballots = append(ballots, kpopmaxxing.Ballot{
			ID:       r.PublicID,
			State:    decodeBallotState(r.State),
			Excluded: r.Excluded,
		})
	}
	var cur kpopmaxxing.CurationConfig
	if len(se.Curations) > 0 {
		_ = json.Unmarshal(se.Curations, &cur)
	}
	wrapped, err := kpopmaxxing.ComputeWrapped(sc, ballots, s.kpopCatalogLookup(), cur)
	if err != nil {
		return nil, kpopmaxxing.DetailsView{}, err
	}
	details := kpopmaxxing.BuildDetails(sc, wrapped)
	var slidesCfg kpopmaxxing.SlidesConfig
	if len(se.SlidesConfig) > 0 {
		_ = json.Unmarshal(se.SlidesConfig, &slidesCfg)
	}
	deck, err := kpopmaxxing.BuildDeck(sc, wrapped, slidesCfg)
	if err != nil {
		return nil, kpopmaxxing.DetailsView{}, err
	}
	cues := kpopmaxxing.BuildCues(deck)
	snap, err := kpopmaxxing.BuildFrozenSnapshot(sc, layoutPlan, wrapped, details, deck, cues)
	return snap, details, err
}

func (s *Server) kpopSeasons(w http.ResponseWriter, r *http.Request, v *visitor) error {
	seasons, err := s.Store.ListSeasons(r.Context())
	if err != nil {
		return err
	}
	items := make([]view.KpopSeasonSummary, 0, len(seasons))
	for _, se := range seasons {
		if se.Status == "draft" && (v.staff == nil || !v.staff.IsAdmin) {
			continue
		}
		ballots, _ := s.Store.ListSeasonBallots(r.Context(), se.ID, false)
		items = append(items, view.KpopSeasonSummary{
			Slug:        se.Slug,
			Title:       resolveSeasonTitle(se, v.lang),
			Status:      se.Status,
			BallotCount: len(ballots),
			MinFill:     se.MinFill,
		})
	}
	p := s.page(v, view.Translate(v.lang, "Kpopmaxxing"))
	p.Current = "kpopmaxxing"
	return s.show(w, r, http.StatusOK, view.KpopSeasons(p, items))
}

func (s *Server) kpopSeason(w http.ResponseWriter, r *http.Request, v *visitor) error {
	se, err := s.Store.SeasonBySlug(r.Context(), r.PathValue("season"))
	if err != nil {
		return err
	}
	if se.Status == "draft" && (v.staff == nil || !v.staff.IsAdmin) {
		return board.ErrNotFound
	}
	sc := decodeSeasonSchema(se)
	rows, err := s.Store.ListSeasonBallots(r.Context(), se.ID, false)
	if err != nil {
		return err
	}
	summaries := make([]view.KpopBallotSummary, 0, len(rows))
	for _, row := range rows {
		st := decodeBallotState(row.State)
		summaries = append(summaries, view.KpopBallotSummary{
			PublicID:    row.PublicID,
			AuthorNick:  row.AuthorNick,
			FillPercent: kpopmaxxing.ComputeFillPercent(sc, st),
			Excluded:    row.Excluded,
		})
	}
	p := s.page(v, resolveSeasonTitle(se, v.lang))
	p.Current = "kpopmaxxing"
	return s.show(w, r, http.StatusOK, view.KpopSeasonPage(p, view.KpopSeasonSummary{
		Slug:        se.Slug,
		Title:       resolveSeasonTitle(se, v.lang),
		Status:      se.Status,
		BallotCount: len(rows),
		MinFill:     se.MinFill,
	}, summaries, ""))
}

func (s *Server) kpopCreateBallot(w http.ResponseWriter, r *http.Request, _ *visitor) error {
	se, err := s.Store.SeasonBySlug(r.Context(), r.PathValue("season"))
	if err != nil {
		return err
	}
	if se.Status != "open" {
		return board.Invalid("This season is not open for new ballots.")
	}
	if err := r.ParseForm(); err != nil {
		return err
	}
	nick := strings.TrimSpace(r.PostForm.Get("author_nick"))
	if nick == "" {
		return board.Invalid("Enter a nickname.")
	}
	if len(nick) > 64 {
		nick = nick[:64]
	}
	pubID, err := newPublicID()
	if err != nil {
		return err
	}
	secret, hash, err := kpopmaxxing.GenerateEditSecret()
	if err != nil {
		return err
	}
	state := kpopmaxxing.BallotState{Texts: map[string]string{"avatar-cap": nick}}
	rawState, err := json.Marshal(state)
	if err != nil {
		return err
	}
	_, err = s.Store.CreateBallot(r.Context(), store.KpopBallot{
		SeasonID:       se.ID,
		PublicID:       pubID,
		EditSecretHash: hash,
		AuthorNick:     nick,
		Version:        1,
		State:          rawState,
		StateHash:      kpopmaxxing.StateHash(state),
	})
	if err != nil {
		return err
	}
	s.kpopCache.pending.Store(pubID, secret)
	s.setBallotCookie(w, se.Slug, pubID, secret)
	return seeOther(w, r, "/kpopmaxxing/"+se.Slug+"/edit/"+pubID)
}

func (s *Server) kpopRecoverBallot(w http.ResponseWriter, r *http.Request, _ *visitor) error {
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("Cache-Control", "private, no-store")
	season := r.PathValue("season")
	secret := r.PathValue("secret")
	if secret == "" {
		return board.ErrNotFound
	}
	sum := sha256.Sum256([]byte(secret))
	b, err := s.Store.BallotBySecretHash(r.Context(), sum[:])
	if err != nil {
		return board.ErrNotFound
	}
	if !kpopmaxxing.VerifyEditSecret(secret, b.EditSecretHash) {
		return board.ErrNotFound
	}
	se, err := s.Store.SeasonByID(r.Context(), b.SeasonID)
	if err != nil || se.Slug != season {
		return board.ErrNotFound
	}
	s.setBallotCookie(w, se.Slug, b.PublicID, secret)
	return seeOther(w, r, "/kpopmaxxing/"+se.Slug+"/edit/"+b.PublicID)
}

func (s *Server) kpopEditBallot(w http.ResponseWriter, r *http.Request, v *visitor) error {
	w.Header().Set("Cache-Control", "private, no-store")
	se, err := s.Store.SeasonBySlug(r.Context(), r.PathValue("season"))
	if err != nil {
		return err
	}
	b, err := s.Store.BallotByPublicID(r.Context(), r.PathValue("public_id"))
	if err != nil || b.SeasonID != se.ID {
		return board.ErrNotFound
	}
	if !s.canEditBallot(r, v, b) {
		return board.ErrForbidden
	}
	sc := decodeSeasonSchema(se)
	loc := kpopmaxxing.ResolveLocale(sc, v.lang)
	st := decodeBallotState(b.State)
	var recoveryURL string
	if raw, ok := s.kpopCache.pending.LoadAndDelete(b.PublicID); ok {
		if sec, ok := raw.(string); ok && sec != "" {
			recoveryURL = s.site.BaseURL + "/kpopmaxxing/" + se.Slug + "/edit/s/" + sec
		}
	}
	p := s.page(v, resolveSeasonTitle(se, v.lang))
	p.Current = "kpopmaxxing"
	return s.show(w, r, http.StatusOK, view.KpopEditor(p, view.KpopEditorData{
		SeasonSlug:   se.Slug,
		SeasonTitle:  resolveSeasonTitle(se, v.lang),
		SeasonStatus: se.Status,
		PublicID:     b.PublicID,
		AuthorNick:   b.AuthorNick,
		Version:      b.Version,
		Theme:        st.Theme,
		Texts:        st.Texts,
		Themes:       sc.Themes,
		Categories:   loc.Categories,
		RecoveryURL:  recoveryURL,
		ReadOnly:     se.Status != "open" && (v.staff == nil || !v.staff.IsAdmin),
	}))
}

func (s *Server) kpopSaveBallot(w http.ResponseWriter, r *http.Request, v *visitor) error {
	se, err := s.Store.SeasonBySlug(r.Context(), r.PathValue("season"))
	if err != nil {
		return err
	}
	b, err := s.Store.BallotByPublicID(r.Context(), r.PathValue("public_id"))
	if err != nil || b.SeasonID != se.ID {
		return board.ErrNotFound
	}
	if !s.canEditBallot(r, v, b) {
		return board.ErrForbidden
	}
	if se.Status != "open" && (v.staff == nil || !v.staff.IsAdmin) {
		return board.Invalid("This season is closed for editing.")
	}
	isJSON := strings.HasPrefix(strings.ToLower(r.Header.Get("Content-Type")), "application/json")
	var reqVersion int
	var state kpopmaxxing.BallotState
	if isJSON {
		var payload struct {
			Version int                     `json:"version"`
			State   kpopmaxxing.BallotState `json:"state"`
		}
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
			return board.Invalid("Invalid JSON payload.")
		}
		reqVersion = payload.Version
		state = payload.State
		if state.Texts == nil {
			state.Texts = make(map[string]string)
		}
	} else {
		if err := r.ParseForm(); err != nil {
			return err
		}
		reqVersion, _ = strconv.Atoi(r.PostForm.Get("version"))
		state = decodeBallotState(b.State)
		state.Theme = strings.TrimSpace(r.PostForm.Get("theme"))
		for k, vals := range r.PostForm {
			if k == "version" || k == "theme" || len(vals) == 0 {
				continue
			}
			state.Texts[k] = strings.TrimSpace(vals[0])
		}
	}
	nick := kpopmaxxing.Author(state)
	if nick == "" {
		nick = b.AuthorNick
	}
	rawState, err := json.Marshal(state)
	if err != nil {
		return err
	}
	hash := kpopmaxxing.StateHash(state)
	newVer, changed, err := s.Store.SaveBallotState(r.Context(), b.ID, reqVersion, nick, rawState, hash)
	if errors.Is(err, store.ErrBallotConflict) {
		if isJSON || wantsJSON(r) {
			writeJSON(w, r, http.StatusConflict, map[string]string{"error": "Ballot was modified elsewhere. Reload to continue."})
			return nil
		}
		w.WriteHeader(http.StatusConflict)
		return nil
	}
	if err != nil {
		return err
	}
	if isJSON || wantsJSON(r) {
		writeJSON(w, r, http.StatusOK, map[string]any{"version": newVer, "changed": changed})
		return nil
	}
	return seeOther(w, r, "/kpopmaxxing/"+se.Slug+"/edit/"+b.PublicID)
}

func (s *Server) kpopUploadPoster(w http.ResponseWriter, r *http.Request, v *visitor) error {
	se, err := s.Store.SeasonBySlug(r.Context(), r.PathValue("season"))
	if err != nil {
		return err
	}
	b, err := s.Store.BallotByPublicID(r.Context(), r.PathValue("public_id"))
	if err != nil || b.SeasonID != se.ID {
		return board.ErrNotFound
	}
	if !s.canEditBallot(r, v, b) {
		return board.ErrForbidden
	}
	data, err := io.ReadAll(io.LimitReader(r.Body, kpopmaxxing.MaxPosterBytes+1))
	if err != nil {
		return err
	}
	if _, _, err := kpopmaxxing.ValidatePosterWebP(data); err != nil {
		return board.Invalid(err.Error())
	}
	staged, err := s.Library.Stage(r.Context(), bytes.NewReader(data), "poster.webp", s.Store.Settings())
	if err != nil {
		return err
	}
	defer staged.Discard()
	fileID, err := s.Store.SaveFile(r.Context(), staged.File, staged.Keep)
	if err != nil {
		return err
	}
	posterVer, err := s.Store.SaveBallotPoster(r.Context(), b.ID, &fileID)
	if err != nil {
		return err
	}
	writeJSON(w, r, http.StatusOK, map[string]any{"file_id": fileID, "poster_version": posterVer})
	return nil
}

func (s *Server) kpopUploadSlotFile(w http.ResponseWriter, r *http.Request, v *visitor) error {
	se, err := s.Store.SeasonBySlug(r.Context(), r.PathValue("season"))
	if err != nil {
		return err
	}
	b, err := s.Store.BallotByPublicID(r.Context(), r.PathValue("public_id"))
	if err != nil || b.SeasonID != se.ID {
		return board.ErrNotFound
	}
	if !s.canEditBallot(r, v, b) {
		return board.ErrForbidden
	}
	slot := strings.TrimSpace(r.PathValue("slot"))
	if slot == "" || len(slot) > 64 {
		return board.Invalid("Invalid slot name.")
	}
	if err := s.readUpload(w, r); err != nil {
		return err
	}
	defer func() { _ = r.MultipartForm.RemoveAll() }()
	files := r.MultipartForm.File["file"]
	if len(files) == 0 {
		return board.Invalid("Missing file upload.")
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
	fileID, err := s.Store.SaveFile(r.Context(), staged.File, staged.Keep)
	if err != nil {
		return err
	}
	if err := s.Store.PutBallotFile(r.Context(), b.ID, slot, fileID, ""); err != nil {
		return err
	}
	writeJSON(w, r, http.StatusOK, map[string]any{"slot": slot, "file_id": fileID, "url": "/media/" + staged.File.SourceName()})
	return nil
}

func (s *Server) kpopWrapped(w http.ResponseWriter, r *http.Request, v *visitor) error {
	se, err := s.Store.SeasonBySlug(r.Context(), r.PathValue("season"))
	if err != nil {
		return err
	}
	if se.Status != "published" && (v.staff == nil || !v.staff.IsAdmin) {
		return board.ErrNotFound
	}
	p := s.page(v, resolveSeasonTitle(se, v.lang))
	p.Current = "kpopmaxxing"
	return s.show(w, r, http.StatusOK, view.KpopWrappedPage(p, se.Slug, resolveSeasonTitle(se, v.lang)))
}

func (s *Server) kpopArtifact(kind string) handler {
	return func(w http.ResponseWriter, r *http.Request, v *visitor) error {
		slug := r.PathValue("season")
		// Hot path for published seasons: serve pre-gzipped bytes directly from RAM with 0 DB queries.
		if snap := s.kpopCache.get(slug); snap != nil {
			serveGzipArtifact(w, r, pickArtifact(snap, kind), true)
			return nil
		}
		se, err := s.Store.SeasonBySlug(r.Context(), slug)
		if err != nil {
			return err
		}
		if se.Status == "published" {
			if row, err := s.Store.SeasonSnapshot(r.Context(), se.ID); err == nil {
				if snap, err := snapshotFromRow(se, row); err == nil {
					s.kpopCache.set(se.Slug, snap)
					serveGzipArtifact(w, r, pickArtifact(snap, kind), true)
					return nil
				}
			}
		}
		if se.Status != "published" && (v.staff == nil || !v.staff.IsAdmin) {
			return board.ErrNotFound
		}
		res, err, _ := s.kpopCache.flights.Do(slug, func() (any, error) {
			snap, _, err := s.buildSeasonSnapshot(r.Context(), se, v.lang)
			return snap, err
		})
		if err != nil {
			return err
		}
		snap := res.(*kpopmaxxing.FrozenSnapshot)
		if se.Status == "published" {
			s.kpopCache.set(slug, snap)
			serveGzipArtifact(w, r, pickArtifact(snap, kind), true)
			return nil
		}
		serveGzipArtifact(w, r, pickArtifact(snap, kind), false)
		return nil
	}
}

func pickArtifact(snap *kpopmaxxing.FrozenSnapshot, kind string) kpopmaxxing.GzipArtifact {
	switch kind {
	case "wrapped":
		return snap.Wrapped
	case "deck":
		return snap.Deck
	case "details":
		return snap.Details
	case "layout":
		return snap.Layout
	case "cues":
		return snap.Cues
	default:
		return snap.Schema
	}
}

func snapshotFromRow(se store.KpopSeason, row store.KpopSeasonSnapshot) (*kpopmaxxing.FrozenSnapshot, error) {
	var sc kpopmaxxing.SeasonSchema
	var layout kpopmaxxing.LayoutPlan
	var wrapped kpopmaxxing.WrappedResult
	var details kpopmaxxing.DetailsView
	var cues kpopmaxxing.CueSheet
	var slidesCfg kpopmaxxing.SlidesConfig
	_ = json.Unmarshal(row.SchemaJSON, &sc)
	_ = json.Unmarshal(row.LayoutJSON, &layout)
	_ = json.Unmarshal(row.WrappedJSON, &wrapped)
	_ = json.Unmarshal(row.DetailsJSON, &details)
	_ = json.Unmarshal(row.CuesJSON, &cues)
	if len(se.SlidesConfig) > 0 {
		_ = json.Unmarshal(se.SlidesConfig, &slidesCfg)
	}
	sc.Slug = se.Slug
	sc.Rev = se.SchemaRev
	deck, err := kpopmaxxing.BuildDeck(sc, wrapped, slidesCfg)
	if err != nil {
		return nil, err
	}
	return kpopmaxxing.BuildFrozenSnapshot(sc, layout, wrapped, details, deck, cues)
}

func serveGzipArtifact(w http.ResponseWriter, r *http.Request, art kpopmaxxing.GzipArtifact, immutable bool) {
	h := w.Header()
	h.Set("Content-Type", "application/json; charset=utf-8")
	if art.ETag != "" {
		h.Set("ETag", art.ETag)
		if r.Header.Get("If-None-Match") == art.ETag {
			w.WriteHeader(http.StatusNotModified)
			return
		}
	}
	if immutable {
		h.Set("Cache-Control", "public, max-age=31536000, immutable")
	} else {
		h.Set("Cache-Control", "private, no-store")
	}
	if strings.Contains(r.Header.Get("Accept-Encoding"), "gzip") && len(art.Gzip) > 0 {
		h.Set("Content-Encoding", "gzip")
		h.Set("Vary", "Accept-Encoding")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(art.Gzip)
		return
	}
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(art.Raw)
}

func (s *Server) kpopDetails(w http.ResponseWriter, r *http.Request, v *visitor) error {
	se, err := s.Store.SeasonBySlug(r.Context(), r.PathValue("season"))
	if err != nil {
		return err
	}
	if se.Status != "published" && (v.staff == nil || !v.staff.IsAdmin) {
		return board.ErrNotFound
	}
	var details kpopmaxxing.DetailsView
	if snap := s.kpopCache.get(se.Slug); snap != nil {
		_ = json.Unmarshal(snap.Details.Raw, &details)
	} else if row, err := s.Store.SeasonSnapshot(r.Context(), se.ID); err == nil {
		_ = json.Unmarshal(row.DetailsJSON, &details)
	} else {
		_, details, err = s.buildSeasonSnapshot(r.Context(), se, v.lang)
		if err != nil {
			return err
		}
	}
	q := r.URL.Query()
	gen, _ := strconv.Atoi(q.Get("gen"))
	filter := view.KpopDetailsFilter{
		Voter:  strings.TrimSpace(q.Get("voter")),
		Artist: strings.TrimSpace(q.Get("artist")),
		Idol:   strings.TrimSpace(q.Get("idol")),
		Gen:    gen,
		Query:  strings.TrimSpace(q.Get("q")),
	}
	filtered := filterDetails(details, filter)
	p := s.page(v, resolveSeasonTitle(se, v.lang))
	p.Current = "kpopmaxxing"
	return s.show(w, r, http.StatusOK, view.KpopDetailsPage(p, se.Slug, resolveSeasonTitle(se, v.lang), filtered, filter))
}

func filterDetails(d kpopmaxxing.DetailsView, f view.KpopDetailsFilter) kpopmaxxing.DetailsView {
	if f.Voter == "" && f.Artist == "" && f.Idol == "" && f.Gen <= 0 && f.Query == "" {
		return d
	}
	lq := strings.ToLower(f.Query)
	lv := strings.ToLower(f.Voter)
	la := strings.ToLower(f.Artist)
	li := strings.ToLower(f.Idol)
	out := d
	out.Groups = make([]kpopmaxxing.DetailsGroup, 0, len(d.Groups))
	for _, g := range d.Groups {
		ng := kpopmaxxing.DetailsGroup{Key: g.Key, Title: g.Title}
		for _, nm := range g.Nominations {
			nnm := nm
			nnm.Top = make([]kpopmaxxing.RankedEntry, 0, len(nm.Top))
			for _, e := range nm.Top {
				if f.Gen > 0 && e.Gen != f.Gen {
					continue
				}
				if la != "" && !strings.Contains(strings.ToLower(e.Artist+" "+e.Group+" "+e.Name), la) {
					continue
				}
				if li != "" && !strings.Contains(strings.ToLower(e.Stage+" "+e.Name), li) {
					continue
				}
				if lq != "" && !strings.Contains(strings.ToLower(e.Name+" "+e.Artist+" "+e.Stage+" "+e.Group), lq) {
					continue
				}
				if lv != "" {
					found := false
					for _, vr := range e.Voters {
						if strings.EqualFold(vr.Nick, f.Voter) {
							found = true
							break
						}
					}
					if !found {
						continue
					}
				}
				nnm.Top = append(nnm.Top, e)
			}
			ng.Nominations = append(ng.Nominations, nnm)
		}
		out.Groups = append(out.Groups, ng)
	}
	return out
}

func (s *Server) kpopSearch(w http.ResponseWriter, r *http.Request, _ *visitor) error {
	if s.Kpop == nil {
		writeJSON(w, r, http.StatusOK, []kpop.SearchHit{})
		return nil
	}
	cat := s.Kpop.Catalog()
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	kind := r.URL.Query().Get("kind")
	const limit = 15
	var hits []kpop.SearchHit
	switch kind {
	case "idol":
		hits = cat.SearchIdols(q, limit)
	case "mv":
		hits = cat.SearchMVs(q, limit)
	case "agency":
		hits = cat.SearchAgencies(q, limit)
	default:
		hits = cat.SearchArtists(q, limit)
	}
	if hits == nil {
		hits = []kpop.SearchHit{}
	}
	writeJSON(w, r, http.StatusOK, hits)
	return nil
}

// kpopLegacyRedirect is strictly read-only and never grants edit permissions.
func (s *Server) kpopLegacyRedirect(w http.ResponseWriter, r *http.Request, _ *visitor) error {
	legacyID := r.PathValue("legacy_id")
	if legacyID == "" {
		return board.ErrNotFound
	}
	b, err := s.Store.BallotByLegacyID(r.Context(), legacyID)
	if err != nil {
		return board.ErrNotFound
	}
	http.Redirect(w, r, "/kpopmaxxing/2026#b-"+b.PublicID, http.StatusFound)
	return nil
}

func (s *Server) kpopQueueMVs(w http.ResponseWriter, r *http.Request, _ *visitor) error {
	if !s.Store.Settings().Rooms || s.Rooms == nil {
		return board.Invalid("Rooms are currently disabled.")
	}
	se, err := s.Store.SeasonBySlug(r.Context(), r.PathValue("season"))
	if err != nil {
		return err
	}
	if se.Status != "published" {
		return board.Invalid("Only published seasons can queue winning MVs.")
	}
	// Redirect to rooms with a confirmation; actual YouTube lookup happens inside rooms UI when a host picks a room.
	return seeOther(w, r, "/rooms/")
}
