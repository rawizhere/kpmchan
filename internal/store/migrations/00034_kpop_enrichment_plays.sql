-- +goose Up
ALTER TABLE release_artists
    ADD COLUMN debut_date text NOT NULL DEFAULT '',
    ADD COLUMN disbanded_date text NOT NULL DEFAULT '',
    ADD COLUMN fandom text NOT NULL DEFAULT '',
    ADD COLUMN spotify_id text NOT NULL DEFAULT '',
    ADD COLUMN youtube_channel_id text NOT NULL DEFAULT '';

ALTER TABLE kpop_idols ADD COLUMN profile jsonb NOT NULL DEFAULT '{}';

CREATE TABLE kpop_artist_plays (
    artist_id bigint NOT NULL REFERENCES release_artists(id) ON DELETE CASCADE,
    source text NOT NULL,
    monthly_plays bigint NOT NULL DEFAULT 0,
    total_plays bigint NOT NULL DEFAULT 0,
    daily_plays bigint NOT NULL DEFAULT 0,
    checked_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (artist_id, source)
);

-- +goose Down
DROP TABLE kpop_artist_plays;
ALTER TABLE kpop_idols DROP COLUMN profile;

ALTER TABLE release_artists
    DROP COLUMN youtube_channel_id,
    DROP COLUMN spotify_id,
    DROP COLUMN fandom,
    DROP COLUMN disbanded_date,
    DROP COLUMN debut_date;
