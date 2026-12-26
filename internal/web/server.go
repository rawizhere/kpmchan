// Package web is the HTTP side of the board.
package web

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"runtime/debug"
	"time"

	"github.com/klauspost/compress/gzhttp"

	"github.com/rawizhere/kpmchan/internal/board"
	"github.com/rawizhere/kpmchan/internal/config"
	"github.com/rawizhere/kpmchan/internal/identity"
	"github.com/rawizhere/kpmchan/internal/live"
	"github.com/rawizhere/kpmchan/internal/media"
	"github.com/rawizhere/kpmchan/internal/posting"
	"github.com/rawizhere/kpmchan/internal/releases"
	"github.com/rawizhere/kpmchan/internal/rooms"
	"github.com/rawizhere/kpmchan/internal/store"
	"github.com/rawizhere/kpmchan/internal/web/view"
)

// Captcha is what a visitor solves to get posting credits.
type Captcha interface {
	Issue() string
	Verify(id, answer string) bool
	WriteImage(w io.Writer, id string) error
	WriteAudio(w io.Writer, id string) error
}

// Deps are the parts the handlers use. BotName returns "" while Telegram is off.
type Deps struct {
	Config       config.Config
	Store        *store.Store
	Library      *media.Library
	Posting      *posting.Service
	Hub          *live.Hub
	Releases     *releases.Service
	Captcha      Captcha
	Rooms        *rooms.Service
	BotName      func() string
	SyncStickers func(context.Context, string) (int, error)
}

type Server struct {
	Deps
	site        view.Site
	hasher      identity.Hasher
	resolver    identity.Resolver
	posts       *limiter
	globalPosts *limiter
	captchas    *limiter
	previews    *limiter
	searches    *limiter
	logins      *limiter
	lookups     *limiter
	claims      *limiter
	cache       fragments
	builds      *gate
	players     previewCache
}

// New builds the HTTP handler.
func New(d Deps) (http.Handler, error) {
	builds := newGate(parallelBuilds, buildQueue)
	s := &Server{
		Deps:        d,
		hasher:      identity.NewHasher(d.Config.Secret),
		resolver:    identity.Resolver{Header: d.Config.ClientIPHeader, Trusted: d.Config.TrustedProxies},
		previews:    newLimiter(500*time.Millisecond, 40),
		searches:    newLimiter(time.Second, 12),
		posts:       newLimiter(time.Second, 20),
		globalPosts: newLimiter(100*time.Millisecond, 120),
		captchas:    newLimiter(500*time.Millisecond, 30),
		logins:      newLimiter(30*time.Second, 5),
		lookups:     newLimiter(10*time.Second, 10),
		claims:      newLimiter(30*time.Second, 5),
		cache:       fragments{builds: builds},
		builds:      builds,
		players:     previewCache{fetcher: defaultPreviewFetcher(d.Config.PreviewUserAgent)},
		site: view.Site{
			Name:     d.Config.SiteName,
			BaseURL:  d.Config.Origin(),
			Location: d.Config.Location,
			CSS:      assetURL("app.css"),
			JS:       scriptURL(),
			Icon:     assetURL("icon.svg"),
		},
	}
	compress, err := gzhttp.NewWrapper(gzhttp.MinSize(1024), gzhttp.ContentTypes([]string{"text/html", "text/css", "text/javascript", "image/svg+xml", "application/json"}))
	if err != nil {
		return nil, err
	}
	csrf := http.NewCrossOriginProtection()
	if err := csrf.AddTrustedOrigin(s.site.BaseURL); err != nil {
		return nil, err
	}
	return s.observe(secure(csrf.Handler(compress(s.routes())))), nil
}

