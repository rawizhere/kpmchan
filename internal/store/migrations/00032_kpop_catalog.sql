-- +goose Up
ALTER TABLE release_artists
    ADD COLUMN source_id bigint UNIQUE,
    ADD COLUMN slug text UNIQUE,
    ADD COLUMN name_ko text NOT NULL DEFAULT '',
    ADD COLUMN kind text NOT NULL DEFAULT 'group',
    ADD COLUMN parent_artist_id bigint REFERENCES release_artists(id) ON DELETE SET NULL,
    ADD COLUMN debut_year int,
    ADD COLUMN generation int,
    ADD COLUMN company_raw text NOT NULL DEFAULT '',
    ADD COLUMN aliases text[] NOT NULL DEFAULT '{}',
    ADD COLUMN agency_ids bigint[] NOT NULL DEFAULT '{}',
    ADD COLUMN photo_file_id bigint REFERENCES files(id) ON DELETE SET NULL,
    ADD COLUMN mbid text NOT NULL DEFAULT '',
    ADD COLUMN wikidata_id text NOT NULL DEFAULT '',
    ADD COLUMN spotify_pop int,
    ADD COLUMN spotify_pop_at timestamptz,
    ADD COLUMN enriched_at timestamptz,
    ADD COLUMN source text NOT NULL DEFAULT 'releases',
    ADD COLUMN manual_override bool NOT NULL DEFAULT false;

-- Surrogate key lets MV-only rows omit post_id while keeping non-null pairs unique.
ALTER TABLE releases
    ADD COLUMN id bigserial,
    DROP CONSTRAINT releases_pkey,
    ADD PRIMARY KEY (id),
    ADD CONSTRAINT releases_post_id_position_key UNIQUE (post_id, position),
    ALTER COLUMN post_id DROP NOT NULL,
    ADD COLUMN artist_id bigint REFERENCES release_artists(id) ON DELETE SET NULL,
    ADD COLUMN mv_cover_file_id bigint REFERENCES files(id) ON DELETE SET NULL,
    ADD COLUMN mv_aliases text[] NOT NULL DEFAULT '{}',
    ADD COLUMN in_playlist bool NOT NULL DEFAULT false;

CREATE TABLE sync_runs (
    job text PRIMARY KEY,
    started_at timestamptz,
    finished_at timestamptz,
    error text NOT NULL DEFAULT '',
    summary jsonb NOT NULL DEFAULT '{}'::jsonb
);
INSERT INTO sync_runs (job, started_at, finished_at, error)
SELECT 'releases', started_at, finished_at, error FROM release_checks;
INSERT INTO sync_runs (job) VALUES ('releases') ON CONFLICT (job) DO NOTHING;
DROP TABLE release_checks;

CREATE TABLE kpop_agencies (
    id bigserial PRIMARY KEY,
    slug text NOT NULL UNIQUE,
    name text NOT NULL,
    holding_id bigint REFERENCES kpop_agencies(id) ON DELETE SET NULL,
    logo_file_id bigint REFERENCES files(id) ON DELETE SET NULL,
    aliases text[] NOT NULL DEFAULT '{}',
    manual_override bool NOT NULL DEFAULT false,
    updated_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE kpop_idols (
    id bigserial PRIMARY KEY,
    slug text NOT NULL UNIQUE,
    stage text NOT NULL,
    main_artist_id bigint REFERENCES release_artists(id) ON DELETE SET NULL,
    artist_ids bigint[] NOT NULL DEFAULT '{}',
    photo_file_id bigint REFERENCES files(id) ON DELETE SET NULL,
    birth_year int,
    wikidata_id text NOT NULL DEFAULT '',
    source text NOT NULL DEFAULT '',
    manual_override bool NOT NULL DEFAULT false,
    updated_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE kpop_tracks (
    song_key text PRIMARY KEY,
    uri text UNIQUE,
    track_id text NOT NULL DEFAULT '',
    artist text NOT NULL,
    name text NOT NULL,
    img_file_id bigint REFERENCES files(id) ON DELETE SET NULL,
    artist_ids text[] NOT NULL DEFAULT '{}',
    plays bigint,
    plays_status text NOT NULL DEFAULT '',
    plays_source text NOT NULL DEFAULT '',
    plays_date text NOT NULL DEFAULT '',
    plays_checked_at timestamptz,
    plays_error text NOT NULL DEFAULT '',
    plays_meta jsonb NOT NULL DEFAULT '{}'::jsonb,
    manual_override bool NOT NULL DEFAULT false,
    updated_at timestamptz NOT NULL DEFAULT now()
);

-- +goose Down
DROP TABLE kpop_tracks, kpop_idols, kpop_agencies;

CREATE TABLE release_checks (
    single boolean PRIMARY KEY DEFAULT true CHECK (single),
    started_at timestamptz,
    finished_at timestamptz,
    error text NOT NULL DEFAULT ''
);
INSERT INTO release_checks (started_at, finished_at, error)
SELECT started_at, finished_at, error FROM sync_runs WHERE job = 'releases';
INSERT INTO release_checks DEFAULT VALUES ON CONFLICT (single) DO NOTHING;
DROP TABLE sync_runs;

DELETE FROM releases WHERE post_id IS NULL;
ALTER TABLE releases
    DROP COLUMN in_playlist,
    DROP COLUMN mv_aliases,
    DROP COLUMN mv_cover_file_id,
    DROP COLUMN artist_id,
    DROP CONSTRAINT releases_post_id_position_key,
    DROP CONSTRAINT releases_pkey,
    DROP COLUMN id,
    ALTER COLUMN post_id SET NOT NULL,
    ADD PRIMARY KEY (post_id, position);

ALTER TABLE release_artists
    DROP COLUMN manual_override,
    DROP COLUMN source,
    DROP COLUMN enriched_at,
    DROP COLUMN spotify_pop_at,
    DROP COLUMN spotify_pop,
    DROP COLUMN wikidata_id,
    DROP COLUMN mbid,
    DROP COLUMN photo_file_id,
    DROP COLUMN agency_ids,
    DROP COLUMN aliases,
    DROP COLUMN company_raw,
    DROP COLUMN generation,
    DROP COLUMN debut_year,
    DROP COLUMN parent_artist_id,
    DROP COLUMN kind,
    DROP COLUMN name_ko,
    DROP COLUMN slug,
    DROP COLUMN source_id;
