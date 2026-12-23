// Command chan serves the imageboard and runs setup subcommands (boards, admin, password).
package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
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

	"github.com/rawizhere/kpmchan/internal/board"
	"github.com/rawizhere/kpmchan/internal/captcha"
	"github.com/rawizhere/kpmchan/internal/config"
	"github.com/rawizhere/kpmchan/internal/identity"
	"github.com/rawizhere/kpmchan/internal/live"
	"github.com/rawizhere/kpmchan/internal/media"
	"github.com/rawizhere/kpmchan/internal/posting"
	"github.com/rawizhere/kpmchan/internal/store"
	"github.com/rawizhere/kpmchan/internal/telegram"
	"github.com/rawizhere/kpmchan/internal/web"
	"github.com/rawizhere/kpmchan/internal/web/view"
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
	case len(args) == 1 && args[0] == "boards":
		return createStarterBoards(ctx, db)
	case len(args) == 2 && args[0] == "admin":
		return withPassword(func(password string) error {
			return db.CreateAccount(ctx, nil, args[1], password, true)
		})
	case len(args) == 2 && args[0] == "password":
		return withPassword(func(password string) error { return db.SetPassword(ctx, args[1], password) })
	case (len(args) == 4 || len(args) == 5) && args[0] == "chat-thread":
		var imagePath string
		if len(args) == 5 {
			imagePath = args[4]
		}
		return updateChatThreadCLI(ctx, cfg, db, args[1], args[2], args[3], imagePath)
	}
	return errors.New("usage: chan [boards | admin NAME | password NAME | chat-thread BOARD SUBJECT BODY [IMAGE]]")
}

func updateChatThreadCLI(ctx context.Context, cfg config.Config, db *store.Store, slug, subject, body, imagePath string) error {
	library, err := media.Open(cfg.DataDir)
	if err != nil {
		return err
	}
	bridge, err := db.Bridge(ctx, slug)
	if err != nil {
		return err
	}
	if bridge.ThreadID == nil {
		return errors.New("board has no linked chat thread")
	}
	var upload *posting.Upload
	if imagePath != "" {
		upload = &posting.Upload{
			Name: filepath.Base(imagePath),
			Open: func() (io.ReadCloser, error) { return os.Open(imagePath) },
		}
	}
	svc := posting.New(db, library, live.NewHub(view.RenderPost(cfg.Location)))
	return svc.UpdateThreadOP(ctx, &board.Staff{Name: "cli", IsAdmin: true}, slug, *bridge.ThreadID, subject, body, upload, false)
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
	hub := live.NewHub(view.RenderPost(cfg.Location))
	posts := posting.New(db, library, hub)

	var background sync.WaitGroup
	defer background.Wait()
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()

	botName := func() string { return "" }
	var syncStickers func(context.Context, string) (int, error)
	if cfg.TelegramToken != "" {
		bot := telegram.New(telegram.Deps{
			API: cfg.TelegramAPI, Token: cfg.TelegramToken,
			Store: db, Posting: posts, Library: library,
			Hasher: identity.NewHasher(cfg.Secret), SiteURL: cfg.Origin(),
		})
		botName = bot.Name
		syncStickers = bot.SyncStickers
		background.Go(func() { bot.Run(ctx) })
	}
	background.Go(func() { upkeep(ctx, db, library) })

	handler, err := web.New(ctx, web.Deps{
		Config: cfg, Store: db, Library: library, Posting: posts, Hub: hub, Captcha: captcha.New(), BotName: botName, SyncStickers: syncStickers,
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
		if err := errors.Join(db.Expire(ctx), db.DropUnusedFiles(ctx, library.Remove)); err != nil && ctx.Err() == nil {
			slog.ErrorContext(ctx, "upkeep", "err", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(upkeepInterval):
		}
	}
}
