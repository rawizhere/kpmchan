-- +goose Up
-- NULL denotes a regular delivery. An empty string clears the bot's reaction.
ALTER TABLE telegram_outbox ADD COLUMN reaction text;
ALTER TABLE telegram_messages ADD COLUMN bot_reaction text NOT NULL DEFAULT '';

-- +goose Down
DELETE FROM telegram_outbox WHERE reaction IS NOT NULL;
ALTER TABLE telegram_outbox DROP COLUMN reaction;
ALTER TABLE telegram_messages DROP COLUMN bot_reaction;
