-- +goose Up
ALTER TABLE telegram_nicks ADD COLUMN icon text NOT NULL DEFAULT '';

-- +goose Down
ALTER TABLE telegram_nicks DROP COLUMN icon;
