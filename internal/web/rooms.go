package web

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"

	"github.com/a-h/templ"

	"github.com/rawizhere/kpmchan/internal/board"
	"github.com/rawizhere/kpmchan/internal/store"
	"github.com/rawizhere/kpmchan/internal/web/view"
)

const (
	defaultRoomTime = 60 * 60
	coverCache      = "private, max-age=3600"
)

func (s *Server) rooms(w http.ResponseWriter, r *http.Request, v *visitor) error {
	b, err := s.findBoard(v, board.RoomsSlug)
	if err != nil {
		return err
	}
	var form *view.RoomForm
	if s.canPost(v, b) && s.Rooms.Ready() {
		if form, err = s.roomForm(r.Context(), v, b, 0); err != nil {
			return err
		}
	}
	return s.show(w, r, http.StatusOK, view.Rooms(s.roomsFrame(v, b), s.Rooms.All(), form))
}

func (s *Server) roomsFrame(v *visitor, b board.Board) view.Page {
	p := s.boardFrame(v, b)
	p.Title, p.Description = view.TranslateError(v.lang, b.Title), view.TranslateError(v.lang, b.Description)
	return p
}

func (s *Server) roomForm(ctx context.Context, v *visitor, b board.Board, id int64) (*view.RoomForm, error) {
	f, err := s.form(ctx, v, b, id)
	if err != nil {
		return nil, err
	}
	return &view.RoomForm{Form: *f, MaxSeconds: defaultRoomTime}, nil
}

func (s *Server) createRoom(w http.ResponseWriter, r *http.Request, v *visitor) error {
	b, err := s.findBoard(v, board.RoomsSlug)
	if err != nil {
		return err
	}
	return s.postVideo(w, r, v, b, 0)
}

func (s *Server) addVideo(w http.ResponseWriter, r *http.Request, v *visitor) error {
	b, id, err := s.room(r, v)
	if err != nil {
		return err
	}
	return s.postVideo(w, r, v, b, id)
}

func (s *Server) room(r *http.Request, v *visitor) (board.Board, int64, error) {
	b, err := s.findBoard(v, board.RoomsSlug)
	if err != nil {
		return b, 0, err
	}
	id, err := pathID(r, "id")
	if err != nil {
		return b, 0, err
	}
	return b, id, s.Store.CheckBan(r.Context(), v.actor, b.Slug)
}

func (s *Server) postVideo(w http.ResponseWriter, r *http.Request, v *visitor, b board.Board, id int64) error {
	if err := s.Store.CheckBan(r.Context(), v.actor, b.Slug); err != nil {
		return err
	}
	if err := readUpload(w, r); err != nil {
		return err
	}
	defer func() { _ = r.MultipartForm.RemoveAll() }()
	post, err := s.createVideo(w, r, v, b, id)
	if err != nil {
		return s.rejectVideo(w, r, v, b, id, err)
	}
	path := fmt.Sprintf("/%s/%d", b.Slug, post.ThreadID)
	if wantsJSON(r) {
		writeJSON(w, r, http.StatusCreated, map[string]any{"id": post.ID, "url": path})
		return nil
	}
	return seeOther(w, r, path)
}

func (s *Server) createVideo(w http.ResponseWriter, r *http.Request, v *visitor, b board.Board, id int64) (board.Post, error) {
	if r.PostFormValue("website") != "" {
		return board.Post{}, board.Invalid("Не удалось отправить пост.")
	}
	videoID := youtubeID(r.PostFormValue("link"))
	if videoID == "" {
		return board.Post{}, board.Invalid("Нужна ссылка на видео YouTube.")
	}
	n := store.NewPost{
		Board: b.Slug, ThreadID: id, Body: "https://www.youtube.com/watch?v=" + videoID, Actor: v.actor, Staff: v.staff,
	}
	if id == 0 {
		n.Subject = board.NormalizeLine(r.PostFormValue("subject"))
		n.Room = &store.NewRoom{HostOnly: checked(r.PostForm, "host_only"), MaxSeconds: number(r.PostForm, "max_seconds")}
		if !slices.Contains(board.RoomLengths, n.Room.MaxSeconds) {
			return board.Post{}, board.Invalid("Выберите длину видео из списка.")
		}
	}
	if err := board.CheckText(id == 0, n.Subject, n.Body, 0); err != nil {
		return board.Post{}, err
	}
	if s.Store.Settings().Names {
		name, password, err := board.SplitName(r.PostFormValue("name"))
		if err != nil {
			return board.Post{}, err
		}
		n.Author, n.Tripcode = name, s.hasher.Tripcode(password)
	}
	if err := s.spendCaptcha(w, r, v, b, id == 0); err != nil {
		return board.Post{}, err
	}
	s.ensurePoster(w, v)
	n.Poster = v.poster
	if !s.lookups.allow(v.actor) {
		return board.Post{}, tooManyRequests
	}
	video, err := s.Rooms.Video(r.Context(), videoID)
	if err != nil {
		return board.Post{}, err
	}
	n.Video = &video
	return s.Posting.Create(r.Context(), n, nil)
}

func youtubeID(link string) string {
	link = board.NormalizeLine(link)
	if !strings.Contains(link, "://") {
		link = "https://" + link
	}
	if p := board.MediaPreview(link); p.Kind == "youtube" {
		return p.ID
	}
	return ""
}

