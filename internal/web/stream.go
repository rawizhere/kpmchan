package web

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/rawizhere/kpmchan/internal/board"
	"github.com/rawizhere/kpmchan/internal/live"
	"github.com/rawizhere/kpmchan/internal/web/view"
)

const (
	heartbeat    = 25 * time.Second
	writeTimeout = 10 * time.Second
	mediaTimeout = 30 * time.Minute
	replayBatch  = 200
)

// events streams new posts of a thread. A reconnecting browser first gets what it missed.
func (s *Server) events(w http.ResponseWriter, r *http.Request, v *visitor) error {
	id, err := pathID(r, "thread")
	if err != nil {
		return err
	}
	t, err := s.Store.ThreadInfo(r.Context(), id)
	if err != nil {
		return err
	}
	if _, err := s.findBoard(v, t.Board); err != nil {
		return err
	}
	if !s.liveOn(t.Board) {
		w.WriteHeader(http.StatusNoContent)
		return nil
	}
	after, err := strconv.ParseInt(firstSet(r.Header.Get("Last-Event-ID"), r.URL.Query().Get("after"), "0"), 10, 64)
	if err != nil {
		return board.ErrNotFound
	}
	events, stop := s.Hub.Subscribe(id, string(v.actor), v.lang)
	defer stop()
	if events == nil {
		return tooManyRequests
	}
	missed, err := s.Store.PostsAfter(r.Context(), id, after, replayBatch)
	if err != nil {
		return err
	}
	h := w.Header()
	h.Set("Content-Type", "text/event-stream")
	h.Set("Cache-Control", "no-store")
	h.Set("X-Accel-Buffering", "no")

	out := &stream{w: w, rc: http.NewResponseController(w)}
	render := view.RenderPost(s.site.Location)
	// Without this the server drops the stream when the usual read deadline passes.
	_ = out.rc.SetReadDeadline(time.Time{})
	out.write(": ok\n\n")
	seen := make(map[int64]bool, len(missed))
	for _, p := range missed {
		seen[p.ID] = true
		out.send(live.Event{PostID: p.ID, HTML: render(p, v.lang)})
	}
	// The browser reconnects with the last number it got and takes the next batch.
	if len(missed) == replayBatch {
		return nil
	}
	beat := time.NewTicker(heartbeat)
	defer beat.Stop()
	for out.err == nil {
		select {
		case <-r.Context().Done():
			return nil
		case <-beat.C:
			if !s.liveOn(t.Board) {
				return nil
			}
			out.write(": ping\n\n")
		case e, open := <-events:
			if !open {
				return nil
			}
			// The board may have become private or the session may have ended since the stream opened.
			if !s.stillSees(r, v, t.Board) {
				return nil
			}
			if e.HTML == "" || !seen[e.PostID] {
				out.send(e)
			}
		}
	}
	return nil
}

func (s *Server) liveOn(slug string) bool {
	settings := s.Store.Settings()
	if slug == board.RoomsSlug {
		return settings.Rooms
	}
	return settings.Live
}

// stillSees reads the session again only on staff boards, because other boards do not depend on it.
func (s *Server) stillSees(r *http.Request, v *visitor, slug string) bool {
	b, err := s.findBoard(v, slug)
	if err != nil || !b.StaffOnly {
		return err == nil
	}
	v, err = s.identify(r)
	return err == nil && v.staff.CanView(b)
}

func firstSet(values ...string) string {
	for _, v := range values {
		if v != "" {
			return v
		}
	}
	return ""
}

type stream struct {
	w   http.ResponseWriter
	rc  *http.ResponseController
	err error
}

func (s *stream) send(e live.Event) {
	if e.Reactions != nil {
		data, _ := json.Marshal(map[string]any{"id": e.PostID, "counts": e.Reactions})
		s.write(fmt.Sprintf("event: reactions\ndata: %s\n\n", data))
		return
	}
	if e.Room {
		s.write("event: room\ndata: 1\n\n")
		return
	}
	if e.Viewers != nil {
		s.write(fmt.Sprintf("event: viewers\ndata: %d\n\n", *e.Viewers))
		return
	}
	if e.HTML == "" {
		s.write(fmt.Sprintf("event: removed\ndata: %d\n\n", e.PostID))
		return
	}
	data, _ := json.Marshal(e.HTML)
	s.write(fmt.Sprintf("event: post\nid: %d\ndata: %s\n\n", e.PostID, data))
}

