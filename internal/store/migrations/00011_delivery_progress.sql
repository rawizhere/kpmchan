-- +goose Up
ALTER TABLE telegram_outbox ADD COLUMN sent_keys text[] NOT NULL DEFAULT '{}';

-- +goose Down
ALTER TABLE telegram_outbox DROP COLUMN sent_keys;
