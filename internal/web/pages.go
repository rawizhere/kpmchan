package web

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strconv"

	"github.com/a-h/templ"

	"github.com/rawizhere/pabochan/internal/board"
	"github.com/rawizhere/pabochan/internal/web/view"
)

const homeThreads = 12

var allBoards = board.Board{Slug: board.All, Title: "All boards", Accent: "silver"}

func (s *Server) home(w http.ResponseWriter, r *http.Request, v *visitor) error {
	latest, err := s.cards(r.Context(), "home", board.All, homeThreads)
	if err != nil {
		return err
	}
	upcoming, err := s.upcomingReleases(r.Context())
	if err != nil {
		return err
	}
	kpopCard, err := s.kpopHomeCard(r.Context())
	if err != nil {
		return err
	}
	p := s.page(v, "")
	p.KpopHome = kpopCard
	p.Description = view.Translate(view.LangOf(r.Context()), "Anonymous imageboard about K-pop and everything else")
	return s.show(w, r, http.StatusOK, view.Home(p, latest.html, upcoming))
}

func (s *Server) cards(ctx context.Context, key, slug string, limit int) (fragment, error) {
	return s.fragment(ctx, key, func(ctx context.Context) (fragment, templ.Component, error) {
		threads, err := s.Store.Catalog(ctx, slug, limit)
		return fragment{}, view.Cards(threads, s.Store.Boards(), slug == board.All), err
	})
}

func (s *Server) addSlash(w http.ResponseWriter, r *http.Request, v *visitor) error {
	b, err := s.boardOrAll(v, r.PathValue("board"))
	if err != nil {
		return err
	}
	http.Redirect(w, r, "/"+b.Slug+"/", http.StatusMovedPermanently)
	return nil
}

func (s *Server) boardOrAll(v *visitor, slug string) (board.Board, error) {
	if slug == board.All {
		return allBoards, nil
	}
	return s.findBoard(v, slug)
}

func (s *Server) boardFrame(v *visitor, b board.Board) view.Page {
	p := s.page(v, "/"+b.Slug+"/ "+b.Title)
	p.Accent, p.Current, p.Description = b.Accent, b.Slug, b.Description
	return p
}

func (s *Server) boardPage(w http.ResponseWriter, r *http.Request, v *visitor) error {
	b, err := s.boardOrAll(v, r.PathValue("board"))
	if err != nil {
		return err
	}
	number := 1
	if q := r.URL.Query().Get("page"); q != "" {
		if number, err = strconv.Atoi(q); err != nil {
			return board.ErrNotFound
		}
	}
	page, err := s.fragment(r.Context(), fmt.Sprintf("board/%s/%d", b.Slug, number), func(ctx context.Context) (fragment, templ.Component, error) {
		page, err := s.Store.BoardPage(ctx, b.Slug, number)
		return fragment{pages: page.Total}, view.Previews(page.Threads, s.site.Location), err
	})
	if err != nil {
		return err
	}
	var form *view.Form
	if b.Slug != board.All && s.canPost(v, b) {
		if form, err = s.form(r.Context(), v, b, 0); err != nil {
			return err
		}
	}
	p := s.boardFrame(v, b)
	p.Reactions = s.Store.Settings().Reactions
	return s.show(w, r, http.StatusOK, view.Board(p, b, number, page.pages, page.html, form))
}

func (s *Server) catalog(w http.ResponseWriter, r *http.Request, v *visitor) error {
	b, err := s.boardOrAll(v, r.PathValue("board"))
	if err != nil {
		return err
	}
	threads, err := s.cards(r.Context(), "catalog/"+b.Slug, b.Slug, board.CatalogSize)
	if err != nil {
		return err
	}
	return s.show(w, r, http.StatusOK, view.Catalog(s.boardFrame(v, b), b, threads.html))
}

// thread also serves the catalog: ServeMux cannot tell /{board}/catalog from /posts/{id}.
func (s *Server) thread(w http.ResponseWriter, r *http.Request, v *visitor) error {
	if r.PathValue("thread") == "catalog" {
		if r.PathValue("board") == board.RoomsSlug {
			return seeOther(w, r, "/"+board.RoomsSlug+"/")
		}
		return s.catalog(w, r, v)
	}
	id, err := pathID(r, "thread")
	if err != nil {
		return err
	}
	size, number := s.Store.Settings().ThreadTail, 0
	query := r.URL.Query()
	if query.Has("post") {
		return s.findPost(w, r, v, id, size)
	}
	if query.Has("page") {
		if number, err = strconv.Atoi(query.Get("page")); err != nil || number < 1 {
			return board.ErrNotFound
		}
	}
	posts, err := s.fragment(r.Context(), fmt.Sprintf("thread/%d/%d/%d", id, number, size), func(ctx context.Context) (fragment, templ.Component, error) {
		t, err := s.Store.ThreadPage(ctx, id, number, size)
		if err != nil {
			return fragment{}, nil, err
		}
		content := view.Posts(t, number, size, s.site.Location)
		return threadFragment(t), content, nil
	})
	if err != nil {
		return err
	}
	t := *posts.thread
	b, err := s.findBoard(v, t.Board)
	if err != nil {
		return err
	}
	if r.PathValue("board") != b.Slug {
		return seeOther(w, r, view.ThreadPath(t, number))
	}
	p := s.page(v, view.PageTitle(t))
	p.ThreadID, p.Reactions = t.ID, s.Store.Settings().Reactions
	p.Accent, p.Current = b.Accent, b.Slug
	p.Description = posts.description
	if !b.NSFW {
		p.Image = posts.image
	}
	var form *view.Form
	if s.canPost(v, b) && v.staff.MayReply(t) == nil {
		if form, err = s.form(r.Context(), v, b, t.ID); err != nil {
			return err
		}
		if reply, err := strconv.ParseInt(query.Get("reply"), 10, 64); err == nil && reply > 0 {
			form.Body = fmt.Sprintf(">>%d\n", reply)
		}
	}
	if b.Slug == board.RoomsSlug && number == 0 && t.ArchivedAt == nil {
		return s.showRoom(w, r, v, p, t, posts.html, form, size)
	}
	var watched []board.Video
	if b.Slug == board.RoomsSlug && t.ArchivedAt != nil {
		if watched, err = s.Store.RoomVideos(r.Context(), t.ID); err != nil {
			return err
		}
	}
	return s.show(w, r, http.StatusOK, view.Thread(p, b, t, watched, view.Pager{Number: number, Total: t.Pages(size)}, posts.html, form, s.Store.Settings().Live))
}

