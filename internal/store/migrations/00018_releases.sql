-- +goose Up
CREATE TABLE release_posts (
    id bigint PRIMARY KEY,
    modified timestamptz NOT NULL,
    source_url text NOT NULL,
    artist_ids bigint[] NOT NULL,
    cover_url text NOT NULL DEFAULT '',
    cover_from text NOT NULL DEFAULT '',
    cover text NOT NULL DEFAULT ''
);
CREATE TABLE releases (
    post_id bigint NOT NULL REFERENCES release_posts ON DELETE CASCADE,
    position int NOT NULL,
    day date NOT NULL,
    at timestamptz,
    artist text NOT NULL,
    kind text NOT NULL,
    title text NOT NULL,
    track text NOT NULL,
    youtube text NOT NULL,
    spotify text NOT NULL,
    PRIMARY KEY (post_id, position)
);
CREATE INDEX releases_day ON releases(day);
CREATE TABLE release_artists (
    id bigint PRIMARY KEY,
    name text NOT NULL,
    enabled boolean NOT NULL
);
CREATE TABLE release_checks (
    single boolean PRIMARY KEY DEFAULT true CHECK (single),
    started_at timestamptz,
    finished_at timestamptz,
    error text NOT NULL DEFAULT ''
);
INSERT INTO release_checks DEFAULT VALUES;

-- +goose Down
DROP TABLE release_checks, release_artists, releases, release_posts;
