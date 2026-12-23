-- +goose Up
-- Match URLs first so a handle in a link stays part of that link.
CREATE OR REPLACE FUNCTION mask_mentions(input_text text) RETURNS text
LANGUAGE sql IMMUTABLE STRICT PARALLEL SAFE AS $$
    SELECT coalesce(string_agg(
        CASE WHEN left(m[1], 1) = '@' AND length(m[1]) > 4 THEN
            left(m[1], 3) || repeat('*', length(m[1]) - 4) || right(m[1], 1)
        ELSE m[1] END, '' ORDER BY pos), '')
    FROM regexp_matches(input_text,
        '(https?://[^[:space:]<>"]+|(?<![[:alnum:]_])@[a-zA-Z0-9_]{4,}|[^@hH]+|.)',
        'gi') WITH ORDINALITY AS parts(m, pos)
$$;

-- +goose Down
CREATE OR REPLACE FUNCTION mask_mentions(input_text text) RETURNS text
LANGUAGE sql IMMUTABLE STRICT PARALLEL SAFE AS $$
    SELECT string_agg(
            CASE WHEN m[1] ~* '^https?://' THEN m[1] ELSE
                regexp_replace(m[1], '(?<![[:alnum:]_])@([A-Za-z0-9_]{2})[A-Za-z0-9_]+([A-Za-z0-9_])', '@\1…\2', 'g')
            END, '' ORDER BY pos)
        FROM regexp_matches(input_text, '([[:space:]]+|[^[:space:]]+)', 'g') WITH ORDINALITY AS parts(m, pos)
$$;
