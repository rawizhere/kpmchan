package web

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/a-h/templ"

	"github.com/rawizhere/kpmchan/internal/board"
	"github.com/rawizhere/kpmchan/internal/identity"
	"github.com/rawizhere/kpmchan/internal/web/view"
)

const (
	posterCookie   = "poster"
	sessionCookie  = "session"
	langCookie     = "lang"
	themeCookie    = "theme"
	posterLifetime = 30 * 24 * time.Hour
	formLimit      = 64 << 10
)

const tooManyRequests = board.Invalid("Слишком много запросов. Подождите минуту.")

// visitor is who sent the request. staff is nil for ordinary visitors.
type visitor struct {
	actor  []byte
	poster []byte
	staff  *board.Staff
	lang   string
	theme  string
}

type handler func(w http.ResponseWriter, r *http.Request, v *visitor) error

func detectLang(r *http.Request) string {
	if c, err := r.Cookie(langCookie); err == nil {
		if c.Value == "en" || c.Value == "ru" {
			return c.Value
		}
	}
	accept := strings.ToLower(r.Header.Get("Accept-Language"))
	enIdx, ruIdx := strings.Index(accept, "en"), strings.Index(accept, "ru")
	if enIdx >= 0 && (ruIdx < 0 || enIdx < ruIdx) {
		return "en"
	}
	return "ru"
}

func detectTheme(r *http.Request) string {
	if c, err := r.Cookie(themeCookie); err == nil && (c.Value == "light" || c.Value == "dark") {
		return c.Value
	}
	return ""
}

func (s *Server) identify(r *http.Request) (*visitor, error) {
	ip, err := s.resolver.ClientIP(r)
	if err != nil {
		return nil, err
	}
	v := &visitor{actor: s.hasher.Addr(ip), lang: detectLang(r), theme: detectTheme(r)}
	if c, err := r.Cookie(posterCookie); err == nil {
		v.poster = identity.TokenHash(c.Value)
	}
	if c, err := r.Cookie(sessionCookie); err == nil {
		v.staff, err = s.Store.StaffByToken(r.Context(), c.Value)
		if err != nil && !errors.Is(err, board.ErrNotFound) {
			return nil, err
		}
	}
	return v, nil
}

// wrap identifies the visitor, limits writes and turns errors into pages.
func (s *Server) wrap(h handler, bodyLimit int64) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.Body = http.MaxBytesReader(w, r.Body, bodyLimit)
		v, err := s.identify(r)
		if v != nil {
			r = r.WithContext(view.WithLang(r.Context(), v.lang))
		}
		if err == nil && r.Method == http.MethodPost && (!s.posts.allow(v.actor) || !s.globalPosts.allow(nil)) {
			err = tooManyRequests
		}
		if err == nil {
			err = h(w, r, v)
		}
		if err != nil {
			s.fail(w, r, v, err)
		}
	})
}

func (s *Server) setLang(w http.ResponseWriter, r *http.Request, _ *visitor) error {
	if err := r.ParseForm(); err != nil {
		return err
	}
	lang := r.PostForm.Get("lang")
	if lang != "en" {
		lang = "ru"
	}
	s.setCookie(w, langCookie, lang, 365*24*time.Hour)
	back := r.PostForm.Get("back")
	if back == "" {
		if ref, err := url.Parse(r.Referer()); err == nil && (ref.Host == "" || ref.Host == r.Host) {
			back = ref.RequestURI()
		}
	}
	return seeOther(w, r, localPath(back))
}

