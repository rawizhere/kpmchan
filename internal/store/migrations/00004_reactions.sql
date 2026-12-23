-- +goose Up
CREATE TABLE post_reactions (
    post_id bigint NOT NULL REFERENCES posts ON DELETE CASCADE,
    message_id bigint NOT NULL DEFAULT 0,
    actor bytea NOT NULL,
    emoji text NOT NULL,
    votes integer NOT NULL DEFAULT 1 CHECK (votes > 0),
    PRIMARY KEY (post_id, message_id, actor, emoji)
);
-- A browser can choose one emoji. Telegram users may have several.
CREATE UNIQUE INDEX one_web_reaction ON post_reactions(post_id, actor) WHERE message_id = 0;

-- +goose Down
DROP TABLE post_reactions;
