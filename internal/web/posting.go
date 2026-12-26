package web

import (
	"context"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"time"

	"github.com/a-h/templ"

	"github.com/rawizhere/kpmchan/internal/board"
	"github.com/rawizhere/kpmchan/internal/identity"
	"github.com/rawizhere/kpmchan/internal/posting"
	"github.com/rawizhere/kpmchan/internal/store"
	"github.com/rawizhere/kpmchan/internal/web/view"
)

const (
	uploadLimit   = 95 << 20
	uploadTimeout = 5 * time.Minute
	// Ten files at five minutes of ffmpeg each, plus the wait for a free slot.
	processTimeout = time.Hour
	formMemory     = 1 << 20
	wrongCaptcha   = board.Invalid("Капча введена неверно.")
)

// submit creates a thread or a reply.
func (s *Server) submit(w http.ResponseWriter, r *http.Request, v *visitor) error {
	b, err := s.findBoard(v, r.PathValue("board"))
	if err != nil {
		return err
	}
	var threadID int64
	if r.PathValue("thread") != "" {
		if threadID, err = pathID(r, "thread"); err != nil {
			return err
		}
	}
	return s.receive(w, r, v, b, threadID, sentForm{
		create: func() (board.Post, error) { return s.create(w, r, v, b, threadID) },
		path:   func(p board.Post) string { return fmt.Sprintf("/%s/%d#p%d", b.Slug, p.ThreadID, p.ID) },
		again: func(f view.Form) templ.Component {
			f.Icon, f.Sticker = r.PostFormValue("icon"), r.PostFormValue("sticker")
			f.Body, f.Sage = r.PostFormValue("body"), checked(r.PostForm, "sage")
			return view.PostError(s.boardFrame(v, b), f)
		},
	})
}

// sentForm is what differs between the forms that end in a post.
type sentForm struct {
	create func() (board.Post, error)
	path   func(board.Post) string
	again  func(view.Form) templ.Component
}

// receive takes a form that creates a post. Scripts get JSON, plain forms get a redirect.
func (s *Server) receive(w http.ResponseWriter, r *http.Request, v *visitor, b board.Board, threadID int64, sent sentForm) error {
	if err := s.Store.CheckBan(r.Context(), v.actor, b.Slug); err != nil {
		return err
	}
	if err := readUpload(w, r); err != nil {
		return err
	}
	defer func() { _ = r.MultipartForm.RemoveAll() }()

	if r.PostFormValue("website") != "" {
		return s.reject(w, r, v, b, threadID, sent, board.Invalid("Не удалось отправить пост."))
	}
	post, err := sent.create()
	if err != nil {
		return s.reject(w, r, v, b, threadID, sent, err)
	}
	path := sent.path(post)
	if wantsJSON(r) {
		writeJSON(w, r, http.StatusCreated, map[string]any{"id": post.ID, "url": path})
		return nil
	}
	return seeOther(w, r, path)
}

// keepOpen replaces the deadlines of ordinary requests. A passed read deadline also cancels the request context.
func keepOpen(w http.ResponseWriter, d time.Duration) error {
	rc := http.NewResponseController(w)
	deadline := time.Now().Add(d)
	return errors.Join(rc.SetReadDeadline(deadline), rc.SetWriteDeadline(deadline))
}

// readUpload gives slow connections and media processing more time than ordinary requests get.
func readUpload(w http.ResponseWriter, r *http.Request) error {
	if err := keepOpen(w, uploadTimeout); err != nil {
		return err
	}
	err := r.ParseMultipartForm(formMemory)
	if err == nil {
		return keepOpen(w, processTimeout)
	}
	if _, ok := errors.AsType[*http.MaxBytesError](err); ok {
		return err
	}
	return board.Invalid("Форма не читается. Обновите страницу.")
}

func (s *Server) create(w http.ResponseWriter, r *http.Request, v *visitor, b board.Board, threadID int64) (board.Post, error) {
	files := r.MultipartForm.File["files"]
	form := r.MultipartForm.Value
	newThread := threadID == 0
	settings := s.Store.Settings()
	var stickerID string
	if settings.Stickers {
		stickerID = r.PostFormValue("sticker")
	}
	mediaCount := len(files)
	if stickerID != "" {
		mediaCount++
	}
	if err := board.CheckText(newThread, board.NormalizeLine(r.PostFormValue("subject")), board.NormalizeBody(r.PostFormValue("body")), mediaCount); err != nil {
		return board.Post{}, err
	}
	author, tripcode, err := s.author(r)
	if err != nil {
		return board.Post{}, err
	}
	var icon string
	if settings.Icons {
		icon = r.PostFormValue("icon")
		if err := board.CheckIcon(icon); err != nil {
			return board.Post{}, err
		}
	}
	if err := s.spendCaptcha(w, r, v, b, newThread); err != nil {
		return board.Post{}, err
	}
	uploads := make([]posting.Upload, len(files))
	for i, f := range files {
		uploads[i] = posting.Upload{Name: f.Filename, Spoiler: len(form["spoiler"]) > 0, Open: opener(f)}
	}
	return s.Posting.Create(r.Context(), store.NewPost{
		Board: b.Slug, ThreadID: threadID,
		Subject: r.PostFormValue("subject"), Body: r.PostFormValue("body"),
		Sage: checked(r.PostForm, "sage"), Capcode: checked(r.PostForm, "capcode"),
		Author: author, Tripcode: tripcode, Icon: icon, StickerID: stickerID,
		Actor: v.actor, Poster: v.poster, Staff: v.staff,
	}, uploads)
}

