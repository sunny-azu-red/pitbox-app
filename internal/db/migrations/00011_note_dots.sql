-- A shopping list entry's note joins its reasons with a dot, as a
-- suggestion shows them (stock.NoteSep): "Below the minimum of 2 pcs; Short
-- for the Oil Service kit" becomes "Below the minimum of 2 pcs · Short for
-- the Oil Service kit", on the list and in the entries the trash can put
-- back. Only what stands beside a reason of the app's: a semicolon in the
-- user's own words stays.

-- +goose Up
-- +goose StatementBegin
CREATE FUNCTION dot_note(note text) RETURNS text LANGUAGE plpgsql IMMUTABLE AS $$
DECLARE
    parts text[] := string_to_array(note, '; ');
    joined text := parts[1];
    was_reason boolean := false;
    is_reason boolean;
BEGIN
    FOR i IN 1 .. cardinality(parts) LOOP
        -- The noun in any case: a name that ends with it had no second one.
        is_reason := parts[i] ~ '^Below the minimum of .' OR (parts[i] ~ '^Short for ' AND parts[i] ~* ' (kit|service)s?$');
        IF i > 1 THEN
            joined := joined || CASE WHEN is_reason OR was_reason THEN ' · ' ELSE '; ' END || parts[i];
        END IF;
        was_reason := is_reason;
    END LOOP;
    RETURN joined;
END $$;
-- +goose StatementEnd

-- A new version, as the note is on the entry's Bought form.
UPDATE shopping_entries SET note = dot_note(note), version = version + 1
WHERE note LIKE '%; %' AND dot_note(note) <> note;

UPDATE trash t SET payload = jsonb_set(t.payload, '{shopping_entries}', dotted.entries)
FROM (
    SELECT b.id, jsonb_agg(CASE WHEN e.entry->>'note' LIKE '%; %'
        THEN jsonb_set(e.entry, '{note}', to_jsonb(dot_note(e.entry->>'note'))) ELSE e.entry END ORDER BY e.place) AS entries
    FROM trash b, jsonb_array_elements(b.payload->'shopping_entries') WITH ORDINALITY AS e(entry, place)
    WHERE jsonb_typeof(b.payload->'shopping_entries') = 'array'
    GROUP BY b.id
) dotted
WHERE t.id = dotted.id AND t.payload->'shopping_entries' <> dotted.entries;

DROP FUNCTION dot_note(text);

-- +goose Down
-- The notes stay as they are: they are text, and nothing reads them.
