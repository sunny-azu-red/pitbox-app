-- A part several kits need is said to be short for all of them at once
-- (stock.ShortNote): "Short for the Oil Service kit; Short for the Coolant
-- kit" becomes "Short for the Oil Service and Coolant kits", on the
-- shopping list and in the entries the trash can put back. What else a note
-- says stays where it is. And a purchase ticked off the list is named after
-- the list in the trash, as undoing it isn't what restoring a deleted
-- purchase is: "Bought: Chain lube" becomes "Shopping list: Chain lube
-- (bought)".

-- +goose Up
-- +goose StatementBegin
CREATE FUNCTION tidy_short_notes(note text) RETURNS text LANGUAGE plpgsql IMMUTABLE AS $$
DECLARE
    parts text[] := string_to_array(note, '; ');
    kept text[];
    names text[];
    noun text;
    part text;
    name text;
    at integer;
    found integer;
    said text;
BEGIN
    FOREACH noun IN ARRAY ARRAY['kit', 'service'] LOOP
        kept := '{}';
        names := '{}';
        at := NULL;
        found := 0;
        FOREACH part IN ARRAY parts LOOP
            -- The noun in any case: a name that ends with it had no second one.
            IF part ~ '^Short for the .' AND lower(part) LIKE '% ' || noun AND length(part) > length('Short for the  ') + length(noun) THEN
                name := btrim(substr(part, length('Short for the ') + 1, length(part) - length('Short for the ') - length(noun) - 1));
                found := found + 1;
                IF at IS NULL THEN
                    kept := kept || part;
                    at := cardinality(kept);
                END IF;
                IF NOT EXISTS (SELECT 1 FROM unnest(names) n WHERE lower(n) = lower(name)) THEN
                    names := names || name;
                END IF;
            ELSE
                kept := kept || part;
            END IF;
        END LOOP;
        IF found > 1 THEN
            IF cardinality(names) > 1 THEN
                said := array_to_string(names[1:cardinality(names) - 1], ', ') || ' and ' || names[cardinality(names)];
                kept[at] := 'Short for the ' || said || ' ' || noun || 's';
            END IF;
            parts := kept;
        END IF;
    END LOOP;
    RETURN array_to_string(parts, '; ');
END $$;
-- +goose StatementEnd

-- A new version, as the note is on the entry's Bought form.
UPDATE shopping_entries SET note = tidy_short_notes(note), version = version + 1
WHERE note LIKE '%; %' AND tidy_short_notes(note) <> note;

UPDATE trash t SET payload = jsonb_set(t.payload, '{shopping_entries}', tidy.entries)
FROM (
    SELECT b.id, jsonb_agg(CASE WHEN e.entry->>'note' LIKE '%; %'
        THEN jsonb_set(e.entry, '{note}', to_jsonb(tidy_short_notes(e.entry->>'note'))) ELSE e.entry END ORDER BY e.place) AS entries
    FROM trash b, jsonb_array_elements(b.payload->'shopping_entries') WITH ORDINALITY AS e(entry, place)
    WHERE jsonb_typeof(b.payload->'shopping_entries') = 'array'
    GROUP BY b.id
) tidy
WHERE t.id = tidy.id AND t.payload->'shopping_entries' <> tidy.entries;

DROP FUNCTION tidy_short_notes(text);

UPDATE trash SET label = 'Shopping list: ' || substr(label, length('Bought: ') + 1) || ' (bought)'
WHERE kind = 'bought' AND label LIKE 'Bought: %';

-- +goose Down
-- The notes stay as they are: they are text, and nothing reads them.
UPDATE trash SET label = 'Bought: ' || substr(label, length('Shopping list: ') + 1, length(label) - length('Shopping list: ') - length(' (bought)'))
WHERE kind = 'bought' AND label LIKE 'Shopping list: % (bought)';
