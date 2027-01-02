package web

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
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
	"github.com/rawizhere/pabochan/internal/rooms"
	"github.com/rawizhere/pabochan/internal/store"
	"github.com/rawizhere/pabochan/internal/web/view"
)

const (
	kpopCookiePrefix = "kpop_edit_"
	kpopQueueVideos  = 10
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
	if snap := s.kpopCache.get(se.Slug, lang, epoch); snap != nil {
		return snap, nil
	}
	key := kpopCacheKey(se.Slug, lang) + ":" + strconv.FormatUint(epoch, 10)
	res, err, _ := s.kpopCache.flights.Do(key, func() (any, error) {
		shared, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
		defer cancel()
		snap, err := awards.Results(shared, s.Store, s.Kpop, se, lang)
		if err == nil && se.PublicResults() {
			s.kpopCache.set(se.Slug, lang, snap, epoch)
		}
		return snap, err
	})
	if err != nil {
		return nil, err
	}
	return res.(*kpopmaxxing.FrozenSnapshot), nil
}

func isAdmin(v *visitor) bool {
	return v.staff != nil && v.staff.IsAdmin
}

func (s *Server) kpopOnly(next handler) handler {
	return func(w http.ResponseWriter, r *http.Request, v *visitor) error {
		if !s.Store.Settings().Kpopmaxxing && !isAdmin(v) { // admins set up a season before the switch
			return board.ErrNotFound
		}
		return next(w, r, v)
	}
}

func (s *Server) kpopPage(v *visitor, title string) view.Page {
	p := s.page(v, title)
	p.Current = board.KpopmaxxingSlug
	return p
}

func (s *Server) kpopHomeCard(ctx context.Context) (templ.Component, error) {
	settings := s.Store.Settings()
	if !settings.Kpopmaxxing || !settings.KpopmaxxingHome {
		return nil, nil
	}
	seasons, err := s.Store.ListSeasons(ctx)
	if err != nil {
		return nil, err
	}
	var items []view.KpopSeasonSummary
	for _, se := range seasons {
		if se.Status != "draft" && se.Status != "archived" && len(items) < 3 {
			items = append(items, seasonSummary(se, view.LangOf(ctx)))
		}
	}
	if len(items) == 0 {
		return nil, nil
	}
	return view.KpopHomeCard(items), nil
}

