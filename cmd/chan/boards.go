package main

import (
	"context"
	"errors"

	"github.com/rawizhere/kpmchan/internal/board"
	"github.com/rawizhere/kpmchan/internal/store"
)

const (
	kpop    = "Кейпоп"
	general = "Общее"
)

var starterBoards = []board.Board{
	{Slug: "kpop", Title: "Кейпоп", Description: "Камбеки, чарты, новости и всё, что не влезло в соседние доски.", Category: kpop, Accent: "rose"},
	{Slug: "gg", Title: "Женские группы", Category: kpop, Accent: "coral"},
	{Slug: "bg", Title: "Мужские группы", Category: kpop, Accent: "sky"},
	{Slug: "solo", Title: "Соло, хип-хоп и инди", Category: kpop, Accent: "violet"},
	{Slug: "pics", Title: "Фото и фанкамы", Category: kpop, Accent: "amber"},
	{Slug: "kr", Title: "Корея", Description: "Язык, еда, дорамы, поездки.", Category: kpop, Accent: "mint"},
	{Slug: "b", Title: "Беседка", Description: "Разговоры обо всём.", Category: general, Accent: "lime"},
	{Slug: "mu", Title: "Другая музыка", Category: general, Accent: "violet"},
	{Slug: "tv", Title: "Кино, сериалы и аниме", Category: general, Accent: "amber"},
	{Slug: "vg", Title: "Игры", Category: general, Accent: "sky"},
	{Slug: "meta", Title: "О сайте", Description: "Вопросы, ошибки и предложения.", Category: general, Accent: "silver"},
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
