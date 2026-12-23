-- +goose Up
-- One row with the switches from the admin panel. Missing keys take their defaults from the code.
CREATE TABLE settings (
    single boolean PRIMARY KEY DEFAULT true CHECK (single),
    data   jsonb NOT NULL
);

CREATE TABLE boards (
    slug         text PRIMARY KEY CHECK (slug ~ '^[a-z0-9]{1,10}$'),
    title        text NOT NULL,
    description  text NOT NULL DEFAULT '',
    category     text NOT NULL,
    position     integer NOT NULL DEFAULT 0,
    accent       text NOT NULL,
    bump_limit   integer NOT NULL DEFAULT 500 CHECK (bump_limit > 0),
    thread_limit integer NOT NULL DEFAULT 100 CHECK (thread_limit > 0),
    max_files    integer NOT NULL DEFAULT 5 CHECK (max_files BETWEEN 0 AND 10),
    nsfw         boolean NOT NULL DEFAULT false,
    read_only    boolean NOT NULL DEFAULT false,
    staff_only   boolean NOT NULL DEFAULT false
);

CREATE SEQUENCE post_number AS bigint;

-- A thread has the id of its opening post.
CREATE TABLE threads (
    id          bigint PRIMARY KEY,
    board       text NOT NULL REFERENCES boards ON DELETE CASCADE,
    subject     text NOT NULL,
    sticky      boolean NOT NULL DEFAULT false,
    locked      boolean NOT NULL DEFAULT false,
    archived_at timestamptz,
    post_count  integer NOT NULL DEFAULT 1,
    file_count  integer NOT NULL DEFAULT 0,
    bumped_at   timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX threads_live ON threads (board, sticky DESC, bumped_at DESC, id DESC) WHERE archived_at IS NULL;
CREATE INDEX threads_archived ON threads (archived_at) WHERE archived_at IS NOT NULL;

-- actor is a keyed hash of the address or the Telegram user, poster is a hash of the browser cookie.
CREATE TABLE posts (
    id         bigint PRIMARY KEY,
    thread_id  bigint NOT NULL REFERENCES threads ON DELETE CASCADE,
    body       text NOT NULL,
    rolls      integer[] NOT NULL DEFAULT '{}',
    sage       boolean NOT NULL DEFAULT false,
    by_op      boolean NOT NULL DEFAULT false,
    capcode    text NOT NULL DEFAULT '',
    author     text NOT NULL DEFAULT '',
    source     text NOT NULL CHECK (source IN ('web', 'telegram')),
    actor      bytea,
    poster     bytea,
    created_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX posts_thread ON posts (thread_id, id);
CREATE INDEX posts_actor ON posts (actor) WHERE actor IS NOT NULL;
CREATE INDEX posts_identified ON posts (created_at) WHERE actor IS NOT NULL OR poster IS NOT NULL;

CREATE TABLE post_links (
    source bigint NOT NULL REFERENCES posts ON DELETE CASCADE,
    target bigint NOT NULL REFERENCES posts ON DELETE CASCADE,
    PRIMARY KEY (source, target)
);
CREATE INDEX post_links_target ON post_links (target);

CREATE TABLE files (
    id           bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    sha256       text NOT NULL UNIQUE,
    kind         text NOT NULL CHECK (kind IN ('image', 'video', 'audio')),
    ext          text NOT NULL,
    size         bigint NOT NULL,
    width        integer NOT NULL,
    height       integer NOT NULL,
    thumb_ext    text NOT NULL,
    thumb_width  integer NOT NULL,
    thumb_height integer NOT NULL,
    duration_ms  bigint NOT NULL,
    touched_at   timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX files_touched ON files (touched_at);

CREATE TABLE post_files (
    post_id  bigint NOT NULL REFERENCES posts ON DELETE CASCADE,
    position smallint NOT NULL,
    file_id  bigint NOT NULL REFERENCES files,
    name     text NOT NULL,
    spoiler  boolean NOT NULL DEFAULT false,
    PRIMARY KEY (post_id, position)
);
CREATE INDEX post_files_file ON post_files (file_id);

CREATE TABLE banned_files (
    sha256     text PRIMARY KEY,
    created_by text NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE accounts (
    id            bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    name          text NOT NULL UNIQUE CHECK (name ~ '^[a-z0-9_]{2,20}$'),
    password_hash text NOT NULL,
    is_admin      boolean NOT NULL DEFAULT false,
    created_at    timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE staff_roles (
    account_id bigint NOT NULL REFERENCES accounts ON DELETE CASCADE,
    board      text NOT NULL REFERENCES boards ON DELETE CASCADE,
    role       smallint NOT NULL CHECK (role BETWEEN 1 AND 3),
    PRIMARY KEY (account_id, board)
);

CREATE TABLE sessions (
    token_hash bytea PRIMARY KEY,
    account_id bigint NOT NULL REFERENCES accounts ON DELETE CASCADE,
    expires_at timestamptz NOT NULL
);
CREATE INDEX sessions_account ON sessions (account_id);

-- A ban without a board covers the whole site.
CREATE TABLE bans (
    id         bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    actor      bytea NOT NULL,
    board      text REFERENCES boards ON DELETE CASCADE,
    reason     text NOT NULL,
    created_by text NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    expires_at timestamptz NOT NULL,
    post_id    bigint
);
CREATE INDEX bans_actor ON bans (actor);

CREATE TABLE reports (
    post_id    bigint NOT NULL REFERENCES posts ON DELETE CASCADE,
    actor      bytea NOT NULL,
    reason     text NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (post_id, actor)
);
CREATE INDEX reports_actor ON reports (actor, created_at);

CREATE TABLE mod_log (
    id         bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    staff      text NOT NULL,
    action     text NOT NULL,
    board      text,
    post_id    bigint,
    detail     text NOT NULL DEFAULT '',
    created_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX mod_log_board ON mod_log (board, id DESC);
CREATE INDEX mod_log_created ON mod_log (created_at);

-- A solved captcha buys credits. Posts spend them.
CREATE TABLE passes (
    poster     bytea PRIMARY KEY,
    credits    integer NOT NULL CHECK (credits >= 0),
    expires_at timestamptz NOT NULL
);

CREATE TABLE post_rates (
    actor     bytea NOT NULL,
    kind      text NOT NULL CHECK (kind IN ('thread', 'reply')),
    posted_at timestamptz NOT NULL,
    PRIMARY KEY (actor, kind)
);

-- A bridge without chat_id waits for /link in the chat. topic_id 0 means the whole chat.
-- The chat talks in the newest open thread whose subject starts with thread_tag.
CREATE TABLE telegram_bridges (
    board           text PRIMARY KEY REFERENCES boards ON DELETE CASCADE,
    chat_id         bigint,
    topic_id        bigint NOT NULL DEFAULT 0,
    chat_title      text NOT NULL DEFAULT '',
    thread_tag      text NOT NULL DEFAULT 'ОБЩИЙ' CHECK (thread_tag <> ''),
    to_chat         text NOT NULL DEFAULT 'common' CHECK (to_chat IN ('common', 'all', 'none')),
    to_board        boolean NOT NULL DEFAULT true,
    new_threads     boolean NOT NULL DEFAULT true,
    show_names      boolean NOT NULL DEFAULT false,
    media           text NOT NULL DEFAULT 'all' CHECK (media IN ('all', 'images', 'none')),
    originals       boolean NOT NULL DEFAULT false,
    link_code       bytea UNIQUE,
    code_expires_at timestamptz,
    UNIQUE (chat_id, topic_id)
);

CREATE TABLE telegram_messages (
    chat_id    bigint NOT NULL,
    message_id bigint NOT NULL,
    post_id    bigint NOT NULL REFERENCES posts ON DELETE CASCADE,
    outgoing   boolean NOT NULL,
    PRIMARY KEY (chat_id, message_id)
);
CREATE INDEX telegram_messages_post ON telegram_messages (post_id);

-- Updates are saved here before Telegram is told that we have them.
CREATE TABLE telegram_inbox (
    update_id   bigint PRIMARY KEY,
    chat_id     bigint NOT NULL,
    album       text NOT NULL DEFAULT '',
    payload     jsonb NOT NULL,
    received_at timestamptz NOT NULL DEFAULT now(),
    attempts    integer NOT NULL DEFAULT 0,
    next_at     timestamptz NOT NULL DEFAULT now(),
    failed_at   timestamptz,
    last_error  text NOT NULL DEFAULT ''
);

-- Written in the same transaction as the post. A row stays until Telegram confirms every part.
-- media and originals are copied from the bridge, because parts_sent counts the parts they define.
CREATE TABLE telegram_outbox (
    id             bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    board          text NOT NULL REFERENCES boards ON DELETE CASCADE,
    chat_id        bigint NOT NULL,
    topic_id       bigint NOT NULL,
    post_id        bigint REFERENCES posts ON DELETE CASCADE,
    media          text NOT NULL DEFAULT 'all',
    originals      boolean NOT NULL DEFAULT false,
    delete_message bigint,
    parts_sent     integer NOT NULL DEFAULT 0,
    attempts       integer NOT NULL DEFAULT 0,
    next_at        timestamptz NOT NULL DEFAULT now(),
    failed_at      timestamptz,
    last_error     text NOT NULL DEFAULT '',
    CHECK (num_nonnulls(post_id, delete_message) = 1)
);
CREATE INDEX telegram_outbox_queue ON telegram_outbox (chat_id, id) WHERE failed_at IS NULL;
CREATE INDEX telegram_outbox_post ON telegram_outbox (post_id);

-- +goose Down
DROP TABLE telegram_outbox, telegram_inbox, telegram_messages, telegram_bridges, post_rates, passes,
    mod_log, reports, bans, sessions, staff_roles, accounts, banned_files, post_files, files, post_links, posts, threads,
    boards, settings;
DROP SEQUENCE post_number;
