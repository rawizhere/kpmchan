package web

import (
	"bytes"
	"cmp"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/a-h/templ"
	"golang.org/x/sync/singleflight"

	"github.com/rawizhere/pabochan/internal/awards"
	"github.com/rawizhere/pabochan/internal/board"
	"github.com/rawizhere/pabochan/internal/kpop"
	"github.com/rawizhere/pabochan/internal/kpopmaxxing"
	"github.com/rawizhere/pabochan/internal/media"
	"github.com/rawizhere/pabochan/internal/rooms"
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
	kpopQueueVideos    = 10
)

type kpopSnapshots struct {
	mu      sync.RWMutex
	epoch   uint64
	bySlug  map[string]*kpopmaxxing.FrozenSnapshot
	flights singleflight.Group
}

func newKpopSnapshots() *kpopSnapshots { return &kpopSnapshots{} }

func kpopCacheKey(slug, lang string) string {
	if lang == "" {
		lang = "en"
	}
	return slug + ":" + lang
}

func (k *kpopSnapshots) get(slug, lang string, epoch uint64) *kpopmaxxing.FrozenSnapshot {
	k.mu.RLock()
	defer k.mu.RUnlock()
	if k.epoch != epoch {
		return nil
	}
	return k.bySlug[kpopCacheKey(slug, lang)]
}

func (k *kpopSnapshots) set(slug, lang string, snap *kpopmaxxing.FrozenSnapshot, epoch uint64) {
	k.mu.Lock()
	defer k.mu.Unlock()
	if epoch < k.epoch {
		return
	}
	if epoch != k.epoch || k.bySlug == nil {
		k.bySlug = make(map[string]*kpopmaxxing.FrozenSnapshot)
		k.epoch = epoch
	}
	k.bySlug[kpopCacheKey(slug, lang)] = snap
}

