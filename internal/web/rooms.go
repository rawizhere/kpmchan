package web

import (
	"context"
	"fmt"
	"net/http"
	"net/url"

	"github.com/a-h/templ"

	"github.com/rawizhere/pabochan/internal/board"
	"github.com/rawizhere/pabochan/internal/rooms"
	"github.com/rawizhere/pabochan/internal/store"
	"github.com/rawizhere/pabochan/internal/web/view"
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
	open, archived, err := s.Rooms.List(r.Context())
	if err != nil {
		return err
	}
	return s.show(w, r, http.StatusOK, view.Rooms(s.roomsFrame(v, b), open, archived, form))
}

func (s *Server) activeRooms(w http.ResponseWriter, r *http.Request, v *visitor) error {
	if _, err := s.findBoard(v, board.RoomsSlug); err != nil {
		return err
	}
	return s.show(w, r, http.StatusOK, view.ActiveRooms(view.Watched(s.Rooms.All())))
}

func (s *Server) roomsFrame(v *visitor, b board.Board) view.Page {
	p := s.boardFrame(v, b)
	p.Title, p.Description = view.Translate(v.lang, b.Title), view.Translate(v.lang, b.Description)
	return p
}

func (s *Server) roomForm(ctx context.Context, v *visitor, b board.Board, id int64) (*view.RoomForm, error) {
	f, err := s.form(ctx, v, b, id)
	if err != nil {
		return nil, err
	}
	return &view.RoomForm{
		Form:           *f,
		MaxSeconds:     defaultRoomTime,
		AllowPlaylists: id == 0 && s.Store.Settings().RoomPlaylists,
	}, nil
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
	var notice string
	return s.receive(w, r, v, b, id, sentForm{
		create: func() (board.Link, error) { return s.createVideo(w, r, v, b, id, &notice) },
		path:   func(p board.Link) string { return fmt.Sprintf("/%s/%d", b.Slug, p.ThreadID) },
		notice: func() string { return notice },
		again: func(f view.Form) templ.Component {
			wantPlaylist := checked(r.PostForm, "playlist")
			room := view.RoomForm{
				Form:           f,
				Link:           r.PostFormValue("link"),
				HostOnly:       checked(r.PostForm, "host_only"),
				MaxSeconds:     defaultRoomTime,
				AllowPlaylists: (id == 0 || wantPlaylist) && s.Store.Settings().RoomPlaylists,
				Playlist:       wantPlaylist,
			}
			if n := number(r.PostForm, "max_seconds"); n > 0 {
				room.MaxSeconds = n
			}
			room.RepeatSeconds = max(0, number(r.PostForm, "repeat_seconds"))
			return view.RoomError(s.roomsFrame(v, b), room)
		},
	})
}

func (s *Server) createVideo(w http.ResponseWriter, r *http.Request, v *visitor, b board.Board, id int64, notice *string) (board.Link, error) {
	ctx := r.Context()
	n := store.NewPost{Board: b.Slug, ThreadID: id, Staff: v.staff, Actor: v.actor, Poster: v.poster}
	if id == 0 {
		n.Subject, n.Room = roomOptions(r.PostForm)
	}
	submission, err := s.Rooms.Prepare(ctx, s.Posting, n, r.PostFormValue("link"), checked(r.PostForm, "playlist"))
	if err != nil {
		return board.Link{}, err
	}
	return s.signAndSpendCaptcha(w, r, v, b, submission.Post, func(signed store.NewPost) (board.Link, error) {
		if !s.lookups.allow(v.actor) {
			return board.Link{}, tooManyRequests
		}
		result, err := submission.Send(signed)
		if err == nil && result.Total > 0 {
			*notice = view.Format(v.lang, "Added %d of %d videos.", result.Added, result.Total)
		}
		return result.Link, err
	})
}

func (v *visitor) inRoom() store.RoomActor {
	return store.RoomActor{Actor: v.actor, Poster: v.poster, Staff: v.staff}
}