func (s *Server) rejectVideo(w http.ResponseWriter, r *http.Request, v *visitor, b board.Board, id int64, cause error) error {
	status, text := explain(r.Context(), cause)
	if status == http.StatusInternalServerError || errors.Is(cause, context.Canceled) {
		return cause
	}
	text = view.TranslateError(v.lang, text)
	f, err := s.roomForm(r.Context(), v, b, id)
	if err != nil {
		return err
	}
	if wantsJSON(r) {
		writeJSON(w, r, status, map[string]string{"error": text, "captcha": f.CaptchaID})
		return nil
	}
	f.Error, f.Name, f.Subject, f.Link = text, r.PostFormValue("name"), r.PostFormValue("subject"), r.PostFormValue("link")
	f.HostOnly = checked(r.PostForm, "host_only")
	if n := number(r.PostForm, "max_seconds"); n > 0 {
		f.MaxSeconds = n
	}
	return s.show(w, r, status, view.RoomError(s.roomsFrame(v, b), *f))
}

func (v *visitor) inRoom() store.RoomActor {
	return store.RoomActor{Actor: v.actor, Poster: v.poster, Staff: v.staff}
}

func (s *Server) roomView(ctx context.Context, v *visitor, id int64) (board.RoomView, error) {
	room, err := s.Store.RoomView(ctx, id, v.inRoom())
	if err != nil {
		return room, err
	}
	room.Viewers = s.Hub.Viewers(id)
	room.NeedSkip = board.SkipsNeeded(room.Viewers)
	return room, nil
}

func (s *Server) showRoom(w http.ResponseWriter, r *http.Request, v *visitor, p view.Page, t board.Thread, posts templ.Component, form *view.Form, size int) error {
	room, err := s.roomView(r.Context(), v, t.ID)
	if err != nil {
		return err
	}
	name := room.Name
	if room.Shared {
		name, p.Description = view.TranslateError(v.lang, name), view.TranslateError(v.lang, p.Description)
	}
	p.Title = name + " · " + view.TranslateError(v.lang, board.RoomsBoard.Title)
	var add *view.RoomForm
	if form != nil {
		form.Compact = true
		if s.Rooms.Ready() && (!room.HostOnly || room.Manages) {
			add = &view.RoomForm{Form: *form}
		}
	}
	pager := view.Pager{Total: t.Pages(size)}
	return s.show(w, r, http.StatusOK, view.Room(p, room, t, pager, posts, form, add))
}

func (s *Server) roomPanel(w http.ResponseWriter, r *http.Request, v *visitor) error {
	if _, err := s.findBoard(v, board.RoomsSlug); err != nil {
		return err
	}
	id, err := pathID(r, "id")
	if err != nil {
		return err
	}
	room, err := s.roomView(r.Context(), v, id)
	if err != nil {
		return err
	}
	w.Header().Set("Cache-Control", "private, no-store")
	return s.show(w, r, http.StatusOK, view.RoomPanel(room))
}

func (s *Server) upVideo(w http.ResponseWriter, r *http.Request, v *visitor) error {
	return s.roomAction(w, r, v, func(id int64) error {
		video, err := pathID(r, "video")
		if err != nil {
			return err
		}
		return s.Store.UpVideo(r.Context(), id, video, v.inRoom())
	})
}

func (s *Server) skipVideo(w http.ResponseWriter, r *http.Request, v *visitor) error {
	return s.roomAction(w, r, v, func(id int64) error {
		video, err := pathID(r, "video")
		if err != nil {
			return err
		}
		needed := 0
		if s.Hub.Watching(id, string(v.actor)) {
			needed = board.SkipsNeeded(s.Hub.Viewers(id))
		}
		return s.Store.SkipVideo(r.Context(), id, video, v.inRoom(), needed)
	})
}

func (s *Server) controlRoom(w http.ResponseWriter, r *http.Request, v *visitor) error {
	return s.roomAction(w, r, v, func(id int64) error {
		return s.Store.ControlRoom(r.Context(), id, v.inRoom(), r.PostFormValue("control"))
	})
}

func (s *Server) claimRoom(w http.ResponseWriter, r *http.Request, v *visitor) error {
	return s.roomAction(w, r, v, func(id int64) error {
		if !s.claims.allow(v.actor) {
			return tooManyRequests
		}
		s.ensurePoster(w, v)
		return s.Store.ClaimRoom(r.Context(), id, s.hasher.Tripcode(r.PostFormValue("password")), v.poster)
	})
}

func (s *Server) roomAction(w http.ResponseWriter, r *http.Request, v *visitor, act func(id int64) error) error {
	b, id, err := s.room(r, v)
	if err != nil {
		return err
	}
	if err := act(id); err != nil {
		return err
	}
	if wantsJSON(r) {
		writeJSON(w, r, http.StatusOK, map[string]bool{"ok": true})
		return nil
	}
	return seeOther(w, r, fmt.Sprintf("/%s/%d", b.Slug, id))
}

func (s *Server) cover(w http.ResponseWriter, r *http.Request, v *visitor) error {
	id := r.PathValue("mediaID")
	if !s.Store.Settings().Rooms || !board.ValidPlayerID("youtube", id) {
		return board.ErrNotFound
	}
	info, cached := s.players.find("youtube", id)
	if !cached {
		if !s.previews.allow(v.actor) {
			return tooManyRequests
		}
		info = s.players.load(r.Context(), "youtube", id)
	}
	if info == nil || len(info.Cover) == 0 {
		return board.ErrNotFound
	}
	w.Header().Set("Cache-Control", coverCache)
	w.Header().Set("Content-Type", "image/jpeg")
	_, err := w.Write(info.Cover)
	return err
}
