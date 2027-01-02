// Command chan serves the imageboard and runs setup subcommands (admin, password).
package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"sync"
	"syscall"
	"time"
	_ "time/tzdata"

	"github.com/rawizhere/pabochan/internal/awards"
	"github.com/rawizhere/pabochan/internal/captcha"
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
	"github.com/rawizhere/pabochan/internal/telegram"
	"github.com/rawizhere/pabochan/internal/web"
	"github.com/rawizhere/pabochan/internal/web/view"
)

const (
	upkeepInterval  = 10 * time.Minute
	shutdownTimeout = 20 * time.Second
	requestTimeout  = 30 * time.Second
)

func main() {
	slog.SetDefault(slog.New(slog.NewJSONHandler(os.Stderr, nil)))
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	err := run(ctx, os.Args[1:])
	stop()
	if err != nil {
		slog.Error("stopped", "err", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, args []string) error {
	cfg, err := config.Load()
	if err != nil {
		return fmt.Errorf("config: %w", err)
	}
	db, err := store.Open(ctx, cfg.DatabaseURL)
	if err != nil {
		return err
	}
	defer db.Close()
	switch {
	case len(args) == 0:
		return serve(ctx, cfg, db)
	case len(args) == 2 && args[0] == "admin":
		return withPassword(func(password string) error {
			return db.CreateAccount(ctx, nil, args[1], password, true)
		})
	case len(args) == 2 && args[0] == "password":
		return withPassword(func(password string) error { return db.SetPassword(ctx, args[1], password) })
	case (len(args) == 2 || len(args) == 3) && args[0] == "kpop-import-2026":
		filesDir := ""
		if len(args) == 3 {
			filesDir = args[2]
		}
		return importKpop2026(ctx, cfg, db, args[1], filesDir)
	}
	return errors.New("usage: chan [admin NAME | password NAME | kpop-import-2026 JSON [FILES_DIR]]")
}

func withPassword(fn func(string) error) error {
	fmt.Fprint(os.Stderr, "Password: ")
	line, err := bufio.NewReader(os.Stdin).ReadString('\n')
	password := strings.TrimRight(line, "\r\n")
	if err != nil && password == "" {
		return fmt.Errorf("read the password: %w", err)
	}
	return fn(password)
}

func serve(ctx context.Context, cfg config.Config, db *store.Store) error {
	library, err := media.Open(cfg.DataDir)
	if err != nil {
		return err
	}
	// Large form uploads wait on disk next to the library, not in a small /tmp of a container.
	if err := os.Setenv("TMPDIR", library.TempDir()); err != nil {
		return err
	}
	hub := live.NewHub(view.RenderPost(cfg.Location, cfg.Origin()))
	posts := posting.New(db, library, hub)

	var background sync.WaitGroup
	defer background.Wait()
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()

	botName := func() string { return "" }
	var topicBot web.ForumBot
	var syncStickers func(context.Context, string) (int, error)
	if cfg.TelegramToken != "" {
		bot := telegram.New(telegram.Deps{
			API: cfg.TelegramAPI, Token: cfg.TelegramToken,
			Store: db, Posting: posts, Library: library,
			Hasher: identity.NewHasher(cfg.Secret), SiteURL: cfg.Origin(), Viewers: hub.Viewers,
		})
		topicBot = bot
		botName = bot.Name
		syncStickers = bot.SyncStickers
		background.Go(func() { bot.Run(ctx) })
	}
	background.Go(func() { upkeep(ctx, db, library) })
	var spotifyClient *kpop.SpotifyClient
	if cfg.SpotifyClientID != "" {
		spotifyClient = kpop.NewSpotifyClient(kpop.SpotifyConfig{
			ClientID:     cfg.SpotifyClientID,
			ClientSecret: cfg.SpotifyClientSecret,
			RefreshToken: cfg.SpotifyRefreshToken,
		})
	}
	kworb := kpop.NewKworbProvider("", nil)
	kpopSvc := kpop.NewService(kpop.NewStoreAdapter(db, library), kpop.ServiceOptions{
		Spotify:    spotifyClient,
		Plays:      []kpop.PlaysProvider{kworb, kpop.NewStreamCloutProvider("", nil)},
		SongPlays:  kworb,
		Enabled:    func() bool { return db.Settings().KpopSyncEnabled },
		SyncHours:  func() int { return db.Settings().KpopSyncHours },
		PlaysHours: func() int { return db.Settings().KpopPlaysHours },
	})
	background.Go(func() { kpopSvc.Run(ctx) })
	calendar := releases.New(db, library)
	calendar.OnCheck(func(ctx context.Context, newArtists []int64) {
		if err := kpopSvc.Reload(ctx); err != nil && ctx.Err() == nil {
			slog.WarnContext(ctx, "kpop: reload the catalog after a calendar check", "err", err)
		}
		for _, id := range newArtists {
			kpopSvc.EnrichArtist(id)
		}
	})
	background.Go(func() { calendar.Run(ctx) })

	var lookup rooms.Lookup
	if cfg.YouTubeKey != "" {
		lookup = rooms.NewYouTube(cfg.YouTubeKey)
	}
	watch := rooms.New(db, hub, lookup)
	background.Go(func() { watch.Run(ctx) })

	handler, err := web.New(web.Deps{
		Topics: topicBot, Config: cfg, Store: db, Library: library, Posting: posts, Hub: hub, Captcha: captcha.New(), Rooms: watch, Releases: calendar, Kpop: kpopSvc, KpopLayouts: kpopmaxxing.NewLayoutCache(), BotName: botName, SyncStickers: syncStickers,
	})
	if err != nil {
		return err
	}
	return listen(ctx, cfg.Addr, handler, hub)
}

func listen(ctx context.Context, addr string, handler http.Handler, hub *live.Hub) error {
	server := &http.Server{
		Addr: addr, Handler: handler,
		ReadHeaderTimeout: 10 * time.Second, ReadTimeout: requestTimeout, WriteTimeout: requestTimeout, IdleTimeout: 2 * time.Minute,
	}
	server.RegisterOnShutdown(hub.Close)
	failed := make(chan error, 1)
	go func() { failed <- server.ListenAndServe() }()
	slog.InfoContext(ctx, "listening", "addr", addr)
	select {
	case err := <-failed:
		return err
	case <-ctx.Done():
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), shutdownTimeout)
	defer cancel()
	return server.Shutdown(ctx)
}

func upkeep(ctx context.Context, db *store.Store, library *media.Library) {
	for {
		if err := errors.Join(db.Expire(ctx), db.CleanMedia(ctx, library), db.DropUnusedFiles(ctx, library.Remove)); err != nil && ctx.Err() == nil {
			slog.ErrorContext(ctx, "upkeep", "err", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(upkeepInterval):
		}
	}
}

func importKpop2026(ctx context.Context, cfg config.Config, db *store.Store, path, filesDir string) error {
	raw, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	var season kpopmaxxing.Legacy2026
	if err := json.Unmarshal(raw, &season); err != nil {
		return fmt.Errorf("parse %s: %w", path, err)
	}
	if len(season.Forms) == 0 {
		return fmt.Errorf("%s has no forms", path)
	}
	var library *media.Library
	if filesDir != "" {
		if library, err = media.Open(cfg.DataDir); err != nil {
			return err
		}
	}
	return awards.Import2026(ctx, db, library, season, filesDir)
}
