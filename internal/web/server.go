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

	"github.com/rawizhere/pabochan/internal/board"
	"github.com/rawizhere/pabochan/internal/config"
	"github.com/rawizhere/pabochan/internal/identity"
	"github.com/rawizhere/pabochan/internal/kpop"
	"github.com/rawizhere/pabochan/internal/kpopmaxxing"
	"github.com/rawizhere/pabochan/internal/live"
	"github.com/rawizhere/pabochan/internal/media"
	"github.com/rawizhere/pabochan/internal/posting"
	"github.com/rawizhere/pabochan/internal/releases"
	"github.com/rawizhere/pabochan/internal/rooms"
	"github.com/rawizhere/pabochan/internal/store"
	"github.com/rawizhere/pabochan/internal/web/view"
)

// Captcha is what a visitor solves to get posting credits.
type Captcha interface {
	Issue() string
	Verify(id, answer string) bool
	WriteImage(w io.Writer, id string) error
	WriteAudio(w io.Writer, id string) error
}

type ForumBot interface {
	CheckForum(context.Context, int64) error
	SetTopic(context.Context, *board.Staff, int64, bool) error
}

// Deps are the parts the handlers use. BotName returns "" while Telegram is off.
type Deps struct {
	Topics       ForumBot
	Config       config.Config
	Store        *store.Store
	Library      *media.Library
	Posting      *posting.Service
	Hub          *live.Hub
	Releases     *releases.Service
	Captcha      Captcha
	Rooms        *rooms.Service
	Kpop         *kpop.Service
	KpopLayouts  *kpopmaxxing.LayoutCache
	BotName      func() string
	SyncStickers func(context.Context, string) (int, error)
}

type Server struct {
	Deps
	uploads      chan struct{}
	site         view.Site
	hasher       identity.Hasher
	resolver     identity.Resolver
	posts        *limiter
	globalPosts  *limiter
	replies      *limiter
	captchas     *limiter
	previews     *limiter
	covers       *limiter
	searches     *limiter
	logins       *limiter
	lookups      *limiter
	yandexLimits *limiter
	admission    *admission
	cache        fragments
	kpopCache    *kpopSnapshots
	kpopRecovery *kpopRecoveryStore
	builds       *gate
	players      previewCache
	yandex       yandexClient
}

