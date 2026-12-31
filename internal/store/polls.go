package store

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"

	"github.com/rawizhere/pabochan/internal/board"
)

func insertPoll(ctx context.Context, tx pgx.Tx, postID int64, p board.NewPoll) error {
	pollID, err := value[int64](ctx, tx, `INSERT INTO polls (post_id, question) VALUES ($1, $2) RETURNING id`, postID, p.Question)
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `INSERT INTO poll_options (poll_id, position, label)
		SELECT $1, ord - 1, label
		FROM unnest($2::text[]) WITH ORDINALITY AS o(label, ord)`, pollID, p.Options)
	return err
}

func (s *Store) loadPolls(ctx context.Context, q querier, ids []int64) (map[int64]*board.Poll, error) {
	rows, err := list[struct {
		PollID   int64
		PostID   int64
		Question string
		board.PollOption
	}](ctx, q, `SELECT p.id AS poll_id, p.post_id, `+s.visibleText("p.question")+` AS question,
		o.id, o.position, `+s.visibleText("o.label")+` AS label, count(v.actor) AS votes
		FROM polls p JOIN poll_options o ON o.poll_id = p.id
		LEFT JOIN poll_votes v ON v.option_id = o.id
		WHERE p.post_id = ANY($1)
		GROUP BY p.id, o.id ORDER BY p.id, o.position`, ids)
	if err != nil || len(rows) == 0 {
		return nil, err
	}
	byPost := make(map[int64]*board.Poll)
	for _, row := range rows {
		poll := byPost[row.PostID]
		if poll == nil {
			poll = &board.Poll{ID: row.PollID, PostID: row.PostID, Question: row.Question}
			byPost[row.PostID] = poll
		}
		poll.Options = append(poll.Options, row.PollOption)
		poll.Total += row.Votes
	}
	return byPost, nil
}

func (s *Store) Poll(ctx context.Context, postID int64) (*board.Poll, error) {
	polls, err := s.loadPolls(ctx, s.pool, []int64{postID})
	return polls[postID], err
}

func (s *Store) VotePoll(ctx context.Context, postID, optionID int64, actor []byte) error {
	if !s.Settings().Polls {
		return board.ErrForbidden
	}
	return s.withLockedOpenPost(ctx, postID, func(tx pgx.Tx) error {
		pollID, err := value[int64](ctx, tx, `SELECT pl.id FROM polls pl JOIN poll_options o ON o.poll_id = pl.id
			WHERE pl.post_id = $1 AND o.id = $2`, postID, optionID)
		if errors.Is(err, board.ErrNotFound) {
			return board.Invalid("This poll option does not exist.")
		}
		if err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `INSERT INTO poll_votes (poll_id, option_id, actor) VALUES ($1, $2, $3)
			ON CONFLICT (poll_id, actor) DO UPDATE SET option_id = excluded.option_id, created_at = now()`,
			pollID, optionID, actor)
		return err
	})
}
