-- +goose Up
ALTER TABLE posts ADD COLUMN tripcode text NOT NULL DEFAULT '';

-- Set with /nick. actor is the same keyed hash of the Telegram user as in posts.
CREATE TABLE telegram_nicks (
    actor    bytea PRIMARY KEY,
    name     text NOT NULL,
    tripcode text NOT NULL
);

-- +goose Down
DROP TABLE telegram_nicks;
ALTER TABLE posts DROP COLUMN tripcode;
