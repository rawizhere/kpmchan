package web

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"time"

	"github.com/a-h/templ"

	"github.com/rawizhere/kpmchan/internal/board"
	"github.com/rawizhere/kpmchan/internal/web/view"
)

const homeReleases = 6

func (s *Server) releasesSlash(w http.ResponseWriter, r *http.Request, _ *visitor) error {
	if !s.Store.Settings().Releases {
		return board.ErrNotFound
	}
	http.Redirect(w, r, "/releases/", http.StatusFound)
	return nil
}

func (s *Server) releases(w http.ResponseWriter, r *http.Request, v *visitor) error {
	if !s.Store.Settings().Releases {
		return board.ErrNotFound
	}
	today := board.KoreanToday()
	f, err := releaseFilter(r.URL.Query(), today)
	if err != nil {
		return err
	}
	key := fmt.Sprintf("releases/%d/%d/%d/%s", f.Year, f.Month, f.ArtistID, today.Format(time.DateOnly))
	list, err := s.fragment(r.Context(), key, func(ctx context.Context) (fragment, templ.Component, error) {
		artists, err := s.Store.ReleaseArtists(ctx)
		if err != nil {
			return fragment{}, nil, err
		}
		artists = slices.DeleteFunc(artists, func(a board.ReleaseArtist) bool { return !a.Enabled })
		if f.ArtistID != 0 && !slices.ContainsFunc(artists, func(a board.ReleaseArtist) bool { return a.ID == f.ArtistID }) {
			return fragment{}, nil, board.ErrNotFound
		}
		years, err := s.Store.ReleaseYears(ctx)
		if err != nil {
			return fragment{}, nil, err
		}
		found, err := s.Store.Releases(ctx, f)
		return fragment{}, view.ReleaseList(f, years, artists, found, today), err
	})
	if err != nil {
		return err
	}
	status, err := s.Store.ReleaseStatus(r.Context())
	if err != nil {
		return err
	}
	p := s.page(v, view.TranslateError(v.lang, "Релизы"))
	p.Description = view.TranslateError(v.lang, "Релизы k-pop по датам: альбомы, синглы и пре-релизы.")
	p.Current = "releases"
	return s.show(w, r, http.StatusOK, view.Releases(p, status, list.html))
}

func releaseFilter(q url.Values, today time.Time) (board.ReleaseFilter, error) {
	f := board.ReleaseFilter{Limit: board.ReleaseLimit}
	if !q.Has("year") && !q.Has("month") && !q.Has("artist") {
		f.Year, f.Month = today.Year(), today.Month()
		return f, nil
	}
	read := func(name string, low, high int64) (int64, error) {
		if q.Get(name) == "" {
			return 0, nil
		}
		n, err := strconv.ParseInt(q.Get(name), 10, 64)
		if err != nil || n < low || n > high {
			return 0, board.ErrNotFound
		}
		return n, nil
	}
	year, yearErr := read("year", 1990, 2100)
	month, monthErr := read("month", 1, 12)
	artist, artistErr := read("artist", 1, 1<<53)
	f.Year, f.Month, f.ArtistID = int(year), time.Month(month), artist
	f.Newest = f.Month == 0 || f.Year == 0
	return f, errors.Join(yearErr, monthErr, artistErr)
}

func (s *Server) upcomingReleases(ctx context.Context) (templ.Component, error) {
	settings := s.Store.Settings()
	if !settings.Releases || !settings.ReleasesHome {
		return nil, nil
	}
	today := board.KoreanToday()
	f, err := s.fragment(ctx, "releases/home/"+today.Format(time.DateOnly), func(ctx context.Context) (fragment, templ.Component, error) {
		found, err := s.Store.Releases(ctx, board.ReleaseFilter{From: today, Limit: homeReleases})
		return fragment{pages: len(found)}, view.ReleaseCards(found, today, false), err
	})
	if err != nil || f.pages == 0 {
		return nil, err
	}
	return f.html, nil
}

func (s *Server) releaseCover(w http.ResponseWriter, r *http.Request, _ *visitor) error {
	if !s.Store.Settings().Releases {
		return board.ErrNotFound
	}
	path, err := s.Library.Cover(r.PathValue("name"))
	return serveFile(w, r, path, err)
}

func (s *Server) staffReleases(w http.ResponseWriter, r *http.Request, v *visitor) error {
	return s.showStaffReleases(w, r, v, s.Store.Settings().ReleaseSettings, "")
}

func (s *Server) showStaffReleases(w http.ResponseWriter, r *http.Request, v *visitor, settings board.ReleaseSettings, message string) error {
	artists, err := s.Store.ReleaseArtists(r.Context())
	if err != nil {
		return err
	}
	status, err := s.Store.ReleaseStatus(r.Context())
	if err != nil {
		return err
	}
	code := http.StatusOK
	if message != "" {
		code = http.StatusUnprocessableEntity
	}
	return s.show(w, r, code, view.StaffReleases(s.page(v, "Релизы"), settings, artists, status, s.Releases.Running(), message))
}

func (s *Server) saveReleaseSettings(w http.ResponseWriter, r *http.Request, v *visitor) error {
	if err := r.ParseForm(); err != nil {
		return err
	}
	f, next := r.PostForm, s.Store.Settings()
	next.ReleaseSettings = board.ReleaseSettings{
		Releases: checked(f, "releases"), ReleasesHome: checked(f, "releases_home"), ReleaseCovers: checked(f, "release_covers"),
		ReleaseNewArtists: checked(f, "release_new_artists"), ReleaseHours: number(f, "release_hours"),
	}
	started := next.Releases && !s.Store.Settings().Releases
	err := s.Store.SaveSettings(r.Context(), v.staff, next)
	if invalid, ok := errors.AsType[board.Invalid](err); ok {
		return s.showStaffReleases(w, r, v, next.ReleaseSettings, invalid.Error())
	}
	if err != nil {
		return err
	}
	if started {
		s.Releases.Refresh()
	}
	return seeOther(w, r, "/staff/releases")
}

func (s *Server) saveReleaseArtists(w http.ResponseWriter, r *http.Request, v *visitor) error {
	if err := r.ParseForm(); err != nil {
		return err
	}
	shown, enabled := formIDs(r.PostForm["shown"]), formIDs(r.PostForm["artist"])
	switch r.PostForm.Get("all") {
	case "on":
		enabled = shown
	case "off":
		enabled = []int64{}
	}
	if err := s.Store.SetReleaseArtists(r.Context(), v.staff, shown, enabled); err != nil {
		return err
	}
	s.Releases.Refresh()
	return seeOther(w, r, "/staff/releases#artists")
}

func (s *Server) checkReleases(w http.ResponseWriter, r *http.Request, _ *visitor) error {
	s.Releases.Refresh()
	return seeOther(w, r, "/staff/releases")
}

func formIDs(values []string) []int64 {
	ids := make([]int64, 0, len(values))
	for _, v := range values {
		if id, err := strconv.ParseInt(v, 10, 64); err == nil {
			ids = append(ids, id)
		}
	}
	return ids
}
