package web

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/a-h/templ"
	"golang.org/x/text/language"

	"github.com/rawizhere/pabochan/internal/board"
	"github.com/rawizhere/pabochan/internal/identity"
	"github.com/rawizhere/pabochan/internal/web/view"
)

const (
	posterCookie   = "poster"
	sessionCookie  = "session"
	langCookie     = "lang"
	themeCookie    = "theme"
	posterLifetime = 30 * 24 * time.Hour
	formLimit      = 64 << 10
	schemaLimit    = 1 << 20 // the nominations of a season as JSON
)

const tooManyRequests = board.Invalid("Too many requests. Wait a minute.")

// visitor is who sent the request. staff is nil for ordinary visitors.
type visitor struct {
	actor    []byte
	subnet   []byte
	poster   []byte
	staff    *board.Staff
	lang     string
	theme    string
	framed   bool
	newcomer bool
}

type handler func(w http.ResponseWriter, r *http.Request, v *visitor) error

func detectLang(r *http.Request) string {
	if c, err := r.Cookie(langCookie); err == nil {
		if c.Value == "en" || c.Value == "ru" || c.Value == "ko" {
			return c.Value
		}
	}
	return matchAcceptLanguage(r.Header.Get("Accept-Language"))
}

var acceptLangQRe = regexp.MustCompile(`^(?:0(?:\.[0-9]{1,3})?|1(?:\.0{1,3})?)$`)

// matchAcceptLanguage picks the highest-q supported base language (en/ru/ko), skipping malformed tags.
func matchAcceptLanguage(header string) string {
	bestLang := "en"
	bestQ := 0.0
	for item := range strings.SplitSeq(header, ",") {
		tagPart, params, hasParams := strings.Cut(strings.TrimSpace(item), ";")
		tagPart = strings.TrimSpace(tagPart)
		if tagPart == "" || tagPart == "*" || strings.Contains(tagPart, "_") {
			continue
		}
		q := 1.0
		if hasParams {
			validQ := true
			for p := range strings.SplitSeq(params, ";") {
				p = strings.TrimSpace(p)
				if p == "" {
					continue
				}
				k, v, ok := strings.Cut(p, "=")
				if !strings.EqualFold(strings.TrimSpace(k), "q") {
					continue
				}
				v = strings.TrimSpace(v)
				if !ok || !acceptLangQRe.MatchString(v) {
					validQ = false
					break
				}
				parsed, err := strconv.ParseFloat(v, 64)
				if err != nil {
					validQ = false
					break
				}
				q = parsed
			}
			if !validQ || q == 0 {
				continue
			}
		}
		tag, err := language.Parse(tagPart)
		if err != nil {
			continue
		}
		base, conf := tag.Base()
		if conf != language.Exact {
			continue
		}
		code := base.String()
		if code != "en" && code != "ru" && code != "ko" {
			continue
		}
		if q > bestQ {
			bestQ = q
			bestLang = code
		}
	}
	return bestLang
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
	v := &visitor{actor: s.hasher.Addr(ip), subnet: s.hasher.Subnet(ip), lang: detectLang(r), theme: detectTheme(r), framed: r.Header.Get("Sec-Fetch-Dest") == "iframe"}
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
			r = r.WithContext(view.WithKpopmaxxing(view.WithLang(view.WithOrigin(r.Context(), s.site.BaseURL), v.lang), s.Store.Settings().Kpopmaxxing))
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
	lang := view.NormalizeLang(r.PostForm.Get("lang"))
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
		v.lang = "en"
		r = r.WithContext(view.WithLang(r.Context(), "en"))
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
	lang := view.LangOf(ctx)
	if limit, ok := errors.AsType[board.LimitError](err); ok {
		return http.StatusUnprocessableEntity, view.Format(lang, limit.Format, limit.Values...)
	}
	if invalid, ok := errors.AsType[board.Invalid](err); ok {
		if invalid == tooManyRequests {
			return http.StatusTooManyRequests, view.Translate(lang, invalid.Error())
		}
		return http.StatusUnprocessableEntity, view.Translate(lang, invalid.Error())
	}
	if fast, ok := errors.AsType[board.TooFast](err); ok {
		return http.StatusTooManyRequests, view.Format(lang, board.TooFastFormat, fast.Seconds())
	}
	if banned, ok := errors.AsType[board.Banned](err); ok {
		return http.StatusForbidden, view.Translate(lang, banned.Error())
	}
	if _, ok := errors.AsType[*http.MaxBytesError](err); ok {
		return http.StatusRequestEntityTooLarge, view.Translate(lang, "The files are too large.")
	}
	switch {
	case errors.Is(err, errBusy):
		return http.StatusServiceUnavailable, view.Translate(lang, "The server is busy. Try again in a minute.")
	case errors.Is(err, board.ErrNotFound):
		return http.StatusNotFound, view.Translate(lang, "This page does not exist. The thread may have been deleted.")
	case errors.Is(err, board.ErrForbidden):
		return http.StatusForbidden, view.Translate(lang, "You do not have access.")
	case errors.Is(err, board.ErrCaptchaNeeded):
		return http.StatusUnprocessableEntity, view.Translate(lang, "Solve the captcha.")
	case ctx.Err() != nil:
		return http.StatusRequestTimeout, view.Translate(lang, "The request was cancelled.")
	}
	return http.StatusInternalServerError, view.Translate(lang, "Server error. Try again.")
}

func (s *Server) fail(w http.ResponseWriter, r *http.Request, v *visitor, err error) {
	status, text := explain(r.Context(), err)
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
	heading := "Something went wrong"
	if status == http.StatusNotFound {
		heading = "Not found"
	}
	_ = s.show(w, r, status, view.Message(s.page(v, view.Translate(v.lang, heading)), heading, text))
}

func (s *Server) page(v *visitor, title string) view.Page {
	settings := s.Store.Settings()
	p := view.Page{Players: settings.Players, YouTubeNoCookie: settings.YouTubeNoCookie, SearchEnabled: settings.Search, ChatFeed: settings.ChatFeed, Releases: settings.Releases, Kpopmaxxing: settings.Kpopmaxxing, Site: s.site, Title: title, Theme: v.theme, Framed: v.framed, Boards: s.Store.Boards(), Staff: v.staff}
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
