package web

import (
	"context"
	"crypto/sha256"
	"errors"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/rawizhere/pabochan/internal/awards"
	"github.com/rawizhere/pabochan/internal/board"
	"github.com/rawizhere/pabochan/internal/kpop"
	"github.com/rawizhere/pabochan/internal/kpopmaxxing"
	"github.com/rawizhere/pabochan/internal/store"
	"github.com/rawizhere/pabochan/internal/web/view"
)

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

func ownsBallot(r *http.Request, b store.KpopBallot) bool {
	c, err := r.Cookie(kpopCookiePrefix + b.PublicID)
	if err != nil || c.Value == "" {
		return false
	}
	return kpopmaxxing.VerifyEditSecret(c.Value, b.EditSecretHash)
}

// loadBallot finds the ballot of an editor page and what the visitor is to it.
func (s *Server) loadBallot(r *http.Request, v *visitor) (store.KpopSeason, store.KpopBallot, awards.Voter, error) {
	se, err := s.Store.SeasonBySlug(r.Context(), r.PathValue("season"))
	if err != nil {
		return store.KpopSeason{}, store.KpopBallot{}, awards.Voter{}, err
	}
	b, err := s.Store.BallotByPublicID(r.Context(), r.PathValue("public_id"))
	if err != nil || b.SeasonID != se.ID {
		return store.KpopSeason{}, store.KpopBallot{}, awards.Voter{}, board.ErrNotFound
	}
	voter := awards.Voter{Actor: v.actor, Staff: v.staff, Owner: ownsBallot(r, b)}
	if !voter.Owner && !isAdmin(v) {
		return store.KpopSeason{}, store.KpopBallot{}, awards.Voter{}, board.ErrForbidden
	}
	return se, b, voter, nil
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
	b, secret, err := awards.CreateBallot(r.Context(), s.Store, se.ID, r.PostForm.Get("author_nick"))
	if err != nil {
		return err
	}
	s.setBallotCookie(w, se.Slug, b.PublicID, secret)
	return seeOther(w, r, ballotPath(se, b)+"?new=1")
}

func ballotPath(se store.KpopSeason, b store.KpopBallot) string {
	return "/kpopmaxxing/" + se.Slug + "/edit/" + b.PublicID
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
	return seeOther(w, r, ballotPath(se, b))
}

// kpopEditBallot shows the recovery link once, because it is as good as the cookie.
func (s *Server) kpopEditBallot(w http.ResponseWriter, r *http.Request, v *visitor) error {
	se, b, voter, err := s.loadBallot(r, v)
	if err != nil {
		return err
	}
	recovery := ""
	if c, err := r.Cookie(kpopCookiePrefix + b.PublicID); err == nil && voter.Owner && r.URL.Query().Has("new") {
		recovery = s.site.BaseURL + "/kpopmaxxing/" + se.Slug + "/edit/s/" + c.Value
	}
	return s.showBallot(w, r, v, http.StatusOK, se, b, voter, recovery, "")
}

func (s *Server) showBallot(w http.ResponseWriter, r *http.Request, v *visitor, status int, se store.KpopSeason, b store.KpopBallot, voter awards.Voter, recovery, message string) error {
	w.Header().Set("Cache-Control", "private, no-store")
	sc, err := awards.Schema(se)
	if err != nil {
		return err
	}
	st, err := awards.State(b)
	if err != nil {
		return err
	}
	files, err := s.Store.ListBallotFiles(r.Context(), b.ID)
	if err != nil {
		return err
	}
	poster := ""
	if b.PosterFileID != nil {
		posters, err := s.Store.FilesByIDs(r.Context(), []int64{*b.PosterFileID})
		if err != nil {
			return err
		}
		if f, ok := posters[*b.PosterFileID]; ok {
			poster = "/media/" + f.SourceName()
		}
	}
	images, auto := s.slotImages(sc, st, files)
	items, access := kpopmaxxing.FillItems(sc), voter.Access(se, time.Now())
	p := s.kpopPage(v, resolveSeasonTitle(se, v.lang))
	return s.show(w, r, status, view.KpopEditor(p, view.KpopEditorData{
		SeasonSlug: se.Slug, SeasonTitle: resolveSeasonTitle(se, v.lang), SchemaRev: se.SchemaRev,
		PublicID: b.PublicID, AuthorNick: b.AuthorNick, Version: b.Version, Shape: kpopmaxxing.Shape(sc),
		Theme: st.Theme, Texts: st.Texts, SlotFiles: images, AutoSlots: auto, Crops: st.Slots,
		Bookmarks: bookmarksFor(readBookmarks(r), sc, st), Themes: sc.Themes, Categories: kpopmaxxing.ResolveLocale(sc, v.lang).Categories,
		RecoveryURL: recovery, PosterPath: poster, Error: message,
		ReadOnly: access != awards.FullAccess, AvatarOnly: access == awards.AvatarOnly,
		FillPercent: kpopmaxxing.ComputeFillPercent(sc, st), FilledSlots: kpopmaxxing.CountFilled(items, st.Texts), TotalSlots: len(items), MinFill: sc.MinFill,
	}))
}