// localPath rejects backslashes and control characters too, because browsers read "/\host" as "//host".
func localPath(path string) string {
	u, err := url.Parse(path)
	if err != nil || u.Host != "" || !strings.HasPrefix(path, "/") || strings.HasPrefix(path, "//") || strings.Contains(path, `\`) {
		return "/"
	}
	return path
}

func (s *Server) staffOnly(h handler) handler {
	return func(w http.ResponseWriter, r *http.Request, v *visitor) error {
		if v.staff == nil {
			if r.Method == http.MethodGet {
				http.Redirect(w, r, "/staff/login", http.StatusSeeOther)
				return nil
			}
			return board.ErrForbidden
		}
		return h(w, r, v)
	}
}

func (s *Server) adminOnly(h handler) handler {
	return s.staffOnly(func(w http.ResponseWriter, r *http.Request, v *visitor) error {
		if !v.staff.IsAdmin {
			return board.ErrForbidden
		}
		return h(w, r, v)
	})
}

// explain picks the status and the text for a visitor. Unknown errors stay in the log.
func explain(ctx context.Context, err error) (int, string) {
	if invalid, ok := errors.AsType[board.Invalid](err); ok {
		if invalid == tooManyRequests {
			return http.StatusTooManyRequests, invalid.Error()
		}
		return http.StatusUnprocessableEntity, invalid.Error()
	}
	if fast, ok := errors.AsType[board.TooFast](err); ok {
		return http.StatusTooManyRequests, fast.Error()
	}
	if banned, ok := errors.AsType[board.Banned](err); ok {
		return http.StatusForbidden, banned.Error()
	}
	if _, ok := errors.AsType[*http.MaxBytesError](err); ok {
		return http.StatusRequestEntityTooLarge, "Файлы слишком большие."
	}
	switch {
	case errors.Is(err, errBusy):
		return http.StatusServiceUnavailable, "Сервер перегружен. Попробуйте через минуту."
	case errors.Is(err, board.ErrNotFound):
		return http.StatusNotFound, "Такой страницы нет. Возможно, тред удалён."
	case errors.Is(err, board.ErrForbidden):
		return http.StatusForbidden, "Недостаточно прав."
	case errors.Is(err, board.ErrCaptchaNeeded):
		return http.StatusUnprocessableEntity, "Введите капчу."
	case ctx.Err() != nil:
		return http.StatusRequestTimeout, "Запрос прерван."
	}
	return http.StatusInternalServerError, "Ошибка сервера. Попробуйте ещё раз."
}

func (s *Server) fail(w http.ResponseWriter, r *http.Request, v *visitor, err error) {
	status, text := explain(r.Context(), err)
	if v != nil {
		text = view.TranslateError(v.lang, text)
	}
	if status == http.StatusInternalServerError {
		slog.ErrorContext(r.Context(), "request failed", "method", r.Method, "path", r.URL.Path, "err", err)
	}
	if status == http.StatusServiceUnavailable {
		w.Header().Set("Retry-After", "60")
	}
	if wantsJSON(r) {
		writeJSON(w, r, status, map[string]string{"error": text})
		return
	}
	if v == nil {
		http.Error(w, text, status)
		return
	}
	heading := "Не получилось"
	if status == http.StatusNotFound {
		heading = "Не найдено"
	}
	_ = s.show(w, r, status, view.Message(s.page(v, heading), heading, text))
}

func (s *Server) page(v *visitor, title string) view.Page {
	settings := s.Store.Settings()
	p := view.Page{Players: settings.Players, SearchEnabled: settings.Search, ChatFeed: settings.ChatFeed, Releases: settings.Releases, Site: s.site, Title: title, Theme: v.theme, Boards: s.Store.Boards(), Staff: v.staff}
	if settings.Rooms {
		p.Rooms, p.Watched = true, view.Watched(s.Rooms.All())
	}
	return p
}

func (s *Server) show(w http.ResponseWriter, r *http.Request, status int, c templ.Component) error {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	if err := c.Render(r.Context(), w); err != nil {
		slog.DebugContext(r.Context(), "write a page", "path", r.URL.Path, "err", err)
	}
	return nil
}

func wantsJSON(r *http.Request) bool { return r.Header.Get("Accept") == "application/json" }

func writeJSON(w http.ResponseWriter, r *http.Request, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(v); err != nil {
		slog.DebugContext(r.Context(), "write json", "err", err)
	}
}

func pathID(r *http.Request, name string) (int64, error) {
	id, err := strconv.ParseInt(r.PathValue(name), 10, 64)
	if err != nil || id < 1 {
		return 0, board.ErrNotFound
	}
	return id, nil
}

func (s *Server) setCookie(w http.ResponseWriter, name, value string, lifetime time.Duration) {
	http.SetCookie(w, &http.Cookie{
		Name: name, Value: value, Path: "/", MaxAge: int(lifetime.Seconds()),
		HttpOnly: true, SameSite: http.SameSiteLaxMode, Secure: s.Config.BaseURL.Scheme == "https",
	})
}

func seeOther(w http.ResponseWriter, r *http.Request, path string) error {
	http.Redirect(w, r, path, http.StatusSeeOther)
	return nil
}

func checked(form url.Values, name string) bool { return form.Get(name) == "1" }

func number(form url.Values, name string) int {
	n, err := strconv.Atoi(strings.TrimSpace(form.Get(name)))
	if err != nil {
		return -1
	}
	return n
}