func (s *Server) seasonResults(ctx context.Context, se store.KpopSeason, lang string, epoch uint64) (*kpopmaxxing.FrozenSnapshot, error) {
	public := se.PublicResults()
	if public {
		if snap := s.kpopCache.get(se.Slug, lang, epoch); snap != nil {
			return snap, nil
		}
	}
	key := kpopCacheKey(se.Slug, lang) + ":" + strconv.FormatUint(epoch, 10)
	res, err, _ := s.kpopCache.flights.Do(key, func() (any, error) {
		shared, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
		defer cancel()
		row, err := s.Store.SeasonSnapshot(shared, se.ID)
		if errors.Is(err, board.ErrNotFound) && !public {
			return awards.Build(shared, s.Store, s.Kpop, se, lang) // staff preview of results that are not frozen
		}
		if err != nil {
			return nil, err
		}
		snap, err := awards.Restore(se, row, lang)
		if err == nil && public {
			s.kpopCache.set(se.Slug, lang, snap, epoch)
		}
		return snap, err
	})
	if err != nil {
		return nil, err
	}
	return res.(*kpopmaxxing.FrozenSnapshot), nil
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

// seasonOpen tells whether visitors can vote now.
func seasonOpen(se store.KpopSeason, now time.Time) bool {
	return se.Status == "open" && (se.OpensAt == nil || !now.Before(*se.OpensAt)) && !seasonPastDeadline(se, now)
}

func seasonPastDeadline(se store.KpopSeason, now time.Time) bool {
	return se.DeadlineAt != nil && !now.Before(*se.DeadlineAt)
}

func canEditBallotFields(se store.KpopSeason, v *visitor, now time.Time) bool {
	if isAdmin(v) {
		return true
	}
	return seasonOpen(se, now)
}

func canEditAvatarOnly(se store.KpopSeason, v *visitor, now time.Time) bool {
	if isAdmin(v) || !se.AvatarOpenUntilPub {
		return false
	}
	if se.Status == "draft" || se.PublicResults() {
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
		items = append(items, seasonSummary(se.KpopSeason, lang, se.BallotCount))
	}
	if len(items) == 0 {
		return nil, nil
	}
	return view.KpopHomeCard(items), nil
}

func seasonSummary(se store.KpopSeason, lang string, ballots int) view.KpopSeasonSummary {
	return view.KpopSeasonSummary{
		Slug: se.Slug, Title: resolveSeasonTitle(se, lang), Status: se.Status, BallotCount: ballots, MinFill: se.MinFill, Rev: se.SchemaRev,
		Open: seasonOpen(se, time.Now()), OpensAt: se.OpensAt, DeadlineAt: se.DeadlineAt, Playlist: se.PlaylistURL,
	}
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
	sc, _ := awards.Schema(se)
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

func canEditBallot(r *http.Request, v *visitor, b store.KpopBallot) bool {
	return isAdmin(v) || ownsBallot(r, b)
}

func ownsBallot(r *http.Request, b store.KpopBallot) bool {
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
	if !canEditBallot(r, v, b) {
		return store.KpopSeason{}, store.KpopBallot{}, board.ErrForbidden
	}
	return se, b, nil
}

const (
	kpopBookmarkCookie = "kpop_bookmarks"
	maxBookmarks       = 10
)

// readBookmarks returns the releases that the visitor wants in a ballot, the newest first.
func readBookmarks(r *http.Request) []view.KpopBookmark {
	c, err := r.Cookie(kpopBookmarkCookie)
	if err != nil {
		return nil
	}
	q, err := url.ParseQuery(c.Value)
	if err != nil || len(q["a"]) != len(q["t"]) {
		return nil
	}
	var out []view.KpopBookmark
	for i := range min(len(q["a"]), maxBookmarks) {
		out = append(out, view.KpopBookmark{Artist: q["a"][i], Title: q["t"][i]})
	}
	return out
}

func (s *Server) addBookmark(w http.ResponseWriter, r *http.Request, b view.KpopBookmark) []view.KpopBookmark {
	list := slices.DeleteFunc(readBookmarks(r), func(old view.KpopBookmark) bool { return old == b })
	list = append([]view.KpopBookmark{b}, list...)
	list = list[:min(len(list), maxBookmarks)]
	q := url.Values{}
	for _, b := range list {
		q.Add("a", b.Artist)
		q.Add("t", b.Title)
	}
	http.SetCookie(w, &http.Cookie{
		Name: kpopBookmarkCookie, Value: q.Encode(), Path: "/kpopmaxxing", MaxAge: int((365 * 24 * time.Hour).Seconds()),
		HttpOnly: true, SameSite: http.SameSiteLaxMode, Secure: s.Config.BaseURL.Scheme == "https",
	})
	return list
}

// bookmarksFor leaves out the releases that are in the ballot already and lists the free places for the rest.
func bookmarksFor(list []view.KpopBookmark, sc kpopmaxxing.SeasonSchema, st kpopmaxxing.BallotState) []view.KpopBookmark {
	placed := make(map[view.KpopBookmark]bool)
	for _, c := range sc.Categories {
		for _, n := range c.Nominations {
			for _, key := range kpopmaxxing.AnswerKeys(n) {
				placed[view.KpopBookmark{Artist: st.Texts[key+"-artist"], Title: st.Texts[key+"-name"]}] = true
			}
		}
	}
	return slices.DeleteFunc(list, func(b view.KpopBookmark) bool { return placed[b] })
}

func (s *Server) kpopSeasons(w http.ResponseWriter, r *http.Request, v *visitor) error {
	var bookmarks []view.KpopBookmark
	q := r.URL.Query()
	artist, title := truncateRunes(board.NormalizeLine(q.Get("artist")), 100), truncateRunes(board.NormalizeLine(q.Get("title")), 100)
	if artist != "" && title != "" {
		bookmarks = s.addBookmark(w, r, view.KpopBookmark{Artist: artist, Title: title})
	}
	seasons, err := s.Store.ListSeasonSummaries(r.Context(), isAdmin(v), 0)
	if err != nil {
		return err
	}
	items := make([]view.KpopSeasonSummary, 0, len(seasons))
	for _, se := range seasons {
		items = append(items, seasonSummary(se.KpopSeason, v.lang, se.BallotCount))
	}
	p := s.page(v, view.Translate(v.lang, "Kpopmaxxing"))
	p.Current = "kpopmaxxing"
	return s.show(w, r, http.StatusOK, view.KpopSeasons(p, items, bookmarks))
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
	in, err := s.Store.SeasonInputs(r.Context(), se.ID)
	if err != nil {
		return err
	}
	ballots, err := awards.Ballots(in)
	if err != nil {
		return err
	}
	var posters []int64
	for _, row := range in.Ballots {
		if row.PosterFileID != nil {
			posters = append(posters, *row.PosterFileID)
		}
	}
	files, err := s.Store.FilesByIDs(r.Context(), posters)
	if err != nil {
		return err
	}
	rows := make([]view.KpopBallotSummary, 0, len(ballots))
	for i, b := range ballots {
		counted := kpopmaxxing.IsCounted(sc, b)
		if !counted && !isAdmin(v) {
			continue
		}
		row := view.KpopBallotSummary{
			PublicID: b.ID, AuthorNick: in.Ballots[i].AuthorNick, FillPercent: kpopmaxxing.ComputeFillPercent(sc, b.State),
			Excluded: b.Excluded, Uncounted: !counted && !b.Excluded,
		}
		if id := in.Ballots[i].PosterFileID; id != nil {
			if f, ok := files[*id]; ok {
				row.PosterPath, row.PosterThumb = "/media/"+f.SourceName(), "/thumb/"+f.ThumbName()
			}
		}
		rows = append(rows, row)
	}
	p := s.page(v, resolveSeasonTitle(se, v.lang))
	p.Current = "kpopmaxxing"
	var queue *view.KpopQueue
	if se.Status == "published" && p.Rooms {
		if queue, err = s.kpopQueueForm(r.Context(), v); err != nil {
			return err
		}
	}
	return s.show(w, r, http.StatusOK, view.KpopSeasonPage(p, seasonSummary(se, v.lang, len(rows)), rows, queue))
}

// kpopQueueForm asks for a room that takes videos, and for a captcha when the visitor has no pass. Without such rooms it is nil.
func (s *Server) kpopQueueForm(ctx context.Context, v *visitor) (*view.KpopQueue, error) {
	b, err := s.findBoard(v, board.RoomsSlug)
	if errors.Is(err, board.ErrNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	list, err := s.Store.Rooms(ctx)
	if err != nil {
		return nil, err
	}
	list = slices.DeleteFunc(list, func(room board.Room) bool { return room.HostOnly })
	if len(list) == 0 || !s.Rooms.Ready() {
		return nil, nil
	}
	form, err := s.form(ctx, v, b, list[0].ID)
	if err != nil {
		return nil, err
	}
	return &view.KpopQueue{Form: *form, Rooms: list}, nil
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
	}, func(se store.KpopSeason) error {
		if !seasonOpen(se, time.Now()) {
			return board.Invalid("This season is not open for new ballots.")
		}
		return nil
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

func (s *Server) buildEditorData(ctx context.Context, se store.KpopSeason, b store.KpopBallot, v *visitor, bookmarks []view.KpopBookmark, recoveryURL, errMsg string) view.KpopEditorData {
	now := time.Now().UTC()
	sc := decodeSeasonSchema(se)
	loc := kpopmaxxing.ResolveLocale(sc, v.lang)
	st := decodeBallotState(b.State)
	files, _ := s.Store.ListBallotFiles(ctx, b.ID)
	slotFiles, autoSlots := s.slotImages(sc, st, files)
	var posterPath string
	if b.PosterFileID != nil && *b.PosterFileID > 0 {
		if files, err := s.Store.FilesByIDs(ctx, []int64{*b.PosterFileID}); err == nil {
			if f, ok := files[*b.PosterFileID]; ok {
				posterPath = "/media/" + f.SourceName()
			}
		}
	}
	fullEdit := canEditBallotFields(se, v, now)
	avatarOnly := canEditAvatarOnly(se, v, now)
	fillItems := kpopmaxxing.FillItems(sc)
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
		AutoSlots:    autoSlots,
		Crops:        st.Slots,
		Bookmarks:    bookmarksFor(bookmarks, sc, st),
		Themes:       sc.Themes,
		Categories:   loc.Categories,
		RecoveryURL:  recoveryURL,
		PosterPath:   posterPath,
		Error:        errMsg,
		ReadOnly:     !fullEdit,
		AvatarOnly:   avatarOnly,
		FillPercent:  kpopmaxxing.ComputeFillPercent(sc, st),
		FilledSlots:  kpopmaxxing.CountFilled(fillItems, st.Texts),
		TotalSlots:   len(fillItems),
		MinFill:      sc.MinFill,
	}
}

// slotImages maps slots to pictures: the uploaded ones, and for other answers the catalog's own, which auto marks.
func (s *Server) slotImages(sc kpopmaxxing.SeasonSchema, st kpopmaxxing.BallotState, files []store.KpopBallotFile) (images map[string]string, auto map[string]bool) {
	images, auto = make(map[string]string), make(map[string]bool)
	for _, f := range files {
		if f.SrcURL != "" {
			images[f.Slot] = f.SrcURL
		}
	}
	cat := s.Kpop.Catalog()
	look := kpop.NewCatalogAdapter(cat)
	for _, c := range sc.Categories {
		for _, n := range c.Nominations {
			if !n.Enabled {
				continue
			}
			for _, key := range kpopmaxxing.AnswerKeys(n) {
				if images[key] != "" {
					continue
				}
				photo, name := "", st.Texts[key+"-cap"]
				switch n.AnswerType {
				case kpopmaxxing.AnswerTypeIdol:
					if id, ok := kpop.MatchIdol(cat, name, st.Texts[key+"-group"]); ok {
						photo = id.Photo
					}
				case kpopmaxxing.AnswerTypeArtist:
					photo = look.PhotoFor(name)
				case kpopmaxxing.AnswerTypeAgency:
					photo = look.AgencyLogo(name)
				case kpopmaxxing.AnswerTypeRelease:
					if mv, ok := kpop.MatchSong(cat, st.Texts[key+"-artist"], st.Texts[key+"-name"]); ok {
						photo = mv.Thumb
					}
				}
				if photo != "" {
					images[key], auto[key] = photo, true
				}
			}
		}
	}
	return images, auto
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
	d := s.buildEditorData(r.Context(), se, b, v, readBookmarks(r), recoveryURL, "")
	return s.show(w, r, http.StatusOK, view.KpopEditor(p, d))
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

type ballotIntake struct {
	se     store.KpopSeason
	ballot store.KpopBallot
	allow  func(store.KpopSeason) error
	by     *board.Staff // set when staff edit someone's ballot
}

func (s *Server) openBallot(r *http.Request, v *visitor) (ballotIntake, error) {
	if err := s.Store.CheckBan(r.Context(), v.actor, ""); err != nil {
		return ballotIntake{}, err
	}
	se, b, err := s.loadEditableBallot(r, v)
	if err != nil {
		return ballotIntake{}, err
	}
	allow := func(se store.KpopSeason) error {
		now := time.Now().UTC()
		if !canEditBallotFields(se, v, now) && !canEditAvatarOnly(se, v, now) {
			return board.Invalid("This season is closed for editing.")
		}
		return nil
	}
	in := ballotIntake{se: se, ballot: b, allow: allow}
	if !ownsBallot(r, b) {
		in.by = v.staff
	}
	return in, allow(se)
}

func (in ballotIntake) slotAllow(v *visitor, slot string) func(store.KpopSeason) error {
	return func(se store.KpopSeason) error {
		if _, slots := kpopmaxxing.BallotKeys(decodeSeasonSchema(se)); !slots[slot] {
			return board.Invalid("Invalid slot name.")
		}
		if slot != "avatar" && !canEditBallotFields(se, v, time.Now().UTC()) {
			return board.Invalid("This season is closed for editing.")
		}
		return in.allow(se)
	}
}

func (s *Server) stageImage(ctx context.Context, src io.Reader, name string) (*media.Staged, error) {
	staged, err := s.Library.Stage(ctx, src, name, s.Store.Settings())
	if err != nil {
		return nil, err
	}
	if staged.File.Kind != board.KindImage {
		staged.Discard()
		return nil, board.Invalid("Only image files are allowed.")
	}
	return staged, nil
}

func (s *Server) saveImage(ctx context.Context, slot string, staged *media.Staged) (store.KpopBallotFile, error) {
	id, err := s.Store.SaveFile(ctx, staged.File, staged.Keep)
	return store.KpopBallotFile{Slot: slot, FileID: id, SrcURL: "/media/" + staged.File.SourceName()}, err
}

type ballotEdit struct {
	version int
	state   *kpopmaxxing.BallotState
	fields  map[string]string
	files   map[string]*multipart.FileHeader
}

func (s *Server) readBallotEdit(w http.ResponseWriter, r *http.Request) (ballotEdit, error) {
	var edit ballotEdit
	ct := strings.ToLower(r.Header.Get("Content-Type"))
	if strings.HasPrefix(ct, "application/json") {
		r.Body = http.MaxBytesReader(w, r.Body, kpopMaxJSONBytes)
		var payload struct {
			Version int                      `json:"version"`
			Fields  map[string]string        `json:"fields"`
			State   *kpopmaxxing.BallotState `json:"state"`
		}
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
			return edit, board.Invalid("Invalid JSON payload.")
		}
		return ballotEdit{version: payload.Version, state: payload.State, fields: payload.Fields}, nil
	}
	var vals map[string][]string
	if strings.HasPrefix(ct, "multipart/form-data") {
		if err := s.readUpload(w, r); err != nil {
			return edit, err
		}
		vals = r.MultipartForm.Value
		edit.files = make(map[string]*multipart.FileHeader)
		for name, fhs := range r.MultipartForm.File {
			if slot, ok := strings.CutPrefix(name, "file-"); ok && len(fhs) > 0 && fhs[0].Size > 0 {
				edit.files[slot] = fhs[0]
			}
		}
	} else {
		if err := r.ParseForm(); err != nil {
			return edit, err
		}
		vals = r.PostForm
	}
	edit.fields = make(map[string]string, len(vals))
	for k, vs := range vals {
		if len(vs) > 0 {
			edit.fields[k] = vs[0]
		}
	}
	edit.version, _ = strconv.Atoi(edit.fields["version"])
	if slot := edit.fields["bookmark-slot"]; slot != "" {
		edit.fields[slot+"-artist"], edit.fields[slot+"-name"] = edit.fields["bookmark-artist"], edit.fields["bookmark-title"]
	}
	return edit, nil
}

func nextState(prev json.RawMessage, edit ballotEdit, allowed, slots map[string]bool, avatarOnly bool) kpopmaxxing.BallotState {
	state := decodeBallotState(prev)
	if edit.state != nil {
		state = kpopmaxxing.BallotState{Texts: make(map[string]string), Slots: make(map[string]kpopmaxxing.SlotMeta)}
		applyBallotFields(&state, edit.state.Texts, allowed)
		state.Theme = truncateRunes(strings.TrimSpace(edit.state.Theme), kpopMaxFieldRunes)
		for k, meta := range edit.state.Slots {
			if slot, ok := strings.CutSuffix(k, "-img"); ok && slots[slot] {
				state.Slots[k] = meta
			}
		}
	}
	applyBallotFields(&state, edit.fields, allowed)
	if !avatarOnly {
		return state
	}
	kept := decodeBallotState(prev)
	for _, k := range []string{"avatar-cap", "avatar"} {
		if val, ok := state.Texts[k]; ok {
			kept.Texts[k] = val
		}
	}
	return kept
}

func (s *Server) kpopSaveBallot(w http.ResponseWriter, r *http.Request, v *visitor) error {
	in, err := s.openBallot(r, v)
	if err != nil {
		return err
	}
	edit, err := s.readBallotEdit(w, r)
	if r.MultipartForm != nil {
		defer func() { _ = r.MultipartForm.RemoveAll() }()
	}
	if err != nil {
		return err
	}
	asJSON := wantsJSON(r) || strings.HasPrefix(strings.ToLower(r.Header.Get("Content-Type")), "application/json")
	written, err := s.applyBallotEdit(r.Context(), v, in, edit)
	if errors.Is(err, store.ErrBallotConflict) {
		msg := view.Translate(v.lang, kpopConflictErrMsg)
		if asJSON {
			writeJSON(w, r, http.StatusConflict, map[string]string{"error": msg})
			return nil
		}
		latest, err := s.Store.BallotByPublicID(r.Context(), in.ballot.PublicID)
		if err != nil {
			return err
		}
		p := s.page(v, resolveSeasonTitle(in.se, v.lang))
		p.Current = "kpopmaxxing"
		d := s.buildEditorData(r.Context(), in.se, latest, v, readBookmarks(r), "", msg)
		return s.show(w, r, http.StatusConflict, view.KpopEditor(p, d))
	}
	if err != nil {
		return err
	}
	if asJSON {
		writeJSON(w, r, http.StatusOK, map[string]any{"version": written.Version, "changed": written.Changed})
		return nil
	}
	return seeOther(w, r, "/kpopmaxxing/"+in.se.Slug+"/edit/"+in.ballot.PublicID)
}

func (s *Server) applyBallotEdit(ctx context.Context, v *visitor, in ballotIntake, edit ballotEdit) (store.BallotWritten, error) {
	if edit.version != in.ballot.Version {
		return store.BallotWritten{}, store.ErrBallotConflict
	}
	avatarOnly := !canEditBallotFields(in.se, v, time.Now().UTC())
	allowed, slots := kpopmaxxing.BallotKeys(decodeSeasonSchema(in.se))
	state := nextState(in.ballot.State, edit, allowed, slots, avatarOnly)
	raw, err := json.Marshal(state)
	if err != nil {
		return store.BallotWritten{}, err
	}
	nick := truncateRunes(kpopmaxxing.Author(state), 64)
	if nick == "" {
		nick = in.ballot.AuthorNick
	}
	staged := make(map[string]*media.Staged)
	defer func() {
		for _, st := range staged {
			st.Discard()
		}
	}()
	for slot, fh := range edit.files {
		if !slots[slot] || (avatarOnly && slot != "avatar") {
			continue
		}
		src, err := fh.Open()
		if err != nil {
			return store.BallotWritten{}, err
		}
		st, err := s.stageImage(ctx, src, fh.Filename)
		_ = src.Close()
		if err != nil {
			return store.BallotWritten{}, err
		}
		staged[slot] = st
	}
	write := store.BallotWrite{
		ID: in.ballot.ID, Actor: v.actor, By: in.by, Version: &edit.version,
		State: raw, StateHash: kpopmaxxing.StateHash(state), Nick: nick,
		Allow: func(se store.KpopSeason) error {
			if se.SchemaRev != in.se.SchemaRev {
				return store.ErrBallotConflict
			}
			if !avatarOnly && !canEditBallotFields(se, v, time.Now().UTC()) {
				return board.Invalid("This season is closed for editing.")
			}
			return in.allow(se)
		},
	}
	for slot, st := range staged {
		file, err := s.saveImage(ctx, slot, st)
		if err != nil {
			return store.BallotWritten{}, err
		}
		write.Put = append(write.Put, file)
	}
	return s.Store.WriteBallot(ctx, write)
}

func ballotConflict(w http.ResponseWriter, r *http.Request, v *visitor) error {
	writeJSON(w, r, http.StatusConflict, map[string]string{"error": view.Translate(v.lang, kpopConflictErrMsg)})
	return nil
}

// ballotVersion is the version that the editor has, or nil when the request names none.
func ballotVersion(text string) *int {
	n, err := strconv.Atoi(text)
	if err != nil {
		return nil
	}
	return &n
}

func (s *Server) kpopUploadPoster(w http.ResponseWriter, r *http.Request, v *visitor) error {
	in, err := s.openBallot(r, v)
	if err != nil {
		return err
	}
	var src io.Reader = r.Body
	var version *int
	if strings.HasPrefix(strings.ToLower(r.Header.Get("Content-Type")), "multipart/form-data") {
		if err := s.readUpload(w, r); err != nil {
			return err
		}
		defer func() { _ = r.MultipartForm.RemoveAll() }()
		file, _, err := r.FormFile("poster")
		if err != nil {
			return board.Invalid("Missing file upload.")
		}
		defer func() { _ = file.Close() }()
		src = file
		version = ballotVersion(r.FormValue("version"))
	}
	if version != nil && *version != in.ballot.Version {
		return ballotConflict(w, r, v)
	}
	data, err := io.ReadAll(io.LimitReader(src, kpopmaxxing.MaxPosterBytes+1))
	if err != nil {
		return err
	}
	if _, _, err := kpopmaxxing.ValidatePosterWebP(data); err != nil {
		return board.Invalid(err.Error())
	}
	staged, err := s.stageImage(r.Context(), bytes.NewReader(data), "poster.webp")
	if err != nil {
		return err
	}
	defer staged.Discard()
	file, err := s.saveImage(r.Context(), "", staged)
	if err != nil {
		return err
	}
	written, err := s.Store.WriteBallot(r.Context(), store.BallotWrite{
		ID: in.ballot.ID, Actor: v.actor, By: in.by, Allow: in.allow, Version: version, Poster: &file.FileID,
	})
	if errors.Is(err, store.ErrBallotConflict) {
		return ballotConflict(w, r, v)
	}
	if err != nil {
		return err
	}
	writeJSON(w, r, http.StatusOK, map[string]any{"file_id": file.FileID, "poster_version": written.PosterVersion, "url": file.SrcURL})
	return nil
}

func (s *Server) kpopUploadSlotFile(w http.ResponseWriter, r *http.Request, v *visitor) error {
	in, err := s.openBallot(r, v)
	if err != nil {
		return err
	}
	slot := strings.TrimSpace(r.PathValue("slot"))
	allow := in.slotAllow(v, slot)
	if err := allow(in.se); err != nil {
		return err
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
	staged, err := s.stageImage(r.Context(), src, files[0].Filename)
	if err != nil {
		return err
	}
	defer staged.Discard()
	file, err := s.saveImage(r.Context(), slot, staged)
	if err != nil {
		return err
	}
	written, err := s.Store.WriteBallot(r.Context(), store.BallotWrite{
		ID: in.ballot.ID, Actor: v.actor, By: in.by, Allow: allow, Version: ballotVersion(r.FormValue("version")), Put: []store.KpopBallotFile{file},
	})
	if errors.Is(err, store.ErrBallotConflict) {
		return ballotConflict(w, r, v)
	}
	if err != nil {
		return err
	}
	writeJSON(w, r, http.StatusOK, map[string]any{"slot": slot, "file_id": file.FileID, "url": file.SrcURL, "version": written.Version})
	return nil
}

func (s *Server) kpopDeleteSlotFile(w http.ResponseWriter, r *http.Request, v *visitor) error {
	in, err := s.openBallot(r, v)
	if err != nil {
		return err
	}
	slot := strings.TrimSpace(r.PathValue("slot"))
	written, err := s.Store.WriteBallot(r.Context(), store.BallotWrite{
		ID: in.ballot.ID, Actor: v.actor, By: in.by, Allow: in.slotAllow(v, slot), Version: ballotVersion(r.URL.Query().Get("version")), Delete: []string{slot},
	})
	if errors.Is(err, store.ErrBallotConflict) {
		return ballotConflict(w, r, v)
	}
	if err != nil {
		return err
	}
	writeJSON(w, r, http.StatusOK, map[string]any{"version": written.Version})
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
	return s.show(w, r, http.StatusOK, view.KpopWrappedPage(p, se.Slug, resolveSeasonTitle(se, v.lang), se.SchemaRev, wantsTestData(r, v)))
}

// wantsTestData lets admins see a season with made-up ballots.
func wantsTestData(r *http.Request, v *visitor) bool {
	return isAdmin(v) && r.URL.Query().Has("testdata")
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
		if wantsTestData(r, v) {
			se, err := s.Store.SeasonBySlug(r.Context(), slug)
			if err != nil {
				return err
			}
			snap, err := awards.Preview(se, lang)
			if err != nil {
				return err
			}
			serveGzipArtifact(w, r, pickArtifact(snap, kind), false)
			return nil
		}
		epoch := s.Store.SeasonEpoch()
		if snap := s.kpopCache.get(slug, lang, epoch); snap != nil {
			serveGzipArtifact(w, r, pickArtifact(snap, kind), immutable && q.Get("v") == strconv.Itoa(snap.Rev))
			return nil
		}
		se, err := s.Store.SeasonBySlug(r.Context(), slug)
		if err != nil {
			return err
		}
		isFrozenPublic := se.PublicResults()
		allowOpenLayout := kind == "layout" && (se.Status == "open" || se.Status == "closed") // it holds no results
		if !isFrozenPublic && !allowOpenLayout && !isAdmin(v) {
			return board.ErrNotFound
		}
		if allowOpenLayout {
			sc := decodeSeasonSchema(se)
			loc := kpopmaxxing.ResolveLocale(sc, lang)
			plan, err := s.KpopLayouts.GetOrBuild(loc, kpopmaxxing.LayoutOptions{Strategy: sc.Layout.Strategy})
			if err != nil {
				return err
			}
			w.Header().Set("Cache-Control", "private, no-cache")
			w.Header().Set("Vary", "Accept-Encoding, Cookie, Accept-Language")
			writeJSON(w, r, http.StatusOK, plan)
			return nil
		}
		snap, err := s.seasonResults(r.Context(), se, lang, epoch)
		if err != nil {
			return err
		}
		serveGzipArtifact(w, r, pickArtifact(snap, kind), isFrozenPublic && immutable && q.Get("v") == strconv.Itoa(snap.Rev))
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
	epoch := s.Store.SeasonEpoch()
	se, err := s.Store.SeasonBySlug(r.Context(), r.PathValue("season"))
	if err != nil {
		return err
	}
	isFrozenPublic := se.PublicResults()
	if !isFrozenPublic && !isAdmin(v) {
		return board.ErrNotFound
	}
	var details kpopmaxxing.DetailsView
	var wrapped kpopmaxxing.WrappedResult
	snap, err := s.seasonResults(r.Context(), se, v.lang, epoch)
	if err != nil {
		return err
	}
	if err := json.Unmarshal(snap.Details.Raw, &details); err != nil {
		return err
	}
	if err := json.Unmarshal(snap.Wrapped.Raw, &wrapped); err != nil {
		return err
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
	return s.show(w, r, http.StatusOK, view.KpopDetailsPage(p, se.Slug, resolveSeasonTitle(se, v.lang), viewData, filter))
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
				if la != "" && !strings.Contains(view.ArtistText(e), la) {
					continue
				}
				if li != "" && !strings.Contains(view.IdolText(e), li) {
					continue
				}
				if lq != "" && !strings.Contains(view.ArtistText(e)+" "+view.IdolText(e), lq) {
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

// kpopLegacyRedirect serves the links of the standalone 2026 site. The same address is a thread when a board is named f.
func (s *Server) kpopLegacyRedirect(w http.ResponseWriter, r *http.Request, v *visitor) error {
	r.SetPathValue("board", "f")
	if !s.Store.Settings().Kpopmaxxing {
		return s.thread(w, r, v)
	}
	b, err := s.Store.BallotByLegacyID(r.Context(), r.PathValue("thread"))
	if errors.Is(err, board.ErrNotFound) || b.DeletedAt != nil {
		return s.thread(w, r, v)
	}
	if err != nil {
		return err
	}
	se, err := s.Store.SeasonByID(r.Context(), b.SeasonID)
	if err != nil {
		return board.ErrNotFound
	}
	http.Redirect(w, r, "/kpopmaxxing/"+se.Slug+"#b-"+b.PublicID, http.StatusFound)
	return nil
}

func (s *Server) kpopQueueMVs(w http.ResponseWriter, r *http.Request, v *visitor) error {
	b, err := s.findBoard(v, board.RoomsSlug)
	if err != nil {
		return err
	}
	epoch := s.Store.SeasonEpoch()
	se, err := s.Store.SeasonBySlug(r.Context(), r.PathValue("season"))
	if err != nil {
		return err
	}
	if se.Status != "published" {
		return board.Invalid("Only published seasons can queue winning MVs.")
	}
	var wrapped kpopmaxxing.WrappedResult
	snap, err := s.seasonResults(r.Context(), se, "en", epoch)
	if err != nil {
		return err
	}
	if err := json.Unmarshal(snap.Wrapped.Raw, &wrapped); err != nil {
		return err
	}
	var winners [][2]string
	for _, cat := range decodeSeasonSchema(se).Categories {
		for _, nom := range cat.Nominations {
			if nom.ScoreRole != kpopmaxxing.ScoreRoleMVChart {
				continue
			}
			for _, result := range wrapped.Nominations {
				if result.Slug == nom.Slug {
					for _, e := range result.Top {
						winners = append(winners, [2]string{e.Artist, e.Name})
					}
				}
			}
		}
	}
	for _, song := range wrapped.Songs { // after the video chart, or instead of it when the season has none
		winners = append(winners, [2]string{song.Artist, song.Name})
	}
	catalog := s.Kpop.Catalog()
	var videos []string
	for _, song := range winners {
		mv, ok := kpop.MatchSong(catalog, song[0], song[1])
		if ok && mv.YouTubeID != "" && !slices.Contains(videos, mv.YouTubeID) && len(videos) < kpopQueueVideos {
			videos = append(videos, mv.YouTubeID)
		}
	}
	if len(videos) == 0 {
		return board.Invalid("The catalog has no videos of the winning songs.")
	}
	if err := r.ParseForm(); err != nil {
		return err
	}
	n := store.NewPost{Board: b.Slug, ThreadID: int64(number(r.PostForm, "room")), Staff: v.staff, Actor: v.actor, Poster: v.poster}
	link, err := s.signAndSpendCaptcha(w, r, v, b, n, func(signed store.NewPost) (added board.Link, first error) {
		for _, id := range videos {
			if !s.lookups.allow(v.actor) {
				first = cmp.Or[error](first, tooManyRequests)
				break
			}
			submission, err := s.Rooms.Prepare(r.Context(), s.Posting, signed, "https://www.youtube.com/watch?v="+id, false)
			if err == nil {
				var result rooms.SubmitResult
				if result, err = submission.Send(submission.Post); err == nil {
					added = result.Link
				}
			}
			if first == nil {
				first = err
			}
		}
		if added.ThreadID != 0 {
			return added, nil // the room keeps the videos that it took
		}
		return added, first
	})
	if err != nil {
		return err
	}
	return seeOther(w, r, fmt.Sprintf("/%s/%d", b.Slug, link.ThreadID))
}
