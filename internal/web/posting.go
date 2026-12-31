package web

import (
	"context"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/a-h/templ"

	"github.com/rawizhere/pabochan/internal/board"
	"github.com/rawizhere/pabochan/internal/identity"
	"github.com/rawizhere/pabochan/internal/posting"
	"github.com/rawizhere/pabochan/internal/store"
	"github.com/rawizhere/pabochan/internal/web/view"
)

const (
	uploadLimit   = 95 << 20
	uploadTimeout = 5 * time.Minute
	// Ten files at five minutes of ffmpeg each, plus the wait for a free slot.
	processTimeout = time.Hour
	formMemory     = 1 << 20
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
		create: func() (board.Link, error) { return s.create(w, r, v, b, threadID) },
		path:   func(p board.Link) string { return fmt.Sprintf("/%s/%d#p%d", b.Slug, p.ThreadID, p.PostID) },
		again: func(f view.Form) templ.Component {
			f.Icon, f.Sticker = r.PostFormValue("icon"), r.PostFormValue("sticker")
			f.Body, f.Sage = r.PostFormValue("body"), checked(r.PostForm, "sage")
			f.VideoURL = strings.TrimSpace(r.PostFormValue("video_url"))
			f.VideoRotate, _ = strconv.Atoi(r.PostFormValue("video_rotate"))
			return view.PostError(s.boardFrame(v, b), f)
		},
	})
}

// sentForm describes a post or video submission.
type sentForm struct {
	create func() (board.Link, error)
	path   func(board.Link) string
	again  func(view.Form) templ.Component
	notice func() string
}

