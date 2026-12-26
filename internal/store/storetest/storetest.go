// Package storetest gives tests a store with its own empty database.
package storetest

import (
	"context"
	"net/url"
	"os"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/rawizhere/kpmchan/internal/board"
	"github.com/rawizhere/kpmchan/internal/identity"
	"github.com/rawizhere/kpmchan/internal/store"
)

// Admin may do everything.
var Admin = &board.Staff{Name: "root", IsAdmin: true}

// Relaxed settings let a test post as often as it likes, up to one megabyte a file.
func Relaxed() board.Settings {
	s := board.DefaultSettings()
	s.ThreadInterval, s.ReplyInterval, s.Captcha, s.MaxFileMB = 0, 0, false, 1
	return s
}

// New needs TEST_DATABASE_URL. Without it the test is skipped, except in CI.
func New(tb testing.TB, settings board.Settings, tune ...func(*pgxpool.Config)) *store.Store {
	tb.Helper()
	s, _ := Open(tb, settings, tune...)
	return s
}

// Open also returns the url of the database.
func Open(tb testing.TB, settings board.Settings, tune ...func(*pgxpool.Config)) (*store.Store, string) {
	tb.Helper()
	base := os.Getenv("TEST_DATABASE_URL")
	if base == "" {
		if os.Getenv("CI") != "" {
			tb.Fatal("TEST_DATABASE_URL is not set")
		}
		tb.Skip("TEST_DATABASE_URL is not set")
	}
	ctx := context.Background()
	name := "t_" + strings.ToLower(identity.NewToken()[:20])
	exec(tb, base, `CREATE DATABASE `+name)
	tb.Cleanup(func() { exec(tb, base, `DROP DATABASE `+name+` WITH (FORCE)`) })
	u, err := url.Parse(base)
	if err != nil {
		tb.Fatal(err)
	}
	u.Path = "/" + name
	s, err := store.Open(ctx, u.String(), tune...)
	if err != nil {
		tb.Fatal(err)
	}
	tb.Cleanup(s.Close)
	if err := s.SaveSettings(ctx, Admin, settings); err != nil {
		tb.Fatal(err)
	}
	return s, u.String()
}

func exec(tb testing.TB, dsn, sql string) {
	tb.Helper()
	ctx := context.Background()
	conn, err := pgx.Connect(ctx, dsn)
	if err != nil {
		tb.Fatal(err)
	}
	defer func() { _ = conn.Close(ctx) }()
	if _, err := conn.Exec(ctx, sql); err != nil {
		tb.Fatal(err)
	}
}

// Board creates a board with the usual settings.
func Board(tb testing.TB, s *store.Store, slug string, change func(*board.Board)) board.Board {
	tb.Helper()
	b := board.Board{Slug: slug, Title: slug, Category: "Test", Accent: "rose", BumpLimit: 500, ThreadLimit: 100, MaxFiles: 5}
	if change != nil {
		change(&b)
	}
	if err := s.CreateBoard(context.Background(), Admin, b); err != nil {
		tb.Fatal(err)
	}
	return b
}
