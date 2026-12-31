package store_test

import (
	"errors"
	"testing"

	"github.com/rawizhere/pabochan/internal/board"
	"github.com/rawizhere/pabochan/internal/store"
	"github.com/rawizhere/pabochan/internal/store/storetest"
)

func TestPollsAndVoteDedup(t *testing.T) {
	settings := storetest.Relaxed()
	settings.Polls = true
	s := storetest.New(t, settings)
	storetest.Board(t, s, "kpop", nil)
	ctx := t.Context()

	id, err := s.CreatePost(ctx, store.NewPost{
		Board:   "kpop",
		Subject: "Опрос",
		Body:    "Голосуем",
		Poll:    &board.NewPoll{Question: "Лучший клип?", Options: []string{"Первый", "Второй"}},
		Actor:   []byte("actor-op"),
		Poster:  []byte("poster-op"),
	})
	if err != nil {
		t.Fatalf("CreatePost: %v", err)
	}

	post, err := s.Post(ctx, id)
	if err != nil {
		t.Fatalf("Post: %v", err)
	}
	if post.Poll == nil || post.Poll.Question != "Лучший клип?" || len(post.Poll.Options) != 2 {
		t.Fatalf("unexpected poll: %#v", post.Poll)
	}
	opt1, opt2 := post.Poll.Options[0].ID, post.Poll.Options[1].ID

	before := s.Changes()
	// Same actor voting twice for the same option counts once.
	if err := s.VotePoll(ctx, id, opt1, []byte("actor-1")); err != nil {
		t.Fatalf("first vote: %v", err)
	}
	if s.Changes() == before {
		t.Fatal("VotePoll must bump Store.Changes for cache invalidation")
	}
	if got := s.PageChanges(before, s.Changes()); got.AllPages || !got.Threads[id] {
		t.Fatalf("a vote must refresh only its thread: %+v", got)
	}
	if err := s.VotePoll(ctx, id, opt1, []byte("actor-1")); err != nil {
		t.Fatalf("duplicate vote: %v", err)
	}
	// Second actor votes for option 2.
	if err := s.VotePoll(ctx, id, opt2, []byte("actor-2")); err != nil {
		t.Fatalf("second actor vote: %v", err)
	}
	post, err = s.Post(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	if post.Poll.Total != 2 || post.Poll.Options[0].Votes != 1 || post.Poll.Options[1].Votes != 1 {
		t.Fatalf("counts after dedup: %#v", post.Poll)
	}

	// First actor switches vote to option 2: total stays 2.
	if err := s.VotePoll(ctx, id, opt2, []byte("actor-1")); err != nil {
		t.Fatalf("switch vote: %v", err)
	}
	post, err = s.Post(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	if post.Poll.Total != 2 || post.Poll.Options[0].Votes != 0 || post.Poll.Options[1].Votes != 2 {
		t.Fatalf("counts after switch: %#v", post.Poll)
	}

	// Invalid option id returns board.Invalid.
	if err := s.VotePoll(ctx, id, 999999, []byte("actor-3")); err == nil {
		t.Fatal("expected error for unknown option")
	} else if _, ok := errors.AsType[board.Invalid](err); !ok {
		t.Fatalf("got %v, want board.Invalid", err)
	}

	// Disabling polls hides them and blocks voting.
	settings.Polls = false
	if err := s.SaveSettings(ctx, storetest.Admin, settings); err != nil {
		t.Fatal(err)
	}
	if err := s.VotePoll(ctx, id, opt1, []byte("actor-3")); !errors.Is(err, board.ErrForbidden) {
		t.Fatalf("vote while disabled: got %v, want ErrForbidden", err)
	}
	post, err = s.Post(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	if post.Poll != nil {
		t.Fatalf("poll should be hidden when disabled, got %#v", post.Poll)
	}
}
