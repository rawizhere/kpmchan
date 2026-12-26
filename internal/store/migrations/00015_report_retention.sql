-- +goose Up
ALTER TABLE reports DROP CONSTRAINT reports_pkey, ALTER COLUMN actor DROP NOT NULL;
CREATE UNIQUE INDEX reports_author ON reports (post_id, actor);
CREATE INDEX reports_expiry ON reports (created_at) WHERE actor IS NOT NULL;

-- +goose Down
-- Expired reports need distinct placeholders because the old key forbids nulls.
UPDATE reports SET actor = uuid_send(gen_random_uuid()) WHERE actor IS NULL;
DROP INDEX reports_expiry;
DROP INDEX reports_author;
ALTER TABLE reports ADD PRIMARY KEY (post_id, actor);
