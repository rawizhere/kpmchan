-- +goose Up
ALTER TABLE room_videos DROP COLUMN post_id, DROP COLUMN requires_post;

-- +goose Down
ALTER TABLE room_videos
    ADD COLUMN post_id bigint REFERENCES posts ON DELETE SET NULL,
    ADD COLUMN requires_post boolean NOT NULL DEFAULT false;
CREATE INDEX room_videos_post ON room_videos (post_id);
