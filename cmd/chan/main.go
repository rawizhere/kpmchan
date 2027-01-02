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
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"
	_ "time/tzdata"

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
		coversDir := ""
		if len(args) == 3 {
			coversDir = args[2]
		}
		return importKpop2026(ctx, cfg, db, args[1], coversDir)
	}
	return errors.New("usage: chan [admin NAME | password NAME | kpop-import-2026 JSON [COVERS_DIR]]")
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
	kpopSvc := kpop.NewService(kpop.NewStoreAdapter(db), library, kpop.ServiceOptions{
		Spotify:    spotifyClient,
		Plays:      []kpop.PlaysProvider{kpop.NewKworbProvider("", nil), kpop.NewStreamCloutProvider("", nil)},
		Kastden:    kpop.NewKastdenClient("", nil),
		Kprofiles:  kpop.NewKprofilesClient("", nil),
		Enabled:    func() bool { return db.Settings().KpopSyncEnabled },
		SyncHours:  func() int { return db.Settings().KpopSyncHours },
		PlaysHours: func() int { return db.Settings().KpopPlaysHours },
	})
	background.Go(func() { kpopSvc.Run(ctx) })
	calendar := releases.New(db, library)
	calendar.SetArtistHook(func(id int64) { kpopSvc.EnrichArtist(id) })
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

