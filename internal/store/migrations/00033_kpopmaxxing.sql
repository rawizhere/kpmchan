-- +goose Up
CREATE TABLE kpop_seasons (
    id bigserial PRIMARY KEY,
    slug text NOT NULL UNIQUE,
    title jsonb NOT NULL CHECK (jsonb_typeof(title) = 'object'),
    status text NOT NULL DEFAULT 'draft' CHECK (status IN ('draft','open','closed','published','archived')),
    opens_at timestamptz,
    deadline_at timestamptz,
    timezone text NOT NULL DEFAULT 'UTC',
    min_fill int NOT NULL DEFAULT 85,
    avatar_open_until_publish bool NOT NULL DEFAULT true,
    schema jsonb NOT NULL DEFAULT '{}'::jsonb,
    layout_config jsonb NOT NULL DEFAULT '{}'::jsonb,
    slides_config jsonb NOT NULL DEFAULT '{}'::jsonb,
    music_config jsonb NOT NULL DEFAULT '{}'::jsonb,
    curations jsonb NOT NULL DEFAULT '{}'::jsonb,
    playlist_id text NOT NULL DEFAULT '',
    playlist_url text NOT NULL DEFAULT '',
    schema_rev int NOT NULL DEFAULT 1,
    published_at timestamptz,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now()
);

-- No GIN index on state because ballots are queried by season and updated with CAS.
CREATE TABLE kpop_ballots (
    id bigserial PRIMARY KEY,
    season_id bigint NOT NULL REFERENCES kpop_seasons(id) ON DELETE CASCADE,
    public_id text NOT NULL UNIQUE,
    edit_secret_hash bytea NOT NULL,
    legacy_id text UNIQUE,
    author_nick text NOT NULL DEFAULT '',
    version int NOT NULL DEFAULT 1,
    state jsonb NOT NULL DEFAULT '{}'::jsonb,
    state_hash bytea NOT NULL DEFAULT ''::bytea,
    excluded bool NOT NULL DEFAULT false,
    deleted_at timestamptz,
    poster_file_id bigint REFERENCES files(id) ON DELETE SET NULL,
    poster_version int NOT NULL DEFAULT 0,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX kpop_ballots_season_live ON kpop_ballots (season_id, deleted_at, excluded);

CREATE TABLE kpop_ballot_files (
    ballot_id bigint NOT NULL REFERENCES kpop_ballots(id) ON DELETE CASCADE,
    slot text NOT NULL,
    file_id bigint NOT NULL REFERENCES files(id),
    src_url text NOT NULL DEFAULT '',
    PRIMARY KEY (ballot_id, slot)
);

CREATE TABLE kpop_season_matches (
    season_id bigint NOT NULL REFERENCES kpop_seasons(id) ON DELETE CASCADE,
    kind text NOT NULL CHECK (kind IN ('song','album')),
    key text NOT NULL,
    uri text NOT NULL DEFAULT '',
    tracks jsonb NOT NULL DEFAULT '[]'::jsonb,
    how text NOT NULL DEFAULT 'name' CHECK (how IN ('picked','cover','name','manual')),
    updated_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (season_id, kind, key)
);

CREATE TABLE kpop_season_snapshots (
    season_id bigint PRIMARY KEY REFERENCES kpop_seasons(id) ON DELETE CASCADE,
    rules_version text NOT NULL,
    schema_json jsonb NOT NULL,
    layout_json jsonb NOT NULL,
    wrapped_json jsonb NOT NULL,
    details_json jsonb NOT NULL,
    cues_json jsonb NOT NULL,
    frozen_at timestamptz NOT NULL DEFAULT now()
);

-- +goose Down
DROP TABLE kpop_season_snapshots, kpop_season_matches, kpop_ballot_files, kpop_ballots, kpop_seasons;
