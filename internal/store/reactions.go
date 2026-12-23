package store

import (
	"context"
	"errors"
	"slices"

	"github.com/jackc/pgx/v5"
	"github.com/rawizhere/kpmchan/internal/board"
)

func reactionCounts(ctx context.Context, q querier, ids []int64) ([]board.Reaction, error) {
	return list[board.Reaction](ctx, q, `SELECT post_id, emoji,
   sum(votes) AS total, coalesce(sum(votes) FILTER (WHERE message_id > 0), 0) AS telegram
   FROM post_reactions WHERE post_id = ANY($1)
   GROUP BY post_id, emoji ORDER BY post_id, total DESC, emoji`, ids)
}

// React serializes toggles on a post so a second click removes the previous choice.
func (s *Store) React(ctx context.Context, id int64, poster []byte, emoji string) error {
	if !s.Settings().Reactions {
		return board.ErrForbidden
	}
	if !board.CanReact(emoji) {
		return board.Invalid("Нет такой реакции.")
	}
	return s.tx(ctx, func(tx pgx.Tx) error {
		if err := mustAffect(tx.Exec(ctx, `SELECT p.id FROM posts p JOIN threads t ON t.id=p.thread_id
   WHERE p.id=$1 AND NOT t.locked AND t.archived_at IS NULL FOR UPDATE OF p`, id)); err != nil {
			return err
		}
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
			FROM posts p JOIN threads t ON t.id=p.thread_id JOIN telegram_bridges b ON b.board=t.board
			WHERE p.id=$1 AND b.to_chat <> 'none' AND (
				EXISTS (SELECT FROM telegram_messages m WHERE m.post_id=p.id AND m.chat_id=b.chat_id)
				OR EXISTS (SELECT FROM telegram_outbox o WHERE o.post_id=p.id AND o.chat_id=b.chat_id
					AND o.reaction IS NULL AND o.failed_at IS NULL)
			)`, id)
		return err
	})
}

// Telegram gives a complete replacement for one actor, or for the whole message in anonymous chats.
func (s *Store) ChatReactions(ctx context.Context, chatID, messageID int64, actor []byte, counts map[string]int) (int64, error) {
	var id int64
	if !s.Settings().Reactions || messageID <= 0 {
		return 0, nil
	}
	err := s.tx(ctx, func(tx pgx.Tx) error {
		var err error
		id, err = value[int64](ctx, tx, `SELECT p.id FROM telegram_messages m JOIN posts p ON p.id=m.post_id
   JOIN threads t ON t.id=p.thread_id JOIN telegram_bridges b ON b.board=t.board AND b.chat_id=m.chat_id
   WHERE m.chat_id=$1 AND m.message_id=$2 AND b.to_board FOR UPDATE OF p`, chatID, messageID)
		if errors.Is(err, board.ErrNotFound) {
			return nil
		}
		if err != nil {
			return err
		}
		if _, err = tx.Exec(ctx, `DELETE FROM post_reactions WHERE post_id=$1 AND message_id=$2
    AND (actor=$3 OR length($3::bytea)=0 OR length(actor)=0)`, id, messageID, actor); err != nil {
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
     VALUES($1,$2,$3,$4,$5)`, id, messageID, actor, emoji, n); err != nil {
				return err
			}
		}
		return nil
	})
	return id, err
}
