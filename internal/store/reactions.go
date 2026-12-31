package store

import (
	"context"
	"errors"
	"slices"

	"github.com/jackc/pgx/v5"
	"github.com/rawizhere/pabochan/internal/board"
)

func reactionCounts(ctx context.Context, q querier, ids []int64) ([]board.Reaction, error) {
	return list[board.Reaction](ctx, q, `SELECT post_id, emoji,
   sum(votes) AS total, coalesce(sum(votes) FILTER (WHERE message_id > 0), 0) AS telegram
   FROM post_reactions WHERE post_id = ANY($1)
   GROUP BY post_id, emoji ORDER BY post_id, total DESC, emoji`, ids)
}

func (s *Store) Reactions(ctx context.Context, id int64) ([]board.Reaction, error) {
	return reactionCounts(ctx, s.pool, []int64{id})
}

func (s *Store) withLockedOpenPost(ctx context.Context, id int64, vote func(pgx.Tx) error) error {
	var threadID int64
	return s.publishTx(ctx, func(tx pgx.Tx) error {
		var err error
		threadID, err = value[int64](ctx, tx, `SELECT p.thread_id FROM posts p JOIN threads t ON t.id=p.thread_id
   WHERE p.id=$1 AND NOT t.locked AND t.archived_at IS NULL FOR UPDATE OF p`, id)
		if err != nil {
			return err
		}
		return vote(tx)
	}, func() pageChange { return pageChange{threadIDs: []int64{threadID}} })
}

// React adds a reaction or removes it on the second click.
func (s *Store) React(ctx context.Context, id int64, poster []byte, emoji string) error {
	if !s.Settings().Reactions {
		return board.ErrForbidden
	}
	if !board.CanReact(emoji) {
		return board.Invalid("This reaction does not exist.")
	}
	return s.withLockedOpenPost(ctx, id, func(tx pgx.Tx) error {
		old, err := column[string](ctx, tx, `DELETE FROM post_reactions WHERE post_id=$1 AND message_id=0 AND actor=$2 RETURNING emoji`, id, poster)
		if err != nil {
			return err
		}
		if !slices.Contains(old, emoji) {
			if _, err = tx.Exec(ctx, `INSERT INTO post_reactions(post_id,actor,emoji) VALUES($1,$2,$3)`, id, poster, emoji); err != nil {
				return err
			}
		}

		if !s.Settings().ChatReactions {
			return nil
		}
		// Replace pending votes with a fresh delivery ID so an in-flight acknowledgement cannot erase a later vote.
		if _, err = tx.Exec(ctx, `DELETE FROM telegram_outbox WHERE post_id=$1 AND reaction IS NOT NULL`, id); err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `INSERT INTO telegram_outbox(board,chat_id,topic_id,post_id,reaction)
			SELECT b.board,b.chat_id,b.topic_id,p.id,coalesce((
				SELECT emoji FROM post_reactions WHERE post_id=$1 AND message_id=0 AND emoji <> '💀'
				GROUP BY emoji ORDER BY count(*) DESC, emoji COLLATE "C" LIMIT 1
			),'')
			FROM posts p JOIN threads t ON t.id=p.thread_id JOIN telegram_routes b ON b.thread_id=t.id
			WHERE p.id=$1 AND b.to_chat <> 'none' AND (
				EXISTS (SELECT FROM telegram_messages m WHERE m.post_id=p.id AND m.chat_id=b.chat_id AND m.topic_id=b.topic_id)
				OR EXISTS (SELECT FROM telegram_outbox o WHERE o.post_id=p.id AND o.chat_id=b.chat_id
					AND o.topic_id=b.topic_id AND o.reaction IS NULL AND o.failed_at IS NULL)
			)`, id)
		return err
	})
}

// Telegram gives a complete replacement for one actor, or for the whole message in anonymous chats.
func (s *Store) ChatReactions(ctx context.Context, chatID, messageID int64, actor []byte, counts map[string]int) (board.Link, error) {
	var post board.Link
	if !s.Settings().Reactions || messageID <= 0 {
		return post, nil
	}
	err := s.publishTx(ctx, func(tx pgx.Tx) error {
		var err error
		post, err = one[board.Link](ctx, tx, `SELECT p.id AS post_id, p.thread_id, t.board FROM telegram_messages m JOIN posts p ON p.id=m.post_id
   JOIN threads t ON t.id=p.thread_id JOIN telegram_routes b ON b.thread_id=t.id AND b.chat_id=m.chat_id AND b.topic_id=m.topic_id
   WHERE m.chat_id=$1 AND m.message_id=$2 AND b.to_board
   AND ($3 OR t.board <> '`+board.RoomsSlug+`') FOR UPDATE OF p`, chatID, messageID, s.Settings().Rooms)
		if errors.Is(err, board.ErrNotFound) {
			return nil
		}
		if err != nil {
			return err
		}
		if _, err = tx.Exec(ctx, `DELETE FROM post_reactions WHERE post_id=$1 AND message_id=$2
    AND (actor=$3 OR length($3::bytea)=0 OR length(actor)=0)`, post.PostID, messageID, actor); err != nil {
			return err
		}
		var bot string
		if len(actor) == 0 {
			bot, err = value[string](ctx, tx, `SELECT bot_reaction FROM telegram_messages WHERE chat_id=$1 AND message_id=$2`, chatID, messageID)
			if err != nil {
				return err
			}
		}
		for emoji, n := range counts {
			if emoji == bot {
				n--
			}
			if n <= 0 || emoji == "" {
				continue
			}
			if _, err = tx.Exec(ctx, `INSERT INTO post_reactions(post_id,message_id,actor,emoji,votes)
     VALUES($1,$2,$3,$4,$5)`, post.PostID, messageID, actor, emoji, n); err != nil {
				return err
			}
		}
		return nil
	}, func() pageChange { return pageChange{threadIDs: []int64{post.ThreadID}} })
	return post, err
}
