-- +goose Up
-- The chat talks to one chosen thread instead of the newest one with a mark in its subject.
ALTER TABLE telegram_bridges
    DROP COLUMN thread_tag,
    DROP CONSTRAINT telegram_bridges_to_chat_check,
    ADD CONSTRAINT telegram_bridges_to_chat_check CHECK (to_chat IN ('common', 'replies', 'all', 'none')),
    ADD COLUMN thread_id bigint REFERENCES threads ON DELETE SET NULL;

-- +goose Down
UPDATE telegram_bridges SET to_chat = 'common' WHERE to_chat = 'replies';
ALTER TABLE telegram_bridges
    DROP COLUMN thread_id,
    DROP CONSTRAINT telegram_bridges_to_chat_check,
    ADD CONSTRAINT telegram_bridges_to_chat_check CHECK (to_chat IN ('common', 'all', 'none')),
    ADD COLUMN thread_tag text NOT NULL DEFAULT 'ОБЩИЙ' CHECK (thread_tag <> '');
