-- +goose Up
CREATE TABLE rooms (
    id          bigint PRIMARY KEY REFERENCES threads ON DELETE CASCADE,
    host_poster bytea,
    host_only   boolean NOT NULL DEFAULT false,
    max_seconds integer NOT NULL CHECK (max_seconds > 0),
    paused_at   timestamptz,
    idle        boolean NOT NULL DEFAULT false,
    active_at   timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE room_videos (
    id         bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    room_id    bigint REFERENCES rooms ON DELETE SET NULL,
    post_id    bigint REFERENCES posts ON DELETE SET NULL,
    video      text NOT NULL,
    title      text NOT NULL,
    seconds    integer NOT NULL CHECK (seconds > 0),
    author     text NOT NULL DEFAULT '',
    tripcode   text NOT NULL DEFAULT '',
    state      text NOT NULL DEFAULT 'queued' CHECK (state IN ('queued', 'playing', 'played', 'skipped', 'removed')),
    ups        integer NOT NULL DEFAULT 0,
    created_at timestamptz NOT NULL DEFAULT now(),
    plays_from timestamptz
);
CREATE UNIQUE INDEX room_videos_playing ON room_videos (room_id) WHERE state = 'playing';
CREATE INDEX room_videos_room ON room_videos (room_id, state);
CREATE INDEX room_videos_post ON room_videos (post_id);

CREATE TABLE room_votes (
    video_id   bigint NOT NULL REFERENCES room_videos ON DELETE CASCADE,
    kind       text NOT NULL CHECK (kind IN ('up', 'skip')),
    actor      bytea NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (video_id, kind, actor)
);

ALTER TABLE telegram_bridges ADD CONSTRAINT telegram_bridges_no_rooms CHECK (board <> 'rooms');

-- +goose Down
ALTER TABLE telegram_bridges DROP CONSTRAINT telegram_bridges_no_rooms;
DROP TABLE room_votes;
DROP TABLE room_videos;
DROP TABLE rooms;
