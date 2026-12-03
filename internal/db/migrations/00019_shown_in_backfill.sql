-- +goose Up
-- Shown in is a field of its own now, and NULL is Auto: an amount reads
-- in the largest unit that shows it exactly (640 ml, then 1.64 L). That
-- is how pieces and metric read, so their items and free-text shopping
-- entries go back to Auto, whatever unit picked beside In stock pinned
-- them to (an item shown in ml never read 1.64 L). An item in fl oz or oz
-- keeps its unit: a 5 qt jug read 1.25 gal on Auto.
--
-- SKUs from before 00018 get the unit their pack reads in now, the largest
-- that shows it exactly (1 L, 4 L, 500 ml), as a save now writes it, so it
-- reads as it did.
--
-- Snapshots in the trash get the same. A record that changes moves on a
-- version, so a form opened before can't save over it. The function is
-- made and dropped here (pg_temp would leave a temp schema).
-- +goose StatementBegin
CREATE FUNCTION migration_pack_unit_for(unit text, pack numeric) RETURNS text LANGUAGE sql IMMUTABLE AS $$
    SELECT CASE
        WHEN pack IS NULL THEN NULL
        WHEN unit = 'piece' THEN 'pcs'
        WHEN unit = 'ml' THEN CASE WHEN pack >= 1000 AND pack * 100 % 1000 = 0 THEN 'l' ELSE 'ml' END
        WHEN unit = 'g' THEN CASE WHEN pack >= 1000 AND pack * 100 % 1000 = 0 THEN 'kg' ELSE 'g' END
        WHEN unit = 'fl_oz' THEN CASE WHEN pack >= 128 AND pack * 100 % 128 = 0 THEN 'gal'
            WHEN pack >= 32 AND pack * 100 % 32 = 0 THEN 'qt' ELSE 'floz' END
        WHEN unit = 'oz' THEN CASE WHEN pack >= 16 AND pack * 100 % 16 = 0 THEN 'lb' ELSE 'oz' END
    END
$$;
-- +goose StatementEnd

-- Bumps the version (see above).
UPDATE items i SET version = version + 1
WHERE (i.unit IN ('piece', 'ml', 'g') AND i.shown_in IS NOT NULL)
   OR EXISTS (SELECT 1 FROM item_skus s WHERE s.item_id = i.id AND s.pack_unit IS NULL AND s.pack_size IS NOT NULL);
UPDATE items SET shown_in = NULL WHERE unit IN ('piece', 'ml', 'g') AND shown_in IS NOT NULL;
-- Bumps the version (see above).
UPDATE shopping_entries SET shown_in = NULL, version = version + 1
WHERE item_id IS NULL AND unit IN ('piece', 'ml', 'g') AND shown_in IS NOT NULL;
UPDATE item_skus s SET pack_unit = migration_pack_unit_for(i.unit, s.pack_size)
FROM items i
WHERE i.id = s.item_id AND s.pack_unit IS NULL AND s.pack_size IS NOT NULL;

UPDATE trash t SET payload = jsonb_set(t.payload, '{items}', (
    SELECT jsonb_agg(CASE WHEN v ->> 'unit' IN ('piece', 'ml', 'g') THEN v - 'shown_in' ELSE v END ORDER BY ord)
    FROM jsonb_array_elements(t.payload -> 'items') WITH ORDINALITY AS e (v, ord)))
WHERE jsonb_typeof(t.payload -> 'items') = 'array' AND jsonb_array_length(t.payload -> 'items') > 0;
UPDATE trash t SET payload = jsonb_set(t.payload, '{shopping_entries}', (
    SELECT jsonb_agg(CASE WHEN v ->> 'unit' IN ('piece', 'ml', 'g') THEN v - 'shown_in' ELSE v END ORDER BY ord)
    FROM jsonb_array_elements(t.payload -> 'shopping_entries') WITH ORDINALITY AS e (v, ord)))
WHERE jsonb_typeof(t.payload -> 'shopping_entries') = 'array' AND jsonb_array_length(t.payload -> 'shopping_entries') > 0;
-- A SKU's item is in the same snapshot (an item is deleted with its
-- SKUs), else still in items.
UPDATE trash t SET payload = jsonb_set(t.payload, '{item_skus}', (
    SELECT jsonb_agg(CASE WHEN v ->> 'pack_unit' IS NULL AND v ->> 'pack_size' IS NOT NULL
        THEN v || jsonb_build_object('pack_unit', migration_pack_unit_for(COALESCE(
            (SELECT it ->> 'unit' FROM jsonb_array_elements(t.payload -> 'items') AS it
             WHERE jsonb_typeof(t.payload -> 'items') = 'array' AND it ->> 'id' = v ->> 'item_id'),
            (SELECT unit FROM items WHERE id::text = v ->> 'item_id')), (v ->> 'pack_size')::numeric))
        ELSE v END ORDER BY ord)
    FROM jsonb_array_elements(t.payload -> 'item_skus') WITH ORDINALITY AS e (v, ord)))
WHERE jsonb_typeof(t.payload -> 'item_skus') = 'array' AND jsonb_array_length(t.payload -> 'item_skus') > 0;

DROP FUNCTION migration_pack_unit_for(text, numeric);

-- +goose Down
-- Nothing to undo: Auto reads as NULL always did, and a pack's unit as it
-- read with NULL.
SELECT 1;