func seasonSummary(se store.KpopSeason, lang string) view.KpopSeasonSummary {
	return view.KpopSeasonSummary{
		Slug: se.Slug, Title: resolveSeasonTitle(se, lang), Status: se.Status, MinFill: se.MinFill, Rev: se.SchemaRev,
		Open: awards.Open(se, time.Now()), OpensAt: se.OpensAt, DeadlineAt: se.DeadlineAt, Playlist: se.PlaylistURL,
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

func (s *Server) kpopSeasons(w http.ResponseWriter, r *http.Request, v *visitor) error {
	var bookmarks []view.KpopBookmark
	q := r.URL.Query()
	artist, title := truncateRunes(board.NormalizeLine(q.Get("artist")), 100), truncateRunes(board.NormalizeLine(q.Get("title")), 100)
	if artist != "" && title != "" {
		bookmarks = s.addBookmark(w, r, view.KpopBookmark{Artist: artist, Title: title})
	}
	seasons, err := s.Store.ListSeasons(r.Context())
	if err != nil {
		return err
	}
	items := make([]view.KpopSeasonSummary, 0, len(seasons))
	for _, se := range seasons {
		if se.Status != "draft" || isAdmin(v) {
			items = append(items, seasonSummary(se, v.lang))
		}
	}
	p := s.kpopPage(v, view.Translate(v.lang, "Kpopmaxxing"))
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
			Excluded: b.Excluded, Counted: counted,
		}
		if id := in.Ballots[i].PosterFileID; id != nil {
			if f, ok := files[*id]; ok {
				row.PosterPath, row.PosterThumb = "/media/"+f.SourceName(), "/thumb/"+f.ThumbName()
			}
		}
		rows = append(rows, row)
	}
	p := s.kpopPage(v, resolveSeasonTitle(se, v.lang))
	var queue *view.KpopQueue
	if se.Status == "published" && p.Rooms {
		if queue, err = s.kpopQueueForm(r.Context(), v); err != nil {
			return err
		}
	}
	return s.show(w, r, http.StatusOK, view.KpopSeasonPage(p, seasonSummary(se, v.lang), rows, queue))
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

func (s *Server) kpopWrapped(w http.ResponseWriter, r *http.Request, v *visitor) error {
	se, err := s.Store.SeasonBySlug(r.Context(), r.PathValue("season"))
	if err != nil {
		return err
	}
	if se.Status != "published" && se.Status != "archived" && !isAdmin(v) {
		return board.ErrNotFound
	}
	p := s.kpopPage(v, resolveSeasonTitle(se, v.lang))
	if css := kpopStoryCSS(se.Slug); css != "" {
		return s.show(w, r, http.StatusOK, view.KpopStoryPage(p, seasonSummary(se, v.lang), css, wantsTestData(r, v)))
	}
	return s.show(w, r, http.StatusOK, view.KpopWrappedPage(p, se.Slug, resolveSeasonTitle(se, v.lang), se.SchemaRev, wantsTestData(r, v)))
}

// wantsTestData lets admins see a season with made-up ballots.
func wantsTestData(r *http.Request, v *visitor) bool {
	return isAdmin(v) && r.URL.Query().Has("testdata")
}

// Who may keep a copy of an artifact, and for how long.
const (
	cacheForever = "public, max-age=31536000, immutable"
	cacheChecked = "private, no-cache"
	cacheNever   = "private, no-store"
)

func (s *Server) kpopArtifact(kind string) handler {
	return func(w http.ResponseWriter, r *http.Request, v *visitor) error {
		slug, q := r.PathValue("season"), r.URL.Query()
		lang := v.lang
		versioned := slices.Contains([]string{"en", "ru", "ko"}, q.Get("lang"))
		if versioned {
			lang = q.Get("lang")
		}
		serve := func(snap *kpopmaxxing.FrozenSnapshot) error {
			cache := cacheChecked
			if versioned && q.Get("v") == view.KpopVersion(snap.Rev) {
				cache = cacheForever
			}
			serveArtifact(w, r, pickArtifact(snap, kind), cache)
			return nil
		}
		epoch := s.Store.SeasonEpoch()
		if snap := s.kpopCache.get(slug, lang, epoch); snap != nil && !wantsTestData(r, v) {
			return serve(snap)
		}
		se, err := s.Store.SeasonBySlug(r.Context(), slug)
		if err != nil {
			return err
		}
		switch {
		case wantsTestData(r, v):
			snap, err := awards.Preview(se, lang)
			if err != nil {
				return err
			}
			serveArtifact(w, r, pickArtifact(snap, kind), cacheNever)
			return nil
		case kind == "layout" && (se.Status == "open" || se.Status == "closed"): // it holds no results
			sc, err := awards.Schema(se)
			if err != nil {
				return err
			}
			plan, err := kpopmaxxing.BuildLayout(sc, lang)
			if err != nil {
				return err
			}
			w.Header().Set("Cache-Control", cacheChecked)
			writeJSON(w, r, http.StatusOK, plan)
			return nil
		case !se.PublicResults() && !isAdmin(v):
			return board.ErrNotFound
		}
		snap, err := s.seasonResults(r.Context(), se, lang, epoch)
		if err != nil {
			return err
		}
		if !se.PublicResults() {
			serveArtifact(w, r, pickArtifact(snap, kind), cacheNever)
			return nil
		}
		return serve(snap)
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

func serveArtifact(w http.ResponseWriter, r *http.Request, art kpopmaxxing.GzipArtifact, cache string) {
	h := w.Header()
	h.Set("Content-Type", "application/json; charset=utf-8")
	h.Set("Cache-Control", cache)
	h.Set("Vary", "Accept-Encoding, Cookie, Accept-Language")
	if cache == cacheForever {
		h.Set("Vary", "Accept-Encoding")
	}
	if cache != cacheNever {
		h.Set("ETag", art.ETag)
		if r.Header.Get("If-None-Match") == art.ETag {
			w.WriteHeader(http.StatusNotModified)
			return
		}
	}
	body := art.Raw
	if strings.Contains(r.Header.Get("Accept-Encoding"), "gzip") {
		h.Set("Content-Encoding", "gzip")
		body = art.Gzip
	}
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(body)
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
	snap, err := s.seasonResults(r.Context(), se, v.lang, epoch)
	if err != nil {
		return err
	}
	details := snap.View
	q := r.URL.Query()
	gen, _ := strconv.Atoi(q.Get("gen"))
	filter := kpopmaxxing.DetailsFilter{
		Voter:  strings.TrimSpace(q.Get("voter")),
		Artist: strings.TrimSpace(q.Get("artist")),
		Idol:   strings.TrimSpace(q.Get("idol")),
		Gen:    gen,
		Query:  strings.TrimSpace(q.Get("q")),
	}
	totalAnswers := 0
	for _, person := range details.People {
		totalAnswers += person.Answers
	}
	totalNominations := 0
	for _, g := range details.Groups {
		totalNominations += len(g.Nominations)
	}
	viewData := view.KpopDetailsData{
		Details:          details.Filter(filter),
		Generations:      snap.Results.Generations,
		Agencies:         snap.Results.Agencies,
		TotalAnswers:     totalAnswers,
		TotalArtists:     len(details.Artists),
		TotalNominations: totalNominations,
	}
	p := s.kpopPage(v, resolveSeasonTitle(se, v.lang))
	return s.show(w, r, http.StatusOK, view.KpopDetailsPage(p, se.Slug, resolveSeasonTitle(se, v.lang), viewData, filter))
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
	snap, err := s.seasonResults(r.Context(), se, "en", epoch)
	if err != nil {
		return err
	}
	wrapped := snap.Results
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
