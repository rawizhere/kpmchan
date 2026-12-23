package main

import (
	"context"
	"errors"

	"github.com/rawizhere/kpmchan/internal/board"
	"github.com/rawizhere/kpmchan/internal/store"
)

var starterBoards = []board.Board{
	{Slug: "mu", Title: "Music", Description: "Music discussion.", Category: "General", Accent: "violet"},
}

// createStarterBoards refuses to touch a site that already has boards.
func createStarterBoards(ctx context.Context, db *store.Store) error {
	if len(db.Boards()) > 0 {
		return errors.New("the site already has boards")
	}
	for i, b := range starterBoards {
		b.Position, b.BumpLimit, b.ThreadLimit, b.MaxFiles = i, 500, 100, 5
		if err := db.CreateBoard(ctx, &board.Staff{Name: "console"}, b); err != nil {
			return err
		}
	}
	return nil
}
