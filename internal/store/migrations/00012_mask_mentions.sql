-- +goose Up
-- Keep URLs and email addresses intact when masking standalone handles.
CREATE FUNCTION mask_mentions(input_text text) RETURNS text
LANGUAGE sql IMMUTABLE STRICT PARALLEL SAFE AS $$
    SELECT string_agg(
            CASE WHEN m[1] ~* '^https?://' THEN m[1] ELSE
                regexp_replace(m[1], '(?<![[:alnum:]_])@([A-Za-z0-9_]{2})[A-Za-z0-9_]+([A-Za-z0-9_])', '@\1…\2', 'g')
            END, '' ORDER BY pos)
        FROM regexp_matches(input_text, '([[:space:]]+|[^[:space:]]+)', 'g') WITH ORDINALITY AS parts(m, pos)
$$;

-- +goose Down
DROP FUNCTION mask_mentions(text);