// Scripts get JSON, plain forms get a redirect.
func (s *Server) receive(w http.ResponseWriter, r *http.Request, v *visitor, b board.Board, threadID int64, sent sentForm) error {
	if err := v.staff.MayPost(b, s.Store.Settings().Posting); err != nil {
		return err
	}
	if err := s.Store.CheckBan(r.Context(), v.actor, b.Slug); err != nil {
		return err
	}
	if err := s.readUpload(w, r); err != nil {
		return err
	}
	defer func() { _ = r.MultipartForm.RemoveAll() }()

	if err := s.admission.checkHoneypot(r); err != nil {
		return s.reject(w, r, v, b, threadID, sent, err)
	}
	post, err := sent.create()
	if err != nil {
		return s.reject(w, r, v, b, threadID, sent, err)
	}
	path := sent.path(post)
	if wantsJSON(r) {
		answer := map[string]any{"url": path}
		if post.PostID != 0 {
			answer["id"] = post.PostID
		}
		if sent.notice != nil {
			if msg := sent.notice(); msg != "" {
				answer["notice"] = msg
			}
		}
		writeJSON(w, r, http.StatusCreated, answer)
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
func (s *Server) readUpload(w http.ResponseWriter, r *http.Request) error {
	select {
	case s.uploads <- struct{}{}:
		defer func() { <-s.uploads }()
	default:
		return errBusy
	}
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
	return board.Invalid("Could not read the form. Reload the page.")
}

func (s *Server) create(w http.ResponseWriter, r *http.Request, v *visitor, b board.Board, threadID int64) (board.Link, error) {
	settings := s.Store.Settings()
	if threadID != 0 && settings.ReplyLimit && v.staff.RoleOn(b.Slug) < board.Janitor && !s.replies.allow(v.actor) {
		return board.Link{}, board.TooFast{}
	}
	n := store.NewPost{
		Board: b.Slug, ThreadID: threadID, Staff: v.staff,
		Subject: r.PostFormValue("subject"), Body: r.PostFormValue("body"),
		Sage: checked(r.PostForm, "sage"), Capcode: checked(r.PostForm, "capcode"),
	}
	if settings.Stickers {
		n.StickerID = r.PostFormValue("sticker")
	}
	if settings.Icons {
		n.Icon = r.PostFormValue("icon")
	}
	uploads := formUploads(r)
	if err := s.Posting.Check(r.Context(), n, uploads); err != nil {
		return board.Link{}, err
	}
	return s.signAndSpendCaptcha(w, r, v, b, n, func(signed store.NewPost) (board.Link, error) {
		return s.Posting.Create(r.Context(), signed, uploads)
	})
}

func formUploads(r *http.Request) []posting.Upload {
	spoiler := r.PostFormValue("spoiler") != ""
	var uploads []posting.Upload
	for _, f := range r.MultipartForm.File["files"] {
		uploads = append(uploads, posting.Upload{Name: f.Filename, Spoiler: spoiler, Open: opener(f)})
	}
	if link := strings.TrimSpace(r.PostFormValue("video_url")); link != "" {
		video := posting.Upload{URL: link, Spoiler: spoiler}
		if strings.TrimSpace(r.PostFormValue("video_rotate")) != "" {
			video.Rotate = number(r.PostForm, "video_rotate")
		}
		uploads = append(uploads, video)
	}
	return uploads
}

func (s *Server) signAndSpendCaptcha(w http.ResponseWriter, r *http.Request, v *visitor, b board.Board, n store.NewPost, write func(signed store.NewPost) (board.Link, error)) (board.Link, error) {
	var err error
	if n.Author, n.Tripcode, err = s.author(r); err != nil {
		return board.Link{}, err
	}
	s.ensurePoster(w, v)
	passOptional, attempt, err := s.admission.admit(r, v, b, n.ThreadID == 0, n.Body)
	if err != nil {
		return board.Link{}, err
	}
	n.PassOptional, n.Actor, n.Poster = passOptional, v.actor, v.poster
	link, err := write(n)
	if err != nil {
		s.admission.release(attempt)
	}
	return link, err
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
		v.poster, v.newcomer = identity.TokenHash(token), true
		s.setCookie(w, posterCookie, token, posterLifetime)
	}
}

func (s *Server) postTarget(r *http.Request, v *visitor) (board.Link, board.Board, error) {
	id, err := pathID(r, "id")
	if err != nil {
		return board.Link{}, board.Board{}, err
	}
	post, err := s.Store.PostLink(r.Context(), id)
	if err != nil {
		return post, board.Board{}, err
	}
	b, err := s.findBoard(v, post.Board)
	return post, b, err
}

func (s *Server) writablePost(r *http.Request, v *visitor) (board.Link, error) {
	p, b, err := s.postTarget(r, v)
	if err != nil {
		return p, err
	}
	if !s.canPost(v, b) {
		return p, board.ErrForbidden
	}
	return p, s.Store.CheckBan(r.Context(), v.actor, p.Board)
}

func (s *Server) react(w http.ResponseWriter, r *http.Request, v *visitor) error {
	ctx := r.Context()
	p, err := s.writablePost(r, v)
	if err != nil {
		return err
	}
	s.ensurePoster(w, v)
	counts, err := s.Posting.React(ctx, p, v.poster, r.PostFormValue("emoji"))
	if err != nil {
		return err
	}
	if wantsJSON(r) {
		writeJSON(w, r, http.StatusOK, counts)
		return nil
	}
	return seeOther(w, r, p.Path())
}

func (s *Server) votePoll(w http.ResponseWriter, r *http.Request, v *visitor) error {
	ctx := r.Context()
	p, err := s.writablePost(r, v)
	if err != nil {
		return err
	}
	optionID, err := strconv.ParseInt(r.PostFormValue("option"), 10, 64)
	if err != nil || optionID <= 0 {
		return board.Invalid("Choose a poll option.")
	}
	poll, err := s.Posting.VotePoll(ctx, p, optionID, v.actor)
	if err != nil {
		return err
	}
	if wantsJSON(r) {
		writeJSON(w, r, http.StatusOK, poll)
		return nil
	}
	return seeOther(w, r, p.Path())
}

// reject returns the form with the typed text and a fresh captcha when it is needed.
func (s *Server) reject(w http.ResponseWriter, r *http.Request, v *visitor, b board.Board, threadID int64, sent sentForm, cause error) error {
	status, text := explain(r.Context(), cause)
	if status == http.StatusInternalServerError || errors.Is(cause, context.Canceled) {
		return cause
	}
	f, err := s.form(r.Context(), v, b, threadID)
	if err != nil {
		return err
	}
	f.Stamp = s.admission.stampAfterError(r)
	if wantsJSON(r) {
		// An empty captcha tells the page to hide the solved one. Errors from other places leave it alone.
		writeJSON(w, r, status, map[string]string{"error": text, "captcha": f.CaptchaID, "form_ts": f.Stamp})
		return nil
	}
	f.Error, f.Name, f.Subject = text, r.PostFormValue("name"), r.PostFormValue("subject")
	return s.show(w, r, status, sent.again(*f))
}

func (s *Server) report(w http.ResponseWriter, r *http.Request, v *visitor) error {
	p, _, err := s.postTarget(r, v)
	if err != nil {
		return err
	}
	if err := s.Store.CheckBan(r.Context(), v.actor, p.Board); err != nil {
		return err
	}
	if err := s.Store.Report(r.Context(), p.PostID, v.actor, board.NormalizeLine(r.PostFormValue("reason"))); err != nil {
		return err
	}
	if wantsJSON(r) {
		writeJSON(w, r, http.StatusOK, map[string]string{"message": view.Translate(v.lang, "Report sent")})
		return nil
	}
	return s.show(w, r, http.StatusOK, view.Message(s.page(v, view.Translate(v.lang, "Report")), "Report sent", "Moderators will review it."))
}

func (s *Server) deleteOwn(w http.ResponseWriter, r *http.Request, v *visitor) error {
	p, _, err := s.postTarget(r, v)
	if err != nil {
		return err
	}
	removed, err := s.Posting.DeleteOwn(r.Context(), p.PostID, v.poster)
	if err != nil {
		return err
	}
	if wantsJSON(r) {
		writeJSON(w, r, http.StatusOK, map[string]any{"deleted": p.PostID, "url": afterRemoval(p, removed)})
		return nil
	}
	return seeOther(w, r, afterRemoval(p, removed))
}

// afterRemoval leads back to the thread, or to the board when the thread is gone.
func afterRemoval(p board.Link, removed []store.Removed) string {
	for _, gone := range removed {
		if gone.PostID == p.ThreadID {
			return "/" + p.Board + "/"
		}
	}
	return fmt.Sprintf("/%s/%d", p.Board, p.ThreadID)
}