func threadFragment(t board.Thread) fragment {
	f := fragment{thread: &t, size: postsSizeHint(t.Posts)}
	if len(t.Posts) > 0 {
		op := t.Posts[0]
		f.description = view.Excerpt(op.Body, 200)
		if len(op.Files) > 0 && op.Files[0].ThumbExt != "" && !op.Files[0].Spoiler {
			f.image = "/thumb/" + op.Files[0].ThumbName()
		}
	}
	t.Posts = nil
	return f
}

// findPost sends links to single posts to the page that shows them now.
func (s *Server) findPost(w http.ResponseWriter, r *http.Request, v *visitor, threadID int64, size int) error {
	t, err := s.Store.ThreadInfo(r.Context(), threadID)
	if err != nil {
		return err
	}
	if _, err := s.findBoard(v, t.Board); err != nil {
		return err
	}
	id, err := strconv.ParseInt(r.URL.Query().Get("post"), 10, 64)
	if err != nil {
		return board.ErrNotFound
	}
	number, err := s.Store.PageOf(r.Context(), t.ID, id, size)
	if errors.Is(err, board.ErrNotFound) {
		// Without a new fragment the browser keeps the old one, and app.js would look for the post again.
		return seeOther(w, r, view.ThreadPath(t, 0)+"#content")
	}
	if err != nil {
		return err
	}
	return seeOther(w, r, fmt.Sprintf("%s#p%d", view.ThreadPath(t, number), id))
}

func (s *Server) canPost(v *visitor, b board.Board) bool {
	return v.staff.MayPost(b, s.Store.Settings().Posting) == nil
}

func (s *Server) form(ctx context.Context, v *visitor, b board.Board, threadID int64) (*view.Form, error) {
	settings := s.Store.Settings()
	f := &view.Form{
		Board: b, ThreadID: threadID, IsStaff: v.staff.RoleOn(b.Slug) >= board.Janitor,
		Names: settings.Names, Icons: settings.Icons, Stickers: settings.Stickers && settings.StickerPack != "",
		Polls: settings.Polls, Files: settings.Uploads && b.MaxFiles > 0, AudioVideo: settings.AudioVideo,
		URLUploads: settings.URLUploads && settings.Uploads && settings.AudioVideo && b.MaxFiles > 0,
		MaxFileMB:  settings.MaxFileMB,
		Stamp:      s.admission.newStamp(),
	}
	var err error
	if f.CaptchaID, err = s.admission.challenge(ctx, v, b, threadID == 0); err != nil {
		return nil, err
	}
	f.NeedCaptcha = f.CaptchaID != ""
	return f, nil
}

// visiblePost loads a post and checks access to its board.
func (s *Server) visiblePost(r *http.Request, v *visitor) (board.Post, error) {
	id, err := pathID(r, "id")
	if err != nil {
		return board.Post{}, err
	}
	p, err := s.Store.Post(r.Context(), id)
	if err != nil {
		return p, err
	}
	_, err = s.findBoard(v, p.Board)
	return p, err
}

func (s *Server) ownPosts(w http.ResponseWriter, r *http.Request, v *visitor) error {
	w.Header().Set("Cache-Control", "private, no-store")
	ids := []string{}
	if v.poster != nil {
		var boards []string
		for _, b := range s.Store.Boards() {
			if v.staff.CanView(b) {
				boards = append(boards, b.Slug)
			}
		}
		if s.Store.Settings().Rooms {
			boards = append(boards, board.RoomsSlug)
		}
		var err error
		ids, err = s.Store.OwnPosts(r.Context(), v.poster, boards)
		if err != nil {
			return err
		}
	}
	writeJSON(w, r, http.StatusOK, ids)
	return nil
}

func (s *Server) postActions(w http.ResponseWriter, r *http.Request, v *visitor) error {
	p, err := s.visiblePost(r, v)
	if err != nil {
		return err
	}
	t, err := s.Store.ThreadInfo(r.Context(), p.ThreadID)
	if err != nil {
		return err
	}
	w.Header().Set("X-Robots-Tag", "noindex")
	canDelete, err := s.Store.CanDeleteOwn(r.Context(), p, t, v.poster)
	if err != nil {
		return err
	}
	w.Header().Set("Cache-Control", "private, no-store")
	page := s.page(v, view.Format(v.lang, "Post #%d", p.ID))
	if r.URL.Query().Has("menu") {
		return s.show(w, r, http.StatusOK, view.PostActionForms(page, p, t, canDelete))
	}
	return s.show(w, r, http.StatusOK, view.PostActions(page, p, t, canDelete))
}

// embed is the fragment shown when the visitor points at a link to another post.
func (s *Server) embed(w http.ResponseWriter, r *http.Request, v *visitor) error {
	p, err := s.visiblePost(r, v)
	if err != nil {
		return err
	}
	return s.show(w, r, http.StatusOK, view.Post(p, s.site.Location))
}