func (s *Server) routes() http.Handler {
	mux := http.NewServeMux()
	handle := func(pattern string, h handler) { mux.Handle(pattern, s.wrap(h, formLimit)) }
	upload := func(pattern string, h handler) { mux.Handle(pattern, s.wrap(h, uploadLimit)) }
	staff := func(pattern string, h handler) { mux.Handle(pattern, s.wrap(s.staffOnly(h), formLimit)) }
	admin := func(pattern string, h handler) { mux.Handle(pattern, s.wrap(s.adminOnly(h), formLimit)) }

	handle("GET /{$}", s.home)
	handle("POST /lang", s.setLang)
	handle("GET /{board}", s.addSlash)
	handle("GET /{board}/{$}", s.boardPage)
	upload("POST /{board}/{$}", s.submit)
	handle("GET /{board}/{thread}", s.thread)
	upload("POST /{board}/{thread}", s.submit)

	handle("GET /rooms/{$}", s.rooms)
	handle("GET /rooms/search", s.searchYouTube)
	upload("POST /rooms/{$}", s.createRoom)
	handle("GET /rooms/{id}/panel", s.roomPanel)
	upload("POST /rooms/{id}/videos", s.addVideo)
	handle("POST /rooms/{id}/videos/{video}/up", s.upVideo)
	handle("POST /rooms/{id}/videos/{video}/move", s.moveVideo)
	handle("POST /rooms/{id}/videos/{video}/skip", s.skipVideo)
	handle("POST /rooms/{id}/control", s.controlRoom)
	handle("POST /rooms/{id}/claim", s.claimRoom)

	handle("GET /posts/player/{kind}/{mediaID}", s.playerPreview)
	handle("GET /posts/player/youtube/{mediaID}/cover", s.cover)
	handle("GET /posts/mine", s.ownPosts)
	handle("GET /posts/search", s.search)
	handle("GET /posts/{id}", s.postActions)
	handle("GET /posts/{id}/embed", s.embed)
	handle("POST /posts/{id}/react", s.react)
	handle("POST /posts/{id}/report", s.report)
	handle("POST /posts/{id}/delete", s.deleteOwn)
	staff("POST /posts/{id}/moderate", s.moderate)
	staff("POST /posts/{id}/dismiss", s.dismiss)
	staff("POST /threads/{id}/flags", s.threadFlags)

	handle("GET /releases", s.releasesOnly(s.releasesSlash))
	handle("GET /releases/{$}", s.releasesOnly(s.releases))
	handle("GET /releases/cover/{name}", s.releasesOnly(s.releaseCover))

	handle("GET /events/{thread}", s.events)
	handle("GET /media/{name}", s.media)
	handle("GET /thumb/{name}", s.thumb)
	handle("GET /sticker/{name}", s.sticker)
	handle("GET /stickers.json", s.stickersJSON)
	handle("GET /captcha/{file}", s.captchaFile)
	mux.HandleFunc("GET /static/{name}", static)
	mux.HandleFunc("GET /static/js/{version}/{name}", static)
	mux.HandleFunc("GET /static/icons/{name}", staticIcon)
	mux.HandleFunc("GET /robots.txt", robots)
	handle("GET /healthz", s.health)

	handle("GET /staff/login", s.loginPage)
	handle("POST /staff/login", s.login)
	staff("POST /staff/logout", s.logout)
	staff("GET /staff", s.reports)
	staff("GET /staff/bans", s.bans)
	staff("POST /staff/bans/{id}/lift", s.unban)
	staff("GET /staff/log", s.modLog)
	staff("GET /staff/boards", s.staffBoards)
	admin("POST /staff/boards", s.createBoard)
	staff("GET /staff/boards/{slug}", s.staffBoard)
	staff("POST /staff/boards/{slug}", s.updateBoard)
	admin("POST /staff/boards/{slug}/telegram/code", s.telegramCode)
	admin("POST /staff/boards/{slug}/telegram", s.telegramOptions)
	upload("POST /staff/boards/{slug}/telegram/thread", s.adminOnly(s.updateChatThread))
	admin("POST /staff/boards/{slug}/telegram/unlink", s.telegramUnlink)
	admin("POST /staff/telegram/retry", s.telegramRetry)
	admin("GET /staff/settings", s.settings)
	admin("POST /staff/settings", s.saveSettings)
	admin("POST /staff/settings/stickers/sync", s.syncStickers)
	admin("GET /staff/releases", s.staffReleases)
	admin("POST /staff/releases", s.saveReleaseSettings)
	admin("POST /staff/releases/artists", s.saveReleaseArtists)
	admin("POST /staff/releases/check", s.checkReleases)
	admin("GET /staff/accounts", s.accounts)
	admin("POST /staff/accounts", s.createAccount)
	admin("POST /staff/accounts/{id}/role", s.setRole)
	admin("POST /staff/accounts/{id}/delete", s.deleteAccount)
	return mux
}

// findBoard hides boards the visitor may not see.
func (s *Server) findBoard(v *visitor, slug string) (board.Board, error) {
	if slug == board.RoomsSlug && s.Store.Settings().Rooms {
		return board.RoomsBoard, nil
	}
	for _, b := range s.Store.Boards() {
		if b.Slug == slug && v.staff.CanView(b) {
			return b, nil
		}
	}
	return board.Board{}, board.ErrNotFound
}

const contentPolicy = "default-src 'none'; script-src 'self'; style-src 'self'; img-src 'self' blob:; media-src 'self' https://video.twimg.com https://i.imgur.com; font-src 'self'; " +
	"connect-src 'self'; frame-src https://www.youtube-nocookie.com https://open.spotify.com; form-action 'self'; base-uri 'none'; frame-ancestors 'none'; " +
	"require-trusted-types-for 'script'; trusted-types board"

func secure(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Content-Security-Policy", contentPolicy)
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "same-origin")
		h.Set("Cross-Origin-Opener-Policy", "same-origin")
		h.Set("Cross-Origin-Resource-Policy", "same-origin")
		h.Set("Permissions-Policy", "camera=(), microphone=(), geolocation=()")
		h.Set("Cache-Control", "private, no-cache")
		next.ServeHTTP(w, r)
	})
}

// observe recovers from panics. Request logs stay without addresses.
func (s *Server) observe(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		defer func() {
			if p := recover(); p != nil {
				if err, ok := p.(error); ok && errors.Is(err, http.ErrAbortHandler) {
					panic(p)
				}
				slog.ErrorContext(r.Context(), "panic", "method", r.Method, "path", r.URL.Path, "panic", p, "stack", string(debug.Stack()))
				http.Error(w, "Ошибка сервера", http.StatusInternalServerError)
			}
			slog.DebugContext(r.Context(), "request", "method", r.Method, "path", r.URL.Path, "took", time.Since(start))
		}()
		next.ServeHTTP(w, r)
	})
}