func (s *Server) author(r *http.Request) (name, tripcode string, err error) {
	if !s.Store.Settings().Names {
		return "", "", nil
	}
	name, password, err := board.SplitName(r.PostFormValue("name"))
	if err != nil {
		return "", "", err
	}
	return name, s.hasher.Tripcode(password), nil
}

func opener(f *multipart.FileHeader) func() (io.ReadCloser, error) {
	return func() (io.ReadCloser, error) { return f.Open() }
}

func (s *Server) ensurePoster(w http.ResponseWriter, v *visitor) {
	if v.poster == nil {
		token := identity.NewToken()
		v.poster = identity.TokenHash(token)
		s.setCookie(w, posterCookie, token, posterLifetime)
	}
}

func (s *Server) react(w http.ResponseWriter, r *http.Request, v *visitor) error {
	ctx := r.Context()
	p, err := s.visiblePost(r, v)
	if err != nil {
		return err
	}
	b, err := s.findBoard(v, p.Board)
	if err != nil {
		return err
	}
	if !s.canPost(v, b) {
		return board.ErrForbidden
	}
	if err = s.Store.CheckBan(ctx, v.actor, p.Board); err != nil {
		return err
	}
	s.ensurePoster(w, v)
	p, err = s.Posting.React(ctx, p.ID, v.poster, r.PostFormValue("emoji"))
	if err != nil {
		return err
	}
	if wantsJSON(r) {
		writeJSON(w, r, http.StatusOK, p.Reactions)
		return nil
	}
	return seeOther(w, r, board.Link{Board: p.Board, ThreadID: p.ThreadID, PostID: p.ID}.Path())
}

// spendCaptcha checks the answer before any file is processed.
func (s *Server) spendCaptcha(w http.ResponseWriter, r *http.Request, v *visitor, b board.Board, newThread bool) error {
	if v.staff.RoleOn(b.Slug) >= board.Janitor {
		return nil
	}
	s.ensurePoster(w, v)
	if !s.Store.Settings().Captcha {
		return nil
	}
	if answer := r.PostFormValue("captcha"); answer != "" {
		if !s.Captcha.Verify(r.PostFormValue("captcha_id"), answer) {
			return wrongCaptcha
		}
		return s.Store.GrantPass(r.Context(), v.poster)
	}
	has, err := s.Store.HasPass(r.Context(), v.poster, newThread)
	if err == nil && !has {
		return board.ErrCaptchaNeeded
	}
	return err
}

// reject returns the form with the typed text and a fresh captcha when it is needed.
func (s *Server) reject(w http.ResponseWriter, r *http.Request, v *visitor, b board.Board, threadID int64, sent sentForm, cause error) error {
	status, text := explain(r.Context(), cause)
	if status == http.StatusInternalServerError || errors.Is(cause, context.Canceled) {
		return cause
	}
	text = view.TranslateError(v.lang, text)
	f, err := s.form(r.Context(), v, b, threadID)
	if err != nil {
		return err
	}
	if wantsJSON(r) {
		// An empty captcha tells the page to hide the solved one. Errors from other places leave it alone.
		writeJSON(w, r, status, map[string]string{"error": text, "captcha": f.CaptchaID})
		return nil
	}
	f.Error, f.Name, f.Subject = text, r.PostFormValue("name"), r.PostFormValue("subject")
	return s.show(w, r, status, sent.again(*f))
}

func (s *Server) report(w http.ResponseWriter, r *http.Request, v *visitor) error {
	p, err := s.visiblePost(r, v)
	if err != nil {
		return err
	}
	if err := s.Store.CheckBan(r.Context(), v.actor, p.Board); err != nil {
		return err
	}
	if err := s.Store.Report(r.Context(), p.ID, v.actor, board.NormalizeLine(r.PostFormValue("reason"))); err != nil {
		return err
	}
	if wantsJSON(r) {
		writeJSON(w, r, http.StatusOK, map[string]string{"message": view.TranslateError(v.lang, "Жалоба отправлена")})
		return nil
	}
	return s.show(w, r, http.StatusOK, view.Message(s.page(v, "Жалоба"), "Жалоба отправлена", "Модераторы её посмотрят."))
}

func (s *Server) deleteOwn(w http.ResponseWriter, r *http.Request, v *visitor) error {
	p, err := s.visiblePost(r, v)
	if err != nil {
		return err
	}
	removed, err := s.Posting.DeleteOwn(r.Context(), p.ID, v.poster)
	if err != nil {
		return err
	}
	if wantsJSON(r) {
		writeJSON(w, r, http.StatusOK, map[string]any{"deleted": p.ID, "url": afterRemoval(p, removed)})
		return nil
	}
	return seeOther(w, r, afterRemoval(p, removed))
}

// afterRemoval leads back to the thread, or to the board when the thread is gone.
func afterRemoval(p board.Post, removed []store.Removed) string {
	for _, gone := range removed {
		if gone.PostID == p.ThreadID {
			return "/" + p.Board + "/"
		}
	}
	return fmt.Sprintf("/%s/%d", p.Board, p.ThreadID)
}