func importKpop2026(ctx context.Context, cfg config.Config, db *store.Store, path, coversDir string) error {
	raw, err := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("read %s: %w", path, err)
	}
	var legacy []kpopmaxxing.LegacyForm
	if err := json.Unmarshal(raw, &legacy); err != nil {
		return fmt.Errorf("parse %s: %w", path, err)
	}
	var library *media.Library
	if coversDir != "" {
		library, err = media.Open(cfg.DataDir)
		if err != nil {
			return fmt.Errorf("open media library: %w", err)
		}
	}
	schema := kpopmaxxing.Build2026Schema()
	schemaRaw, err := json.Marshal(schema)
	if err != nil {
		return err
	}
	titleRaw, _ := json.Marshal(schema.Title)
	se, err := db.SeasonBySlug(ctx, schema.Slug)
	if err != nil {
		id, err := db.CreateSeason(ctx, store.KpopSeason{
			Slug: schema.Slug, Title: titleRaw, Status: "closed",
			Timezone: "UTC", MinFill: schema.MinFill, Schema: schemaRaw, SchemaRev: schema.Rev,
		})
		if err != nil {
			return err
		}
		se, err = db.SeasonByID(ctx, id)
		if err != nil {
			return err
		}
	} else {
		schema.MinFill = se.MinFill
	}
	converted, err := kpopmaxxing.ConvertLegacyBallots(schema.Slug, legacy)
	if err != nil {
		return err
	}
	imported, filesImported := 0, 0
	settings := db.Settings()
	for _, mb := range converted {
		var ballotID int64
		if mb.LegacyID != "" {
			if existing, err := db.BallotByLegacyID(ctx, mb.LegacyID); err == nil {
				ballotID = existing.ID
			}
		}
		if ballotID == 0 {
			stateRaw, err := json.Marshal(mb.Ballot.State)
			if err != nil {
				return err
			}
			_, secretHash, err := kpopmaxxing.GenerateEditSecret()
			if err != nil {
				return err
			}
			nick := kpopmaxxing.Author(mb.Ballot.State)
			if nick == "" {
				nick = "Anonymous"
			}
			legacyID := mb.LegacyID
			created, err := db.CreateBallot(ctx, store.KpopBallot{
				SeasonID: se.ID, PublicID: mb.PublicID, EditSecretHash: secretHash,
				LegacyID: &legacyID, AuthorNick: nick, Version: 1,
				State: stateRaw, StateHash: kpopmaxxing.StateHash(mb.Ballot.State), Excluded: mb.Ballot.Excluded,
			})
			if err != nil {
				return err
			}
			ballotID = created.ID
			imported++
		}
		if library != nil && len(mb.Ballot.Images) > 0 {
			existingFiles, err := db.ListBallotFiles(ctx, ballotID)
			if err != nil {
				return err
			}
			have := make(map[string]bool, len(existingFiles))
			for _, ef := range existingFiles {
				have[ef.Slot] = true
			}
			for slot, filename := range mb.Ballot.Images {
				if have[slot] || strings.TrimSpace(filename) == "" {
					continue
				}
				srcPath := filepath.Join(coversDir, filepath.Base(filename))
				f, err := os.Open(srcPath)
				if err != nil {
					slog.WarnContext(ctx, "kpop 2026 import: missing cover", "ballot", mb.LegacyID, "slot", slot, "file", srcPath, "err", err)
					continue
				}
				staged, err := library.Stage(ctx, f, filename, settings)
				_ = f.Close()
				if err != nil {
					slog.WarnContext(ctx, "kpop 2026 import: stage cover failed", "ballot", mb.LegacyID, "slot", slot, "file", srcPath, "err", err)
					continue
				}
				fileID, err := db.SaveFile(ctx, staged.File, staged.Keep)
				staged.Discard()
				if err != nil {
					return fmt.Errorf("save cover %s for %s/%s: %w", filename, mb.LegacyID, slot, err)
				}
				if err := db.PutBallotFile(ctx, ballotID, slot, fileID, "/media/"+staged.File.SourceName()); err != nil {
					return err
				}
				filesImported++
			}
		}
	}
	rows, err := db.ListSeasonBallots(ctx, se.ID, false)
	if err != nil {
		return err
	}
	ballotFiles, err := db.ListSeasonBallotFiles(ctx, se.ID)
	if err != nil {
		return err
	}
	matches, err := db.ListSeasonMatches(ctx, se.ID)
	if err != nil {
		return err
	}
	ballots := make([]kpopmaxxing.Ballot, 0, len(rows))
	for _, r := range rows {
		var st kpopmaxxing.BallotState
		if len(r.State) > 0 {
			_ = json.Unmarshal(r.State, &st)
		}
		var imgs map[string]string
		if files := ballotFiles[r.ID]; len(files) > 0 {
			imgs = make(map[string]string, len(files)*2)
			for _, f := range files {
				if f.SrcURL != "" {
					imgs[f.Slot] = f.SrcURL
					if !strings.HasSuffix(f.Slot, "-img") {
						imgs[f.Slot+"-img"] = f.SrcURL
					}
				}
			}
		}
		ballots = append(ballots, kpopmaxxing.Ballot{
			ID:       r.PublicID,
			State:    st,
			Images:   imgs,
			Excluded: r.Excluded,
		})
	}
	kpopSvc := kpop.NewService(kpop.NewStoreAdapter(db), nil, kpop.ServiceOptions{})
	var lookup kpopmaxxing.CatalogLookup
	if err := kpopSvc.Reload(ctx); err == nil {
		lookup = kpop.NewCatalogAdapterWithMatches(kpopSvc.Catalog(), matches)
	}
	var cur kpopmaxxing.CurationConfig
	if len(se.Curations) > 0 {
		_ = json.Unmarshal(se.Curations, &cur)
	}
	wrapped, err := kpopmaxxing.ComputeWrapped(schema, ballots, lookup, cur)
	if err != nil {
		return err
	}
	details := kpopmaxxing.BuildDetails(schema, wrapped)
	layout, err := kpopmaxxing.BuildLayout(kpopmaxxing.ResolveLocale(schema, "en"), kpopmaxxing.LayoutOptions{Strategy: schema.Layout.Strategy})
	if err != nil {
		return err
	}
	var slidesCfg kpopmaxxing.SlidesConfig
	if len(se.SlidesConfig) > 0 {
		_ = json.Unmarshal(se.SlidesConfig, &slidesCfg)
	}
	deck, err := kpopmaxxing.BuildDeck(schema, wrapped, slidesCfg, "en")
	if err != nil {
		return err
	}
	var musicCfg kpopmaxxing.MusicConfig
	if len(se.MusicConfig) > 0 {
		_ = json.Unmarshal(se.MusicConfig, &musicCfg)
	}
	deck.Music = musicCfg
	cues := kpopmaxxing.BuildCues(deck)
	snap, err := kpopmaxxing.BuildFrozenSnapshot(schema, layout, wrapped, details, deck, cues)
	if err != nil {
		return err
	}
	if se.Status == "draft" || se.Status == "open" {
		if err := db.SetSeasonStatus(ctx, se.ID, "closed", nil); err != nil {
			return err
		}
	}
	newRev, err := db.PublishSeason(ctx, store.KpopSeasonSnapshot{
		SeasonID: se.ID, RulesVersion: "2026-import",
		SchemaJSON: snap.Schema.Raw, LayoutJSON: snap.Layout.Raw,
		WrappedJSON: snap.Wrapped.Raw, DetailsJSON: snap.Details.Raw, CuesJSON: snap.Cues.Raw,
	})
	if err != nil {
		return err
	}
	slog.InfoContext(ctx, "kpop 2026 import complete", "total", len(converted), "imported", imported, "files_imported", filesImported, "persisted", len(ballots), "schema_rev", newRev)
	return nil
}