func (s *stream) write(text string) {
	if s.err != nil {
		return
	}
	_ = s.rc.SetWriteDeadline(time.Now().Add(writeTimeout))
	if _, s.err = s.w.Write([]byte(text)); s.err == nil {
		s.err = s.rc.Flush()
	}
}

var contentTypes = map[string]string{
	"jpg": "image/jpeg", "png": "image/png", "gif": "image/gif", "webp": "image/webp",
	"mp4": "video/mp4", "webm": "video/webm", "ogg": "audio/ogg", "mp3": "audio/mpeg",
}

func (s *Server) media(w http.ResponseWriter, r *http.Request, _ *visitor) error {
	path, err := s.stored(r, s.Library.Source, false)
	return serveFile(w, r, path, err)
}

func (s *Server) thumb(w http.ResponseWriter, r *http.Request, _ *visitor) error {
	path, err := s.stored(r, s.Library.Thumb, true)
	return serveFile(w, r, path, err)
}

// stored also finds files that got a new name when their metadata was removed, because old links stay in chats.
func (s *Server) stored(r *http.Request, locate func(string) (string, error), thumb bool) (string, error) {
	name := r.PathValue("name")
	path, err := locate(name)
	if err != nil {
		return "", err
	}
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		return path, err
	}
	if name, err = s.Store.MediaAlias(r.Context(), name, thumb); err != nil {
		return "", err
	}
	return locate(name)
}

func (s *Server) sticker(w http.ResponseWriter, r *http.Request, _ *visitor) error {
	id, ok := strings.CutSuffix(r.PathValue("name"), ".webp")
	if !ok {
		return board.ErrNotFound
	}
	path, err := s.Library.Sticker(id)
	return serveFile(w, r, path, err)
}

func (s *Server) stickersJSON(w http.ResponseWriter, r *http.Request, _ *visitor) error {
	settings := s.Store.Settings()
	if !settings.Stickers || settings.StickerPack == "" {
		writeJSON(w, r, http.StatusOK, []board.Sticker{})
		return nil
	}
	stickers, err := s.Store.Stickers(r.Context(), settings.StickerPack)
	if err != nil {
		return err
	}
	if stickers == nil {
		stickers = []board.Sticker{}
	}
	w.Header().Set("Cache-Control", "public, max-age=60")
	writeJSON(w, r, http.StatusOK, stickers)
	return nil
}

// serveFile lets browsers keep a file for a year and a CDN for ten minutes, so removed files leave the CDN soon.
func serveFile(w http.ResponseWriter, r *http.Request, path string, err error) error {
	if err != nil {
		return err
	}
	_ = http.NewResponseController(w).SetWriteDeadline(time.Now().Add(mediaTimeout))
	h := w.Header()
	h.Set("Content-Type", contentTypes[path[strings.LastIndexByte(path, '.')+1:]])
	h.Set("Content-Security-Policy", "default-src 'none'; sandbox")
	http.ServeFile(cacheOK{w}, r, path)
	return nil
}

// cacheOK marks only found files as cacheable.
type cacheOK struct{ http.ResponseWriter }

func (c cacheOK) Unwrap() http.ResponseWriter { return c.ResponseWriter }

func (c cacheOK) WriteHeader(status int) {
	if status < http.StatusBadRequest {
		c.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
		c.Header().Set("CDN-Cache-Control", "public, max-age=600")
	}
	c.ResponseWriter.WriteHeader(status)
}

func (s *Server) captchaFile(w http.ResponseWriter, r *http.Request, v *visitor) error {
	if !s.captchas.allow(v.actor) {
		return tooManyRequests
	}
	id, ext, _ := strings.Cut(r.PathValue("file"), ".")
	w.Header().Set("Cache-Control", "no-store")
	var err error
	switch ext {
	case "png":
		w.Header().Set("Content-Type", "image/png")
		err = s.Captcha.WriteImage(w, id)
	case "wav":
		w.Header().Set("Content-Type", "audio/wav")
		err = s.Captcha.WriteAudio(w, id)
	default:
		return board.ErrNotFound
	}
	if err != nil {
		return board.ErrNotFound
	}
	return nil
}

func (s *Server) health(w http.ResponseWriter, r *http.Request, _ *visitor) error {
	if err := s.Store.Ping(r.Context()); err != nil {
		return err
	}
	_, err := w.Write([]byte("ok"))
	return err
}
