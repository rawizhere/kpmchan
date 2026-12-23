-- +goose Up
CREATE EXTENSION IF NOT EXISTS pg_trgm;
CREATE INDEX posts_body_trgm ON posts USING gin (lower(body) gin_trgm_ops);
CREATE INDEX threads_subject_trgm ON threads USING gin (lower(subject) gin_trgm_ops);

-- +goose Down
DROP INDEX threads_subject_trgm;
DROP INDEX posts_body_trgm;
