-- +goose Up
ALTER TABLE boards ALTER COLUMN max_files SET DEFAULT 10;
UPDATE boards SET max_files = 10 WHERE max_files = 5;

-- +goose Down
ALTER TABLE boards ALTER COLUMN max_files SET DEFAULT 5;
