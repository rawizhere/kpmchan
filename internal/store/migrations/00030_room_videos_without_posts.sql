-- +goose Up
-- A playing video of an open room stays: it ends by the clock, which starts the next one.
UPDATE room_videos v SET state = 'removed'
WHERE v.requires_post AND v.post_id IS NULL AND (v.state IN ('queued', 'played')
    OR v.state = 'playing' AND EXISTS (SELECT FROM threads t WHERE t.id = v.room_id AND t.archived_at IS NOT NULL));
-- The columns stay so that the previous image can run on this schema after a rollback.
UPDATE room_videos SET requires_post = false WHERE requires_post;
ALTER TABLE room_videos ALTER COLUMN requires_post SET DEFAULT false;

-- +goose Down
ALTER TABLE room_videos ALTER COLUMN requires_post SET DEFAULT true;
