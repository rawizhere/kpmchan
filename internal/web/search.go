package web

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/rawizhere/kpmchan/internal/board"
	"github.com/rawizhere/kpmchan/internal/web/view"
)

func (s *Server) search(w http.ResponseWriter, r *http.Request, v *visitor) error {
	if !s.Store.Settings().Search {
		return board.ErrNotFound
	}
	values := r.URL.Query()
	q := strings.TrimSpace(values.Get("q"))
	if !utf8.ValidString(q) || strings.ContainsRune(q, 0) || utf8.RuneCountInString(q) > 120 {
		return board.Invalid("Запрос должен содержать не больше 120 символов.")
	}
	p := s.page(v, "Поиск")
	scope := values.Get("scope")
	if scope == "" {
		scope = board.All
	}
	var threadID, before int64
	if values.Has("thread") {
		id, err := strconv.ParseInt(values.Get("thread"), 10, 64)
		if err != nil || id < 1 {
			return board.ErrNotFound
		}
		t, err := s.Store.ThreadInfo(r.Context(), id)
		if err != nil {
			return err
		}
		if _, err = s.findBoard(v, t.Board); err != nil {
			return err
		}
		p.ThreadID = id
		if scope == "thread" {
			threadID = id
			p.Current = t.Board
		}
	}
	if threadID == 0 {
		b, err := s.boardOrAll(v, scope)
		if err != nil {
			return err
		}
		p.Current = b.Slug
	}
	if values.Has("before") {
		id, err := strconv.ParseInt(values.Get("before"), 10, 64)
		if err != nil || id < 1 {
			return board.ErrNotFound
		}
		before = id
	}
	var hits []board.SearchHit
	var next string
	if q != "" {
		if !s.searches.allow(v.actor) {
			return tooManyRequests
		}
		ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
		defer cancel()
		leave, err := s.builds.enter(ctx)
		if err != nil {
			return err
		}
		defer leave()
		hits, err = s.Store.Search(ctx, p.Current, threadID, before, q)
		if errors.Is(err, context.DeadlineExceeded) {
			return board.Invalid("Поиск занял слишком много времени. Уточните запрос.")
		}
		if err != nil {
			return err
		}
		if len(hits) > board.SearchPageSize {
			hits = hits[:board.SearchPageSize]
			values.Set("before", strconv.FormatInt(hits[len(hits)-1].PostID, 10))
			next = "/posts/search?" + values.Encode()
		}
	}
	return s.show(w, r, http.StatusOK, view.Search(p, scope, q, hits, next))
}
