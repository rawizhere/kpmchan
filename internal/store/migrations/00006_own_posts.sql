-- +goose Up
CREATE INDEX posts_by_browser ON posts (poster, id) WHERE poster IS NOT NULL;

-- +goose Down
DROP INDEX posts_by_browser;