// New builds the HTTP handler.
func New(d Deps) (http.Handler, error) {
	if d.Kpop == nil {
		d.Kpop = kpop.NewService(kpop.NewStoreAdapter(d.Store, d.Library), kpop.ServiceOptions{})
	}
	if d.KpopLayouts == nil {
		d.KpopLayouts = kpopmaxxing.NewLayoutCache()
	}
	builds := newGate(parallelBuilds, buildQueue)
	hasher := identity.NewHasher(d.Config.Secret)
	s := &Server{
		Deps:         d,
		uploads:      make(chan struct{}, 8),
		hasher:       hasher,
		resolver:     identity.Resolver{Header: d.Config.ClientIPHeader, Trusted: d.Config.TrustedProxies},
		previews:     newLimiter(500*time.Millisecond, 40),
		covers:       newLimiter(100*time.Millisecond, 80),
		searches:     newLimiter(time.Second, 12),
		posts:        newLimiter(time.Second, 20),
		globalPosts:  newLimiter(100*time.Millisecond, 120),
		replies:      newLimiter(time.Second/3, 3),
		captchas:     newLimiter(500*time.Millisecond, 30),
		logins:       newLimiter(30*time.Second, 5),
		lookups:      newLimiter(10*time.Second, 10),
		yandexLimits: newLimiter(10*time.Second, 10),
		admission:    &admission{store: d.Store, captcha: d.Captcha, hasher: hasher, risk: newRisk()},
		cache:        fragments{builds: builds, pageChanges: d.Store.PageChanges},
		kpopCache:    newKpopSnapshots(),
		kpopRecovery: newKpopRecoveryStore(),
		builds:       builds,
		players:      previewCache{fetcher: defaultPreviewFetcher(d.Config.PreviewUserAgent)},
		site: view.Site{
			Name:     d.Config.SiteName,
			BaseURL:  d.Config.Origin(),
			Location: d.Config.Location,
			CSS:      assetURL("app.css"),
			KpopCSS:  assetURL("kpopmaxxing/kpopmaxxing.css"),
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
	mux := http.NewServeMux()
	s.registerFiles(mux.Handle)
	mux.Handle("/", compress(s.routes()))
	return s.observe(secure(csrf.Handler(mux))), nil
}

func (s *Server) registerFiles(add func(string, http.Handler)) {
	add("GET /media/{name}", s.publicFile(s.mediaFile))
	add("GET /thumb/{name}", s.publicFile(s.thumbFile))
	add("GET /sticker/{name}", s.publicFile(s.stickerFile))
	add("GET /releases/cover/{name}", s.publicFile(s.releaseCoverFile))
}

func (s *Server) routes() http.Handler {
	mux := http.NewServeMux()
	s.register(mux.Handle)
	return mux
}

func (s *Server) register(add func(string, http.Handler)) {
	handle := func(pattern string, h handler) { add(pattern, s.wrap(h, formLimit)) }
	upload := func(pattern string, h handler) { add(pattern, s.wrap(h, uploadLimit)) }
	staff := func(pattern string, h handler) { handle(pattern, s.staffOnly(h)) }
	admin := func(pattern string, h handler) { handle(pattern, s.adminOnly(h)) }

	handle("GET /{$}", s.home)
	handle("GET /media/yandex/{name}", s.yandexSearch)
	handle("POST /lang", s.setLang)
	handle("GET /{board}", s.addSlash)
	handle("GET /{board}/{$}", s.boardPage)
	upload("POST /{board}/{$}", s.submit)
	handle("GET /{board}/{thread}", s.thread)
	upload("POST /{board}/{thread}", s.submit)

	handle("GET /rooms/{$}", s.rooms)
	handle("GET /rooms/search", s.searchYouTube)
	handle("GET /rooms/active", s.activeRooms)
	upload("POST /rooms/{$}", s.createRoom)
	handle("GET /rooms/{id}/panel", s.roomPanel)
	upload("POST /rooms/{id}/videos", s.addVideo)
	handle("POST /rooms/{id}/queue/clear", s.clearQueue)
	handle("POST /rooms/{id}/queue/shuffle", s.shuffleQueue)
	handle("POST /rooms/{id}/videos/{video}/up", s.upVideo)
	handle("POST /rooms/{id}/videos/{video}/move", s.moveVideo)
	handle("POST /rooms/{id}/videos/{video}/skip", s.skipVideo)
	handle("POST /rooms/{id}/control", s.controlRoom)
	handle("POST /rooms/{id}/settings", s.updateRoom)
	handle("POST /rooms/{id}/archive", s.archiveRoom)

	handle("GET /posts/player/{kind}/{mediaID}", s.playerPreview)
	handle("GET /posts/player/youtube/{mediaID}/cover", s.cover)
	handle("GET /posts/mine", s.ownPosts)
	handle("GET /posts/search", s.search)
	handle("GET /posts/{id}", s.postActions)
	handle("GET /posts/{id}/embed", s.embed)
	handle("POST /posts/{id}/react", s.react)
	handle("POST /posts/{id}/poll", s.votePoll)
	handle("POST /posts/{id}/report", s.report)
	handle("POST /posts/{id}/delete", s.deleteOwn)
	staff("POST /posts/{id}/moderate", s.moderate)
	staff("POST /posts/{id}/dismiss", s.dismiss)
	staff("POST /threads/{id}/topic", s.threadTopic)
	staff("POST /threads/{id}/flags", s.threadFlags)

	handle("GET /releases", s.releasesOnly(s.releasesSlash))
	handle("GET /releases/{$}", s.releasesOnly(s.releases))

	handle("GET /kpopmaxxing", s.kpopOnly(s.kpopSeasons))
	handle("GET /kpopmaxxing/api/search", s.kpopOnly(s.kpopSearch))
	handle("GET /kpopmaxxing/{season}", s.kpopOnly(s.kpopSeason))
	handle("POST /kpopmaxxing/{season}/ballots", s.kpopOnly(s.kpopCreateBallot))
	handle("GET /kpopmaxxing/{season}/edit/s/{secret}", s.kpopOnly(s.kpopRecoverBallot))
	handle("GET /kpopmaxxing/{season}/edit/{public_id}", s.kpopOnly(s.kpopEditBallot))
	upload("POST /kpopmaxxing/{season}/edit/{public_id}", s.kpopOnly(s.kpopSaveBallot))
	upload("POST /kpopmaxxing/{season}/edit/{public_id}/poster", s.kpopOnly(s.kpopUploadPoster))
	upload("POST /kpopmaxxing/{season}/edit/{public_id}/file/{slot}", s.kpopOnly(s.kpopUploadSlotFile))
	handle("DELETE /kpopmaxxing/{season}/edit/{public_id}/file/{slot}", s.kpopOnly(s.kpopDeleteSlotFile))
	handle("GET /kpopmaxxing/{season}/wrapped", s.kpopOnly(s.kpopWrapped))
	handle("GET /kpopmaxxing/{season}/wrapped.json", s.kpopOnly(s.kpopArtifact("wrapped")))
	handle("GET /kpopmaxxing/{season}/deck.json", s.kpopOnly(s.kpopArtifact("deck")))
	handle("GET /kpopmaxxing/{season}/details.json", s.kpopOnly(s.kpopArtifact("details")))
	handle("GET /kpopmaxxing/{season}/layout.json", s.kpopOnly(s.kpopArtifact("layout")))
	handle("GET /kpopmaxxing/{season}/cues.json", s.kpopOnly(s.kpopArtifact("cues")))
	handle("GET /kpopmaxxing/{season}/details", s.kpopOnly(s.kpopDetails))
	handle("POST /kpopmaxxing/{season}/queue-mvs", s.kpopOnly(s.kpopQueueMVs))
	handle("GET /f/{legacy_id}", s.kpopOnly(s.kpopLegacyRedirect))

	handle("GET /events/{thread}", s.events)
	handle("GET /events/{thread}/state", s.threadState)
	handle("GET /stickers.json", s.stickersJSON)
	handle("GET /captcha/{file}", s.captchaFile)
	add("GET /static/{name}", http.HandlerFunc(static))
	add("GET /static/kpopmaxxing/{name...}", http.HandlerFunc(staticKpopmaxxing))
	add("GET /static/js/{version}/kpopmaxxing/{name...}", http.HandlerFunc(staticKpopmaxxing))
	add("GET /static/js/{version}/{name}", http.HandlerFunc(static))
	add("GET /static/icons/{name}", http.HandlerFunc(staticIcon))
	add("GET /robots.txt", http.HandlerFunc(robots))
	add("GET /favicon.ico", http.HandlerFunc(s.favicon))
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
	admin("GET /staff/kpopmaxxing", s.staffKpopSettings)
	admin("POST /staff/kpopmaxxing", s.staffSaveKpopSettings)
	admin("POST /staff/kpopmaxxing/sync", s.staffKpopSync)
	admin("GET /staff/kpopmaxxing/posters", s.staffKpopPosters)
	admin("GET /staff/kpopmaxxing/seasons", s.staffKpopSeasons)
	admin("POST /staff/kpopmaxxing/seasons", s.staffKpopCreateSeason)
	admin("GET /staff/kpopmaxxing/seasons/{slug}", s.staffKpopSeason)
	admin("POST /staff/kpopmaxxing/seasons/{slug}", s.staffKpopEditSeason)
	admin("POST /staff/kpopmaxxing/seasons/{slug}/status", s.staffKpopSeasonStatus)
	admin("POST /staff/kpopmaxxing/seasons/{slug}/freeze", s.staffKpopFreezeSeason)
	admin("GET /staff/kpopmaxxing/builder", s.staffKpopBuilder)
	admin("POST /staff/kpopmaxxing/builder", s.staffKpopSaveBuilder)
	admin("POST /staff/kpopmaxxing/builder/preview-layout", s.staffKpopPreviewLayout)
	admin("GET /staff/kpopmaxxing/ballots", s.staffKpopBallots)
	admin("POST /staff/kpopmaxxing/ballots/curations", s.staffKpopSaveCurations)
	admin("POST /staff/kpopmaxxing/ballots/matches", s.staffKpopMatchSongs)
	admin("POST /staff/kpopmaxxing/ballots/match", s.staffKpopSetMatch)
	admin("POST /staff/kpopmaxxing/ballots/playlist", s.staffKpopPlaylist)
	admin("POST /staff/kpopmaxxing/ballots/{id}", s.staffKpopBallotAction)
	admin("GET /staff/kpopmaxxing/wrapped", s.staffKpopWrapped)
	admin("POST /staff/kpopmaxxing/wrapped", s.staffKpopSaveWrapped)
	admin("POST /staff/kpopmaxxing/wrapped/publish", s.staffKpopPublishWrapped)
	upload("POST /staff/kpopmaxxing/wrapped/audio", s.adminOnly(s.staffKpopUploadAudio))
	admin("GET /staff/kpopmaxxing/catalog", s.staffKpopCatalog)
	admin("POST /staff/kpopmaxxing/catalog/enrich", s.staffKpopEnrichArtist)
	admin("GET /staff/kpopmaxxing/catalog/{kind}/{id}", s.staffKpopCatalogEntry)
	upload("POST /staff/kpopmaxxing/catalog/{kind}/{id}", s.adminOnly(s.staffKpopSaveCatalogEntry))
	admin("GET /staff/accounts", s.accounts)
	admin("POST /staff/accounts", s.createAccount)
	admin("POST /staff/accounts/{id}/role", s.setRole)
	admin("POST /staff/accounts/{id}/delete", s.deleteAccount)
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
	"connect-src 'self'; frame-src 'self' https://www.youtube.com https://www.youtube-nocookie.com https://open.spotify.com; form-action 'self' https://lens.google.com https://www.google.com; base-uri 'none'; frame-ancestors 'self'; " +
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
				http.Error(w, "Server error", http.StatusInternalServerError)
			}
			slog.DebugContext(r.Context(), "request", "method", r.Method, "path", r.URL.Path, "took", time.Since(start))
		}()
		next.ServeHTTP(w, r)
	})
}
