package web

import (
	"context"
	"fmt"
	"net/http"
	"slices"
	"strings"

	"github.com/a-h/templ"

	"github.com/rawizhere/kpmchan/internal/board"
	"github.com/rawizhere/kpmchan/internal/rooms"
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
	return b, id, err
}

func (s *Server) postVideo(w http.ResponseWriter, r *http.Request, v *visitor, b board.Board, id int64) error {
	return s.receive(w, r, v, b, id, sentForm{
		create: func() (board.Post, error) { return s.createVideo(w, r, v, b, id) },
		path:   func(p board.Post) string { return fmt.Sprintf("/%s/%d", b.Slug, p.ThreadID) },
		again: func(f view.Form) templ.Component {
			room := view.RoomForm{Form: f, Link: r.PostFormValue("link"), HostOnly: checked(r.PostForm, "host_only"), MaxSeconds: defaultRoomTime}
			if n := number(r.PostForm, "max_seconds"); n > 0 {
				room.MaxSeconds = n
			}
			return view.RoomError(s.roomsFrame(v, b), room)
		},
	})
}

func (s *Server) createVideo(w http.ResponseWriter, r *http.Request, v *visitor, b board.Board, id int64) (board.Post, error) {
	videoID := youtubeID(r.PostFormValue("link"))
	if videoID == "" {
		return board.Post{}, board.Invalid("Нужна ссылка на видео YouTube.")
	}
	n := store.NewPost{
		Board: b.Slug, ThreadID: id, Actor: v.actor, Staff: v.staff,
	}
	if id == 0 {
		n.Body = "https://www.youtube.com/watch?v=" + videoID
		n.Subject = board.NormalizeLine(r.PostFormValue("subject"))
		n.Room = &store.NewRoom{HostOnly: checked(r.PostForm, "host_only"), MaxSeconds: number(r.PostForm, "max_seconds")}
		if !slices.Contains(board.RoomLengths, n.Room.MaxSeconds) {
			return board.Post{}, board.Invalid("Выберите длину видео из списка.")
		}
		if err := board.CheckText(true, n.Subject, n.Body, 0); err != nil {
			return board.Post{}, err
		}
	}
	var err error
	if n.Author, n.Tripcode, err = s.author(r); err != nil {
		return board.Post{}, err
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
	if id != 0 {
		return board.Post{ThreadID: id}, s.Store.AddVideo(r.Context(), n)
	}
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

func (v *visitor) inRoom() store.RoomActor {
	return store.RoomActor{Actor: v.actor, Poster: v.poster, Staff: v.staff}
}

func (s *Server) showRoom(w http.ResponseWriter, r *http.Request, v *visitor, p view.Page, t board.Thread, posts templ.Component, form *view.Form, size int) error {
	room, err := s.Rooms.View(r.Context(), t.ID, v.inRoom())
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
	room, err := s.Rooms.View(r.Context(), id, v.inRoom())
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

func (s *Server) moveVideo(w http.ResponseWriter, r *http.Request, v *visitor) error {
	return s.roomAction(w, r, v, func(id int64) error {
		video, err := pathID(r, "video")
		if err != nil {
			return err
		}
		if err := s.Store.MoveVideo(r.Context(), id, video, v.inRoom(), r.PostFormValue("dir")); err != nil {
			return err
		}
		s.Hub.RoomChanged(id)
		return nil
	})
}

func (s *Server) skipVideo(w http.ResponseWriter, r *http.Request, v *visitor) error {
	return s.roomAction(w, r, v, func(id int64) error {
		video, err := pathID(r, "video")
		if err != nil {
			return err
		}
		return s.Rooms.Skip(r.Context(), id, video, v.inRoom())
	})
}

func (s *Server) controlRoom(w http.ResponseWriter, r *http.Request, v *visitor) error {
	return s.roomAction(w, r, v, func(id int64) error {
		return s.Store.ControlRoom(r.Context(), id, v.inRoom(), r.PostFormValue("control"), number(r.PostForm, "seconds"))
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
	if err := s.Store.CheckBan(r.Context(), v.actor, b.Slug); err != nil {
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

func (s *Server) searchYouTube(w http.ResponseWriter, r *http.Request, v *visitor) error {
	if _, err := s.findBoard(v, board.RoomsSlug); err != nil {
		return err
	}
	if !s.Rooms.Ready() {
		return rooms.ErrYouTubeDown
	}
	if !s.lookups.allow(v.actor) {
		return tooManyRequests
	}
	found, err := s.Rooms.Search(r.Context(), r.URL.Query().Get("q"))
	if err != nil {
		return err
	}
	type item struct {
		ID    string `json:"id"`
		Title string `json:"title"`
		Cover string `json:"cover"`
	}
	items := make([]item, len(found))
	for i, video := range found {
		items[i] = item{ID: video.Video, Title: video.Title, Cover: "/posts/player/youtube/" + video.Video + "/cover"}
	}
	w.Header().Set("Cache-Control", "private, max-age=300")
	writeJSON(w, r, http.StatusOK, map[string][]item{"items": items})
	return nil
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
