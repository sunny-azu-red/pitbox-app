-- The notes a stock row's − and + leave say which of the two it was, as the
-- app writes them now: "Quick adjust" becomes "Quick −" on what took stock
-- away and "Quick +" on what added some, in Activity and in what the trash
-- can put back. Only the app's own note, whole: a note the user changed stays.

-- +goose Up
-- A new version, as the note is on the change's edit form.
UPDATE stock_movements SET note = CASE WHEN delta < 0 THEN 'Quick −' ELSE 'Quick +' END, version = version + 1
WHERE note = 'Quick adjust' AND kind IN ('used', 'adjusted');

UPDATE trash t SET payload = jsonb_set(t.payload, '{stock_movements}', renamed.movements)
FROM (
    SELECT b.id, jsonb_agg(CASE WHEN m.movement->>'note' = 'Quick adjust' AND m.movement->>'kind' IN ('used', 'adjusted')
        THEN jsonb_set(m.movement, '{note}', to_jsonb(CASE WHEN (m.movement->>'delta')::numeric < 0 THEN 'Quick −' ELSE 'Quick +' END))
        ELSE m.movement END ORDER BY m.place) AS movements
    FROM trash b, jsonb_array_elements(b.payload->'stock_movements') WITH ORDINALITY AS m(movement, place)
    WHERE jsonb_typeof(b.payload->'stock_movements') = 'array'
    GROUP BY b.id
) renamed
WHERE t.id = renamed.id AND t.payload->'stock_movements' <> renamed.movements;

-- +goose Down
-- The notes stay as they are: they are text, and nothing reads them.
