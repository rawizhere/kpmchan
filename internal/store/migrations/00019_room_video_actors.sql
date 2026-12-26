-- +goose Up
ALTER TABLE room_videos
    ADD COLUMN position bigint,
    ADD COLUMN actor bytea,
    ADD COLUMN poster bytea,
    ADD COLUMN requires_post boolean NOT NULL DEFAULT true;

UPDATE room_videos SET position = id;
ALTER TABLE room_videos ALTER COLUMN position SET NOT NULL;

UPDATE room_videos v SET actor = p.actor, poster = p.poster
FROM posts p WHERE p.id = v.post_id;

-- +goose Down
ALTER TABLE room_videos DROP COLUMN position, DROP COLUMN requires_post, DROP COLUMN poster, DROP COLUMN actor;
