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

const (
	kpopCookiePrefix   = "kpop_edit_"
	kpopConflictErrMsg = "This ballot was modified elsewhere. Reload to get the latest version."
	kpopRecoveryTTL    = 5 * time.Minute
	kpopRecoveryMax    = 1000
	kpopMaxJSONBytes   = 256 << 10
	kpopMaxFieldRunes  = 200
)

type kpopSnapshots struct {
	mu      sync.RWMutex
	bySlug  map[string]*kpopmaxxing.SnapshotCache
	flights singleflight.Group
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

func kpopCacheKey(slug, lang string) string {
	if lang == "" {
		lang = "en"
	}
	return slug + ":" + lang
}

func (k *kpopSnapshots) set(slug, lang string, snap *kpopmaxxing.FrozenSnapshot) {
	k.cache(kpopCacheKey(slug, lang)).Store(snap)
}

func (k *kpopSnapshots) get(slug, lang string) *kpopmaxxing.FrozenSnapshot {
	k.mu.RLock()
	c := k.bySlug[kpopCacheKey(slug, lang)]
	k.mu.RUnlock()
	if c == nil {
		return nil
	}
	return c.Load()
}

func (k *kpopSnapshots) clear(slug string) {
	k.mu.Lock()
	delete(k.bySlug, slug)
	delete(k.bySlug, slug+":en")
	delete(k.bySlug, slug+":ru")
	delete(k.bySlug, slug+":ko")
	k.mu.Unlock()
}

type kpopRecoveryEntry struct {
	secret    string
	createdAt time.Time
}

type kpopRecoveryStore struct {
	mu      sync.Mutex
	secrets map[string]kpopRecoveryEntry
}

func newKpopRecoveryStore() *kpopRecoveryStore {
	return &kpopRecoveryStore{secrets: make(map[string]kpopRecoveryEntry)}
}

func (rs *kpopRecoveryStore) evictLocked(now time.Time) {
	for id, e := range rs.secrets {
		if now.Sub(e.createdAt) >= kpopRecoveryTTL {
			delete(rs.secrets, id)
		}
	}
}

func (rs *kpopRecoveryStore) set(publicID, secret string) {
	now := time.Now()
	rs.mu.Lock()
	defer rs.mu.Unlock()
	rs.evictLocked(now)
	if _, exists := rs.secrets[publicID]; !exists && len(rs.secrets) >= kpopRecoveryMax {
		var oldestID string
		var oldestAt time.Time
		for id, e := range rs.secrets {
			if oldestID == "" || e.createdAt.Before(oldestAt) {
				oldestID, oldestAt = id, e.createdAt
			}
		}
		if oldestID != "" {
			delete(rs.secrets, oldestID)
		}
	}
	rs.secrets[publicID] = kpopRecoveryEntry{secret: secret, createdAt: now}
}

func (rs *kpopRecoveryStore) take(publicID string) (string, bool) {
	now := time.Now()
	rs.mu.Lock()
	defer rs.mu.Unlock()
	rs.evictLocked(now)
	e, ok := rs.secrets[publicID]
	if !ok {
		return "", false
	}
	delete(rs.secrets, publicID)
	return e.secret, true
}

func isAdmin(v *visitor) bool {
	return v.staff != nil && v.staff.IsAdmin
}

func seasonPastDeadline(se store.KpopSeason, now time.Time) bool {
	return se.DeadlineAt != nil && !now.Before(*se.DeadlineAt)
}

func canEditBallotFields(se store.KpopSeason, v *visitor, now time.Time) bool {
	if isAdmin(v) {
		return true
	}
	return se.Status == "open" && !seasonPastDeadline(se, now)
}

func canEditAvatarOnly(se store.KpopSeason, v *visitor, now time.Time) bool {
	if isAdmin(v) || !se.AvatarOpenUntilPub {
		return false
	}
	if se.Status == "draft" || se.Status == "published" || se.Status == "archived" {
		return false
	}
	return se.Status == "closed" || seasonPastDeadline(se, now)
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
	seasons, err := s.Store.ListSeasonSummaries(ctx, false, 3)
	if err != nil || len(seasons) == 0 {
		return nil, err
	}
	lang := view.LangOf(ctx)
	items := make([]view.KpopSeasonSummary, 0, len(seasons))
	for _, se := range seasons {
		if se.Status == "draft" || se.Status == "archived" {
			continue
		}
		items = append(items, view.KpopSeasonSummary{
			Slug:        se.Slug,
			Title:       resolveSeasonTitle(se.KpopSeason, lang),
			Status:      se.Status,
			BallotCount: se.BallotCount,
			MinFill:     se.MinFill,
			Rev:         se.SchemaRev,
		})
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
	if isAdmin(v) {
		return true
	}
	c, err := r.Cookie(kpopCookiePrefix + b.PublicID)
	if err != nil || c.Value == "" {
		return false
	}
	return kpopmaxxing.VerifyEditSecret(c.Value, b.EditSecretHash)
}

func (s *Server) loadEditableBallot(r *http.Request, v *visitor) (store.KpopSeason, store.KpopBallot, error) {
	se, err := s.Store.SeasonBySlug(r.Context(), r.PathValue("season"))
	if err != nil {
		return store.KpopSeason{}, store.KpopBallot{}, err
	}
	b, err := s.Store.BallotByPublicID(r.Context(), r.PathValue("public_id"))
	if err != nil || b.SeasonID != se.ID {
		return store.KpopSeason{}, store.KpopBallot{}, board.ErrNotFound
	}
	if !s.canEditBallot(r, v, b) {
		return store.KpopSeason{}, store.KpopBallot{}, board.ErrForbidden
	}
	return se, b, nil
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
	filesByBallot, _ := s.Store.ListSeasonBallotFiles(ctx, se.ID)
	ballots := make([]kpopmaxxing.Ballot, 0, len(rows))
	for _, r := range rows {
		var imgs map[string]string
		if files := filesByBallot[r.ID]; len(files) > 0 {
			imgs = make(map[string]string, len(files)*2)
			for _, f := range files {
				if f.SrcURL != "" {
					imgs[f.Slot] = f.SrcURL
					imgs[f.Slot+"-img"] = f.SrcURL
				}
			}
		}
		ballots = append(ballots, kpopmaxxing.Ballot{
			ID:       r.PublicID,
			State:    decodeBallotState(r.State),
			Images:   imgs,
			Excluded: r.Excluded,
		})
	}
	var cur kpopmaxxing.CurationConfig
	if len(se.Curations) > 0 {
		_ = json.Unmarshal(se.Curations, &cur)
	}
	var cat kpopmaxxing.CatalogLookup
	if s.Kpop != nil {
		matches, _ := s.Store.ListSeasonMatches(ctx, se.ID)
		cat = kpop.NewCatalogAdapterWithMatches(s.Kpop.Catalog(), matches)
	}
	wrapped, err := kpopmaxxing.ComputeWrapped(sc, ballots, cat, cur)
	if err != nil {
		return nil, kpopmaxxing.DetailsView{}, err
	}
	details := kpopmaxxing.BuildDetails(sc, wrapped)
	var slidesCfg kpopmaxxing.SlidesConfig
	if len(se.SlidesConfig) > 0 {
		_ = json.Unmarshal(se.SlidesConfig, &slidesCfg)
	}
	deck, err := kpopmaxxing.BuildDeck(sc, wrapped, slidesCfg, lang)
	if err != nil {
		return nil, kpopmaxxing.DetailsView{}, err
	}
	var musicCfg kpopmaxxing.MusicConfig
	if len(se.MusicConfig) > 0 {
		_ = json.Unmarshal(se.MusicConfig, &musicCfg)
	}
	deck.Music = musicCfg
	cues := kpopmaxxing.BuildCues(deck)
	snap, err := kpopmaxxing.BuildFrozenSnapshot(sc, layoutPlan, wrapped, details, deck, cues)
	return snap, details, err
}

func (s *Server) kpopSeasons(w http.ResponseWriter, r *http.Request, v *visitor) error {
	seasons, err := s.Store.ListSeasonSummaries(r.Context(), isAdmin(v), 0)
	if err != nil {
		return err
	}
	items := make([]view.KpopSeasonSummary, 0, len(seasons))
	for _, se := range seasons {
		items = append(items, view.KpopSeasonSummary{
			Slug:        se.Slug,
			Title:       resolveSeasonTitle(se.KpopSeason, v.lang),
			Status:      se.Status,
			BallotCount: se.BallotCount,
			MinFill:     se.MinFill,
			Rev:         se.SchemaRev,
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
	if se.Status == "draft" && !isAdmin(v) {
		return board.ErrNotFound
	}
	sc := decodeSeasonSchema(se)
	rows, err := s.Store.ListSeasonBallots(r.Context(), se.ID, false)
	if err != nil {
		return err
	}
	var posterIDs []int64
	for _, row := range rows {
		if row.PosterFileID != nil && *row.PosterFileID > 0 {
			posterIDs = append(posterIDs, *row.PosterFileID)
		}
	}
	fileNames, _ := s.Store.FileNamesByIDs(r.Context(), posterIDs)
	summaries := make([]view.KpopBallotSummary, 0, len(rows))
	for _, row := range rows {
		st := decodeBallotState(row.State)
		var posterPath string
		if row.PosterFileID != nil {
			if name := fileNames[*row.PosterFileID]; name != "" {
				posterPath = "/media/" + name
			}
		}
		summaries = append(summaries, view.KpopBallotSummary{
			PublicID:    row.PublicID,
			AuthorNick:  row.AuthorNick,
			FillPercent: kpopmaxxing.ComputeFillPercent(sc, st),
			PosterPath:  posterPath,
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
		Rev:         se.SchemaRev,
	}, summaries, ""))
}

func truncateRunes(s string, maxLen int) string {
	if r := []rune(s); len(r) > maxLen {
		return string(r[:maxLen])
	}
	return s
}

func (s *Server) kpopCreateBallot(w http.ResponseWriter, r *http.Request, v *visitor) error {
	if err := s.Store.CheckBan(r.Context(), v.actor, ""); err != nil {
		return err
	}
	se, err := s.Store.SeasonBySlug(r.Context(), r.PathValue("season"))
	if err != nil {
		return err
	}
	if se.Status != "open" || seasonPastDeadline(se, time.Now().UTC()) {
		return board.Invalid("This season is not open for new ballots.")
	}
	if err := r.ParseForm(); err != nil {
		return err
	}
	nick := truncateRunes(strings.TrimSpace(r.PostForm.Get("author_nick")), 64)
	if nick == "" {
		return board.Invalid("Enter a nickname.")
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
	s.kpopRecovery.set(pubID, secret)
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

func (s *Server) buildEditorData(ctx context.Context, se store.KpopSeason, b store.KpopBallot, v *visitor, recoveryURL, errMsg string) view.KpopEditorData {
	now := time.Now().UTC()
	sc := decodeSeasonSchema(se)
	loc := kpopmaxxing.ResolveLocale(sc, v.lang)
	st := decodeBallotState(b.State)
	slotFiles := make(map[string]string)
	if rows, err := s.Store.ListBallotFiles(ctx, b.ID); err == nil {
		for _, f := range rows {
			if f.SrcURL != "" {
				slotFiles[f.Slot] = f.SrcURL
			}
		}
	}
	var posterPath string
	if b.PosterFileID != nil && *b.PosterFileID > 0 {
		if names, err := s.Store.FileNamesByIDs(ctx, []int64{*b.PosterFileID}); err == nil {
			if name := names[*b.PosterFileID]; name != "" {
				posterPath = "/media/" + name
			}
		}
	}
	fullEdit := canEditBallotFields(se, v, now)
	avatarOnly := canEditAvatarOnly(se, v, now)
	fillItems := kpopmaxxing.FillItems(sc)
	filledSlots := 0
	for _, group := range fillItems {
		allFilled := true
		for _, field := range group {
			if strings.TrimSpace(st.Texts[field]) == "" {
				allFilled = false
				break
			}
		}
		if allFilled {
			filledSlots++
		}
	}
	return view.KpopEditorData{
		SeasonSlug:   se.Slug,
		SeasonTitle:  resolveSeasonTitle(se, v.lang),
		SeasonStatus: se.Status,
		SchemaRev:    se.SchemaRev,
		PublicID:     b.PublicID,
		AuthorNick:   b.AuthorNick,
		Version:      b.Version,
		Theme:        st.Theme,
		Texts:        st.Texts,
		SlotFiles:    slotFiles,
		Themes:       sc.Themes,
		Categories:   loc.Categories,
		RecoveryURL:  recoveryURL,
		PosterPath:   posterPath,
		Error:        errMsg,
		ReadOnly:     !fullEdit,
		AvatarOnly:   avatarOnly,
		FillPercent:  kpopmaxxing.ComputeFillPercent(sc, st),
		FilledSlots:  filledSlots,
		TotalSlots:   len(fillItems),
		MinFill:      sc.MinFill,
	}
}

func (s *Server) kpopEditBallot(w http.ResponseWriter, r *http.Request, v *visitor) error {
	w.Header().Set("Cache-Control", "private, no-store")
	se, b, err := s.loadEditableBallot(r, v)
	if err != nil {
		return err
	}
	var recoveryURL string
	if sec, ok := s.kpopRecovery.take(b.PublicID); ok && sec != "" {
		recoveryURL = s.site.BaseURL + "/kpopmaxxing/" + se.Slug + "/edit/s/" + sec
	}
	p := s.page(v, resolveSeasonTitle(se, v.lang))
	p.Current = "kpopmaxxing"
	d := s.buildEditorData(r.Context(), se, b, v, recoveryURL, "")
	return s.show(w, r, http.StatusOK, view.KpopEditor(p, d))
}

func validBallotSlots(sc kpopmaxxing.SeasonSchema) map[string]bool {
	slots := map[string]bool{"avatar": true}
	for _, cat := range sc.Categories {
		for _, nom := range cat.Nominations {
			if !nom.Enabled {
				continue
			}
			for _, key := range kpopmaxxing.AnswerKeys(nom) {
				slots[key] = true
			}
		}
	}
	return slots
}

func validBallotKeys(sc kpopmaxxing.SeasonSchema) map[string]bool {
	allowed := map[string]bool{"avatar-cap": true, "theme": true}
	for _, cat := range sc.Categories {
		for _, nom := range cat.Nominations {
			if !nom.Enabled {
				continue
			}
			for _, key := range kpopmaxxing.AnswerKeys(nom) {
				if nom.AnswerType == kpopmaxxing.AnswerTypeRelease {
					allowed[key+"-artist"] = true
					allowed[key+"-name"] = true
				} else {
					allowed[key+"-cap"] = true
				}
				if nom.HasNote {
					allowed[key+"-note"] = true
				}
			}
		}
	}
	return allowed
}

func applyBallotFields(dst *kpopmaxxing.BallotState, fields map[string]string, allowed map[string]bool) {
	if dst.Texts == nil {
		dst.Texts = make(map[string]string)
	}
	for k, val := range fields {
		if k == "version" || !allowed[k] {
			continue
		}
		trimmed := truncateRunes(strings.TrimSpace(val), kpopMaxFieldRunes)
		if k == "theme" {
			dst.Theme = trimmed
		} else {
			dst.Texts[k] = trimmed
		}
	}
}

func (s *Server) kpopSaveBallot(w http.ResponseWriter, r *http.Request, v *visitor) error {
	se, b, err := s.loadEditableBallot(r, v)
	if err != nil {
		return err
	}
	now := time.Now().UTC()
	fullEdit := canEditBallotFields(se, v, now)
	avatarOnly := canEditAvatarOnly(se, v, now)
	if !fullEdit && !avatarOnly {
		return board.Invalid("This season is closed for editing.")
	}
	sc := decodeSeasonSchema(se)
	allowedKeys := validBallotKeys(sc)
	allowedSlots := validBallotSlots(sc)
	ct := strings.ToLower(r.Header.Get("Content-Type"))
	isJSON := strings.HasPrefix(ct, "application/json")
	isMultipart := strings.HasPrefix(ct, "multipart/form-data")
	var reqVersion int
	var state kpopmaxxing.BallotState
	if isJSON {
		r.Body = http.MaxBytesReader(w, r.Body, kpopMaxJSONBytes)
		var payload struct {
			Version int                      `json:"version"`
			Fields  map[string]string        `json:"fields"`
			State   *kpopmaxxing.BallotState `json:"state"`
		}
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
			return board.Invalid("Invalid JSON payload.")
		}
		reqVersion = payload.Version
		if payload.State != nil {
			state = *payload.State
			clean := make(map[string]string, len(state.Texts))
			for k, val := range state.Texts {
				if allowedKeys[k] {
					clean[k] = truncateRunes(strings.TrimSpace(val), kpopMaxFieldRunes)
				}
			}
			state.Texts = clean
			state.Theme = truncateRunes(strings.TrimSpace(state.Theme), kpopMaxFieldRunes)
		} else {
			state = decodeBallotState(b.State)
		}
		if len(payload.Fields) > 0 {
			applyBallotFields(&state, payload.Fields, allowedKeys)
		}
	} else {
		var vals map[string][]string
		if isMultipart {
			if err := s.readUpload(w, r); err != nil {
				return err
			}
			defer func() { _ = r.MultipartForm.RemoveAll() }()
			vals = r.MultipartForm.Value
			for name, fhs := range r.MultipartForm.File {
				if !strings.HasPrefix(name, "file-") || len(fhs) == 0 || fhs[0].Size == 0 {
					continue
				}
				slot := strings.TrimPrefix(name, "file-")
				if !allowedSlots[slot] || (avatarOnly && slot != "avatar") {
					continue
				}
				src, err := fhs[0].Open()
				if err != nil {
					return err
				}
				staged, err := s.Library.Stage(r.Context(), src, fhs[0].Filename, s.Store.Settings())
				_ = src.Close()
				if err != nil {
					return err
				}
				if staged.File.Kind != board.KindImage {
					staged.Discard()
					return board.Invalid("Only image files are allowed.")
				}
				fileID, err := s.Store.SaveFile(r.Context(), staged.File, staged.Keep)
				staged.Discard()
				if err != nil {
					return err
				}
				if err := s.Store.PutBallotFile(r.Context(), b.ID, slot, fileID, "/media/"+staged.File.SourceName()); err != nil {
					return err
				}
			}
		} else {
			if err := r.ParseForm(); err != nil {
				return err
			}
			vals = r.PostForm
		}
		if vs := vals["version"]; len(vs) > 0 {
			reqVersion, _ = strconv.Atoi(vs[0])
		}
		state = decodeBallotState(b.State)
		fields := make(map[string]string, len(vals))
		for k, vs := range vals {
			if len(vs) > 0 {
				fields[k] = vs[0]
			}
		}
		applyBallotFields(&state, fields, allowedKeys)
	}
	if avatarOnly {
		prev := decodeBallotState(b.State)
		if val, ok := state.Texts["avatar-cap"]; ok {
			prev.Texts["avatar-cap"] = val
		}
		if val, ok := state.Texts["avatar"]; ok {
			prev.Texts["avatar"] = val
		}
		state = prev
	}
	nick := truncateRunes(kpopmaxxing.Author(state), 64)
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
		msg := view.Translate(v.lang, kpopConflictErrMsg)
		if isJSON || wantsJSON(r) {
			writeJSON(w, r, http.StatusConflict, map[string]string{"error": msg})
			return nil
		}
		latest, _ := s.Store.BallotByPublicID(r.Context(), b.PublicID)
		if latest.ID == 0 {
			latest = b
		}
		p := s.page(v, resolveSeasonTitle(se, v.lang))
		p.Current = "kpopmaxxing"
		d := s.buildEditorData(r.Context(), se, latest, v, "", msg)
		return s.show(w, r, http.StatusConflict, view.KpopEditor(p, d))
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
	if err := s.Store.CheckBan(r.Context(), v.actor, ""); err != nil {
		return err
	}
	se, b, err := s.loadEditableBallot(r, v)
	if err != nil {
		return err
	}
	now := time.Now().UTC()
	if !canEditBallotFields(se, v, now) && !canEditAvatarOnly(se, v, now) {
		return board.Invalid("This season is closed for editing.")
	}
	var data []byte
	ct := strings.ToLower(r.Header.Get("Content-Type"))
	if strings.HasPrefix(ct, "multipart/form-data") {
		if err := s.readUpload(w, r); err != nil {
			return err
		}
		defer func() { _ = r.MultipartForm.RemoveAll() }()
		src, _, err := r.FormFile("poster")
		if err != nil {
			return board.Invalid("Missing file upload.")
		}
		defer func() { _ = src.Close() }()
		data, err = io.ReadAll(io.LimitReader(src, kpopmaxxing.MaxPosterBytes+1))
		if err != nil {
			return err
		}
	} else {
		data, err = io.ReadAll(io.LimitReader(r.Body, kpopmaxxing.MaxPosterBytes+1))
		if err != nil {
			return err
		}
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
	writeJSON(w, r, http.StatusOK, map[string]any{"file_id": fileID, "poster_version": posterVer, "url": "/media/" + staged.File.SourceName()})
	return nil
}

func (s *Server) kpopUploadSlotFile(w http.ResponseWriter, r *http.Request, v *visitor) error {
	if err := s.Store.CheckBan(r.Context(), v.actor, ""); err != nil {
		return err
	}
	se, b, err := s.loadEditableBallot(r, v)
	if err != nil {
		return err
	}
	slot := strings.TrimSpace(r.PathValue("slot"))
	if slot == "" || len(slot) > 64 || !validBallotSlots(decodeSeasonSchema(se))[slot] {
		return board.Invalid("Invalid slot name.")
	}
	now := time.Now().UTC()
	if !canEditBallotFields(se, v, now) && (slot != "avatar" || !canEditAvatarOnly(se, v, now)) {
		return board.Invalid("This season is closed for editing.")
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
	if staged.File.Kind != board.KindImage {
		return board.Invalid("Only image files are allowed.")
	}
	fileID, err := s.Store.SaveFile(r.Context(), staged.File, staged.Keep)
	if err != nil {
		return err
	}
	url := "/media/" + staged.File.SourceName()
	if err := s.Store.PutBallotFile(r.Context(), b.ID, slot, fileID, url); err != nil {
		return err
	}
	writeJSON(w, r, http.StatusOK, map[string]any{"slot": slot, "file_id": fileID, "url": url})
	return nil
}

func (s *Server) kpopDeleteSlotFile(w http.ResponseWriter, r *http.Request, v *visitor) error {
	if err := s.Store.CheckBan(r.Context(), v.actor, ""); err != nil {
		return err
	}
	se, b, err := s.loadEditableBallot(r, v)
	if err != nil {
		return err
	}
	slot := strings.TrimSpace(r.PathValue("slot"))
	if slot == "" || len(slot) > 64 || !validBallotSlots(decodeSeasonSchema(se))[slot] {
		return board.Invalid("Invalid slot name.")
	}
	now := time.Now().UTC()
	if !canEditBallotFields(se, v, now) && (slot != "avatar" || !canEditAvatarOnly(se, v, now)) {
		return board.Invalid("This season is closed for editing.")
	}
	if err := s.Store.DeleteBallotFile(r.Context(), b.ID, slot); err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

func (s *Server) kpopWrapped(w http.ResponseWriter, r *http.Request, v *visitor) error {
	se, err := s.Store.SeasonBySlug(r.Context(), r.PathValue("season"))
	if err != nil {
		return err
	}
	if se.Status != "published" && se.Status != "archived" && !isAdmin(v) {
		return board.ErrNotFound
	}
	p := s.page(v, resolveSeasonTitle(se, v.lang))
	p.Current = "kpopmaxxing"
	return s.show(w, r, http.StatusOK, view.KpopWrappedPage(p, se.Slug, resolveSeasonTitle(se, v.lang), se.SchemaRev))
}

func kpopLangParam(raw, fallback string) string {
	switch raw {
	case "en", "ru", "ko":
		return raw
	default:
		if fallback == "ru" || fallback == "ko" {
			return fallback
		}
		return "en"
	}
}

func (s *Server) kpopArtifact(kind string) handler {
	return func(w http.ResponseWriter, r *http.Request, v *visitor) error {
		slug := r.PathValue("season")
		q := r.URL.Query()
		rawLang := q.Get("lang")
		lang := kpopLangParam(rawLang, v.lang)
		immutable := q.Get("v") != "" && (rawLang == "en" || rawLang == "ru" || rawLang == "ko")
		// kpopCache only holds published or archived seasons, so a hit skips the DB completely.
		if snap := s.kpopCache.get(slug, lang); snap != nil {
			serveGzipArtifact(w, r, pickArtifact(snap, kind), immutable)
			return nil
		}
		se, err := s.Store.SeasonBySlug(r.Context(), slug)
		if err != nil {
			return err
		}
		isFrozenPublic := se.Status == "published" || se.Status == "archived"
		allowOpenLayout := kind == "layout" && (se.Status == "open" || (se.Status == "closed" && se.AvatarOpenUntilPub))
		if !isFrozenPublic && !allowOpenLayout && !isAdmin(v) {
			return board.ErrNotFound
		}
		if isFrozenPublic {
			if row, err := s.Store.SeasonSnapshot(r.Context(), se.ID); err == nil {
				if snap, err := snapshotFromRow(se, row, lang); err == nil {
					s.kpopCache.set(se.Slug, lang, snap)
					serveGzipArtifact(w, r, pickArtifact(snap, kind), immutable)
					return nil
				}
			}
		}
		if allowOpenLayout {
			sc := decodeSeasonSchema(se)
			loc := kpopmaxxing.ResolveLocale(sc, lang)
			var plan kpopmaxxing.LayoutPlan
			if s.KpopLayouts != nil {
				plan, err = s.KpopLayouts.GetOrBuild(loc, kpopmaxxing.LayoutOptions{Strategy: sc.Layout.Strategy})
			} else {
				plan, err = kpopmaxxing.BuildLayout(loc, kpopmaxxing.LayoutOptions{Strategy: sc.Layout.Strategy})
			}
			if err != nil {
				return err
			}
			w.Header().Set("Cache-Control", "private, no-cache")
			w.Header().Set("Vary", "Accept-Encoding, Cookie, Accept-Language")
			writeJSON(w, r, http.StatusOK, plan)
			return nil
		}
		res, err, _ := s.kpopCache.flights.Do(kpopCacheKey(slug, lang), func() (any, error) {
			snap, _, err := s.buildSeasonSnapshot(r.Context(), se, lang)
			return snap, err
		})
		if err != nil {
			return err
		}
		snap := res.(*kpopmaxxing.FrozenSnapshot)
		if isFrozenPublic {
			s.kpopCache.set(slug, lang, snap)
			serveGzipArtifact(w, r, pickArtifact(snap, kind), immutable)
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

func snapshotFromRow(se store.KpopSeason, row store.KpopSeasonSnapshot, lang string) (*kpopmaxxing.FrozenSnapshot, error) {
	var sc kpopmaxxing.SeasonSchema
	var layout kpopmaxxing.LayoutPlan
	var wrapped kpopmaxxing.WrappedResult
	var details kpopmaxxing.DetailsView
	var slidesCfg kpopmaxxing.SlidesConfig
	_ = json.Unmarshal(row.SchemaJSON, &sc)
	_ = json.Unmarshal(row.WrappedJSON, &wrapped)
	_ = json.Unmarshal(row.DetailsJSON, &details)
	if len(se.SlidesConfig) > 0 {
		_ = json.Unmarshal(se.SlidesConfig, &slidesCfg)
	}
	sc.Slug = se.Slug
	sc.Rev = se.SchemaRev
	loc := kpopmaxxing.ResolveLocale(sc, lang)
	if plan, err := kpopmaxxing.BuildLayout(loc, kpopmaxxing.LayoutOptions{Strategy: sc.Layout.Strategy}); err == nil {
		layout = plan
	} else {
		_ = json.Unmarshal(row.LayoutJSON, &layout)
	}
	deck, err := kpopmaxxing.BuildDeck(sc, wrapped, slidesCfg, lang)
	if err != nil {
		return nil, err
	}
	var musicCfg kpopmaxxing.MusicConfig
	if len(se.MusicConfig) > 0 {
		_ = json.Unmarshal(se.MusicConfig, &musicCfg)
	}
	deck.Music = musicCfg
	cues := kpopmaxxing.BuildCues(deck)
	details = kpopmaxxing.LocalizeDetails(sc, details, lang)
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
		h.Set("Vary", "Accept-Encoding")
	} else {
		h.Set("Cache-Control", "private, no-cache")
		h.Set("Vary", "Accept-Encoding, Cookie, Accept-Language")
	}
	if strings.Contains(r.Header.Get("Accept-Encoding"), "gzip") && len(art.Gzip) > 0 {
		h.Set("Content-Encoding", "gzip")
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
	isFrozenPublic := se.Status == "published" || se.Status == "archived"
	if !isFrozenPublic && !isAdmin(v) {
		return board.ErrNotFound
	}
	var details kpopmaxxing.DetailsView
	var wrapped kpopmaxxing.WrappedResult
	if snap := s.kpopCache.get(se.Slug, v.lang); snap != nil && isFrozenPublic {
		_ = json.Unmarshal(snap.Details.Raw, &details)
		_ = json.Unmarshal(snap.Wrapped.Raw, &wrapped)
	} else if row, err := s.Store.SeasonSnapshot(r.Context(), se.ID); err == nil {
		_ = json.Unmarshal(row.DetailsJSON, &details)
		_ = json.Unmarshal(row.WrappedJSON, &wrapped)
	} else {
		var snap *kpopmaxxing.FrozenSnapshot
		snap, details, err = s.buildSeasonSnapshot(r.Context(), se, v.lang)
		if err != nil {
			return err
		}
		if snap != nil {
			_ = json.Unmarshal(snap.Wrapped.Raw, &wrapped)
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
	filtered := filterDetails(kpopmaxxing.LocalizeDetails(decodeSeasonSchema(se), details, v.lang), filter)
	totalAnswers := 0
	for _, person := range details.People {
		totalAnswers += person.Answers
	}
	totalNominations := 0
	for _, g := range details.Groups {
		totalNominations += len(g.Nominations)
	}
	matches := details.Matches
	if len(matches) == 0 {
		matches = wrapped.Matches
	}
	viewData := view.KpopDetailsData{
		Details:          filtered,
		Generations:      wrapped.Generations,
		Agencies:         wrapped.Agencies,
		Matches:          matches,
		TotalAnswers:     totalAnswers,
		TotalArtists:     len(details.Artists),
		TotalNominations: totalNominations,
	}
	p := s.page(v, resolveSeasonTitle(se, v.lang))
	p.Current = "kpopmaxxing"
	return s.show(w, r, http.StatusOK, view.KpopDetailsPage(p, se.Slug, resolveSeasonTitle(se, v.lang), se.SchemaRev, viewData, filter))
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
			if nnm.MaxPoints <= 0 {
				for _, e := range nm.Top {
					if e.Points > nnm.MaxPoints {
						nnm.MaxPoints = e.Points
					}
				}
			}
			hasRanks := len(nm.Ranks) == len(nm.Top)
			nnm.Top = make([]kpopmaxxing.RankedEntry, 0, len(nm.Top))
			nnm.Ranks = make([]int, 0, len(nm.Top))
			for i, e := range nm.Top {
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
				if hasRanks {
					nnm.Ranks = append(nnm.Ranks, nm.Ranks[i])
				} else {
					nnm.Ranks = append(nnm.Ranks, i+1)
				}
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

func (s *Server) kpopLegacyRedirect(w http.ResponseWriter, r *http.Request, _ *visitor) error {
	legacyID := r.PathValue("legacy_id")
	if legacyID == "" {
		return board.ErrNotFound
	}
	b, err := s.Store.BallotByLegacyID(r.Context(), legacyID)
	if err != nil {
		return board.ErrNotFound
	}
	se, err := s.Store.SeasonByID(r.Context(), b.SeasonID)
	if err != nil {
		return board.ErrNotFound
	}
	http.Redirect(w, r, "/kpopmaxxing/"+se.Slug+"#b-"+b.PublicID, http.StatusFound)
	return nil
}

func (s *Server) kpopQueueMVs(w http.ResponseWriter, r *http.Request, v *visitor) error {
	if err := s.Store.CheckBan(r.Context(), v.actor, board.RoomsSlug); err != nil {
		return err
	}
	if s.Rooms == nil || !s.Store.Settings().Rooms {
		return board.Invalid("Rooms are currently disabled.")
	}
	se, err := s.Store.SeasonBySlug(r.Context(), r.PathValue("season"))
	if err != nil {
		return err
	}
	if se.Status != "published" {
		return board.Invalid("Only published seasons can queue winning MVs.")
	}
	active, err := s.Store.Rooms(r.Context())
	if err != nil {
		return err
	}
	if len(active) == 0 {
		return board.Invalid("No active room is open.")
	}
	target := active[0]
	var wrapped kpopmaxxing.WrappedResult
	if snap := s.kpopCache.get(se.Slug, "en"); snap != nil {
		_ = json.Unmarshal(snap.Wrapped.Raw, &wrapped)
	} else if row, err := s.Store.SeasonSnapshot(r.Context(), se.ID); err == nil {
		_ = json.Unmarshal(row.WrappedJSON, &wrapped)
	}
	mvs, _ := s.Store.ListKpopMVs(r.Context())
	ytBySong := make(map[string]string, len(mvs))
	for _, mv := range mvs {
		if mv.YouTube == "" {
			continue
		}
		key := strings.ToLower(strings.TrimSpace(mv.Artist) + "::" + strings.TrimSpace(mv.Title))
		if _, exists := ytBySong[key]; !exists {
			ytBySong[key] = mv.YouTube
		}
	}
	seen := make(map[string]bool)
	queued := 0
	for _, song := range wrapped.Songs {
		if queued >= 10 {
			break
		}
		key := strings.ToLower(strings.TrimSpace(song.Artist) + "::" + strings.TrimSpace(song.Name))
		yt := ytBySong[key]
		if yt == "" || seen[yt] {
			continue
		}
		seen[yt] = true
		link := yt
		if !strings.HasPrefix(link, "http://") && !strings.HasPrefix(link, "https://") {
			link = "https://www.youtube.com/watch?v=" + yt
		}
		if !s.lookups.allow(v.actor) {
			if queued == 0 {
				return tooManyRequests
			}
			break
		}
		sub, err := s.Rooms.Prepare(r.Context(), s.Posting, store.NewPost{
			Board:    board.RoomsSlug,
			ThreadID: target.ID,
			Actor:    v.actor,
			Poster:   v.poster,
		}, link, false)
		if err != nil {
			continue
		}
		if _, err := sub.Send(sub.Post); err != nil {
			continue
		}
		queued++
	}
	if queued == 0 {
		return board.Invalid("No winning MVs could be queued.")
	}
	return seeOther(w, r, "/rooms/"+strconv.FormatInt(target.ID, 10))
}
