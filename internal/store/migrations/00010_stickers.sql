-- +goose Up
CREATE TABLE stickers (
    id               text PRIMARY KEY,
    pack             text NOT NULL,
    position         integer NOT NULL,
    emoji            text NOT NULL DEFAULT '',
    telegram_file_id text NOT NULL,
    width            integer NOT NULL DEFAULT 512,
    height           integer NOT NULL DEFAULT 512
);

CREATE INDEX stickers_pack_pos ON stickers (pack, position);

ALTER TABLE posts ADD COLUMN sticker_id text NOT NULL DEFAULT '';

-- +goose Down
ALTER TABLE posts DROP COLUMN sticker_id;
DROP TABLE stickers;
