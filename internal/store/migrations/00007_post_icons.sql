-- +goose Up
ALTER TABLE posts ADD COLUMN icon text NOT NULL DEFAULT '';

-- +goose Down
ALTER TABLE posts DROP COLUMN icon;