func (s *Server) showRoom(w http.ResponseWriter, r *http.Request, v *visitor, p view.Page, t board.Thread, posts templ.Component, form *view.Form, size int) error {
	room, err := s.Rooms.View(r.Context(), t.ID, v.inRoom(), number(r.URL.Query(), "queue"))
	if err != nil {
		return err
	}
	name := room.Name
	if room.Shared {
		name, p.Description = view.Translate(v.lang, name), view.Translate(v.lang, p.Description)
	}
	p.Title = name + " · " + view.Translate(v.lang, board.RoomsBoard.Title)
	var add *view.RoomForm
	if form != nil {
		if s.Rooms.Ready() && (!room.HostOnly || room.Manages) {
			add = &view.RoomForm{
				Form:           *form,
				AllowPlaylists: room.IsHost && s.Store.Settings().RoomPlaylists,
			}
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
	room, err := s.Rooms.View(r.Context(), id, v.inRoom(), number(r.URL.Query(), "queue"))
	if err != nil {
		return err
	}
	w.Header().Set("Cache-Control", "private, no-store")
	return s.show(w, r, http.StatusOK, view.RoomPanel(room))
}

func (s *Server) clearQueue(w http.ResponseWriter, r *http.Request, v *visitor) error {
	return s.roomAction(w, r, v, func(id int64) error {
		return s.Rooms.ClearQueue(r.Context(), id, v.inRoom())
	})
}

func (s *Server) shuffleQueue(w http.ResponseWriter, r *http.Request, v *visitor) error {
	return s.roomAction(w, r, v, func(id int64) error {
		return s.Rooms.ShuffleOwnVideos(r.Context(), id, v.inRoom())
	})
}

func (s *Server) upVideo(w http.ResponseWriter, r *http.Request, v *visitor) error {
	return s.roomAction(w, r, v, func(id int64) error {
		video, err := pathID(r, "video")
		if err != nil {
			return err
		}
		return s.Rooms.Up(r.Context(), id, video, v.inRoom())
	})
}

func (s *Server) moveVideo(w http.ResponseWriter, r *http.Request, v *visitor) error {
	return s.roomAction(w, r, v, func(id int64) error {
		video, err := pathID(r, "video")
		if err != nil {
			return err
		}
		return s.Rooms.Move(r.Context(), id, video, v.inRoom(), r.PostFormValue("dir"), checked(r.PostForm, "own"))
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
		return s.Rooms.Control(r.Context(), id, v.inRoom(), r.PostFormValue("control"), number(r.PostForm, "seconds"))
	})
}

func (s *Server) updateRoom(w http.ResponseWriter, r *http.Request, v *visitor) error {
	return s.roomAction(w, r, v, func(id int64) error {
		if err := r.ParseForm(); err != nil {
			return err
		}
		name, room := roomOptions(r.PostForm)
		return s.Rooms.Update(r.Context(), id, v.inRoom(), name, *room)
	})
}

func roomOptions(f url.Values) (string, *store.NewRoom) {
	room := &store.NewRoom{HostOnly: checked(f, "host_only"), MaxSeconds: number(f, "max_seconds"), RepeatSeconds: max(0, number(f, "repeat_seconds"))}
	return board.NormalizeLine(f.Get("subject")), room
}

func (s *Server) archiveRoom(w http.ResponseWriter, r *http.Request, v *visitor) error {
	return s.roomAction(w, r, v, func(id int64) error {
		return s.Rooms.Archive(r.Context(), id, v.inRoom())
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
		ID      string `json:"id"`
		Title   string `json:"title"`
		Channel string `json:"channel,omitempty"`
		Seconds int    `json:"seconds,omitempty"`
		Cover   string `json:"cover"`
	}
	items := make([]item, len(found))
	for i, video := range found {
		items[i] = item{
			ID:      video.Video,
			Title:   video.Title,
			Channel: video.Channel,
			Seconds: video.Seconds,
			Cover:   "/posts/player/youtube/" + video.Video + "/cover",
		}
	}
	w.Header().Set("Cache-Control", "private, max-age=300")
	writeJSON(w, r, http.StatusOK, map[string][]item{"items": items})
	return nil
}

func (s *Server) cover(w http.ResponseWriter, r *http.Request, v *visitor) error {
	id := r.PathValue("mediaID")
	if st := s.Store.Settings(); !st.Rooms && !st.Kpopmaxxing || !board.ValidPlayerID("youtube", id) {
		return board.ErrNotFound
	}
	info, cached := s.players.find("youtube", id)
	if !cached {
		if !s.covers.allow(v.actor) {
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
