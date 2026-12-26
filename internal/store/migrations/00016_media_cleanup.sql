-- +goose Up
ALTER TABLE files ADD COLUMN fingerprint bigint NOT NULL DEFAULT 0,
    ADD COLUMN clean_after timestamptz DEFAULT '-infinity';
ALTER TABLE files ALTER COLUMN clean_after DROP DEFAULT;
CREATE INDEX files_pending_cleanup ON files(clean_after,id) WHERE clean_after IS NOT NULL;
ALTER TABLE banned_files ADD COLUMN fingerprint bigint NOT NULL DEFAULT 0;
CREATE TABLE media_aliases (
    original text PRIMARY KEY,
    thumbnail text UNIQUE,
    file_id bigint NOT NULL REFERENCES files ON DELETE CASCADE
);
CREATE INDEX media_aliases_target ON media_aliases(file_id);

-- +goose Down
DROP TABLE media_aliases;
ALTER TABLE files DROP COLUMN fingerprint, DROP COLUMN clean_after;
ALTER TABLE banned_files DROP COLUMN fingerprint;