// ballotPictures are the pictures that a saved ballot shows now.
func (s *Server) ballotPictures(ctx context.Context, se store.KpopSeason, publicID string) (images map[string]string, auto map[string]bool, err error) {
	sc, err := awards.Schema(se)
	if err != nil {
		return nil, nil, err
	}
	b, err := s.Store.BallotByPublicID(ctx, publicID)
	if err != nil {
		return nil, nil, err
	}
	st, err := awards.State(b)
	if err != nil {
		return nil, nil, err
	}
	files, err := s.Store.ListBallotFiles(ctx, b.ID)
	if err != nil {
		return nil, nil, err
	}
	images, auto = s.slotImages(sc, st, files)
	return images, auto, nil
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

// readBallotEdit reads a form of the editor, or a part of one, and stores its pictures. The cleanup takes them if the edit is refused.
func (s *Server) readBallotEdit(w http.ResponseWriter, r *http.Request) (awards.BallotEdit, error) {
	e := awards.BallotEdit{Fields: make(map[string]string)}
	read := r.ParseForm
	if strings.HasPrefix(r.Header.Get("Content-Type"), "multipart/") {
		read = func() error { return s.readUpload(w, r) }
	}
	if err := read(); err != nil {
		return e, err
	}
	var err error
	if e.Version, err = strconv.Atoi(r.PostForm.Get("version")); err != nil {
		return e, board.Invalid("The request has no ballot version.")
	}
	e.Shape, e.Clear = r.PostForm.Get("shape"), r.PostForm["clear"]
	if slot := r.PostForm.Get("bookmark-slot"); slot != "" {
		e.Bookmark = &awards.Bookmark{Slot: slot, Artist: r.PostForm.Get("bookmark-artist"), Title: r.PostForm.Get("bookmark-title")}
		return e, nil
	}
	for name, values := range r.PostForm {
		if name != "version" && name != "shape" && name != "clear" {
			e.Fields[name] = values[0]
		}
	}
	if r.MultipartForm == nil {
		return e, nil
	}
	for name, files := range r.MultipartForm.File {
		slot, cover := strings.CutPrefix(name, "file-")
		if files[0].Size == 0 || !cover && name != "poster" {
			continue
		}
		src, err := files[0].Open()
		if err != nil {
			return e, err
		}
		if !cover {
			err = checkPoster(src)
		}
		var id int64
		var link string
		if err == nil {
			id, link, err = s.saveImage(r.Context(), src, files[0].Filename)
		}
		_ = src.Close()
		if err != nil {
			return e, err
		}
		if cover {
			e.Put = append(e.Put, store.KpopBallotFile{Slot: slot, FileID: id, SrcURL: link})
		} else {
			e.Poster = &id
		}
	}
	return e, nil
}

func checkPoster(src io.ReadSeeker) error {
	data, err := io.ReadAll(io.LimitReader(src, kpopmaxxing.MaxPosterBytes+1))
	if err != nil {
		return err
	}
	if err := kpopmaxxing.ValidatePoster(data); err != nil {
		return board.Invalid(err.Error())
	}
	_, err = src.Seek(0, io.SeekStart)
	return err
}

// saveImage stores an uploaded picture and returns its id and address.
func (s *Server) saveImage(ctx context.Context, src io.Reader, name string) (int64, string, error) {
	staged, err := s.Library.Stage(ctx, src, name, s.Store.Settings())
	if err != nil {
		return 0, "", err
	}
	defer staged.Discard()
	if staged.File.Kind != board.KindImage {
		return 0, "", board.Invalid("Only image files are allowed.")
	}
	id, err := s.Store.SaveFile(ctx, staged.File, staged.Keep)
	return id, "/media/" + staged.File.SourceName(), err
}

// kpopSaveBallot takes every change of a ballot: answers, pictures to add or clear, a release from the calendar and the poster.
func (s *Server) kpopSaveBallot(w http.ResponseWriter, r *http.Request, v *visitor) error {
	if err := s.Store.CheckBan(r.Context(), v.actor, ""); err != nil {
		return err
	}
	se, b, voter, err := s.loadBallot(r, v)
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
	written, err := awards.EditBallot(r.Context(), s.Store, b.ID, voter, edit)
	if errors.Is(err, store.ErrBallotConflict) {
		message := view.Translate(v.lang, "This ballot was modified elsewhere. Reload to get the latest version.")
		if wantsJSON(r) {
			writeJSON(w, r, http.StatusConflict, map[string]string{"error": message})
			return nil
		}
		if b, err = s.Store.BallotByPublicID(r.Context(), b.PublicID); err != nil {
			return err
		}
		return s.showBallot(w, r, v, http.StatusConflict, se, b, voter, "", message)
	}
	if err != nil {
		return err
	}
	if !wantsJSON(r) {
		return seeOther(w, r, ballotPath(se, b))
	}
	pictures, auto, err := s.ballotPictures(r.Context(), se, b.PublicID)
	if err != nil {
		return err
	}
	writeJSON(w, r, http.StatusOK, map[string]any{"version": written.Version, "pictures": pictures, "auto": auto})
	return nil
}
