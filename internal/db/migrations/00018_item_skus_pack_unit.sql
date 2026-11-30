-- +goose Up
-- The unit a SKU's pack size was typed in (a sub unit value: "l" for a
-- 1 L bottle, "qt" for a 5 qt jug, "floz" for a 32 fl oz bottle), so the
-- pack reads as its label does, whatever unit the item is shown in
-- (stock.FormatIn): display only, pack_size stays in base units. Which
-- units fit the item's is checked in Go (stock.ItemInput.Validate), the
-- item's unit being in another table. NULL, for the SKUs there are, is the
-- rule they had: the largest unit that shows the pack exactly. item_skus
-- has no timestamps, so the new column lands in its place, last.
ALTER TABLE item_skus ADD COLUMN pack_unit text,
    ADD CONSTRAINT item_skus_pack_unit_check CHECK (pack_unit IS NULL OR (pack_size IS NOT NULL
        AND pack_unit IN ('pcs', 'ml', 'l', 'g', 'kg', 'floz', 'qt', 'gal', 'oz', 'lb')));

-- +goose Down
-- Snapshots in the trash lose the column too, so they still restore.
UPDATE trash t SET payload = jsonb_set(t.payload, '{item_skus}', (
    SELECT jsonb_agg(v - 'pack_unit' ORDER BY ord)
    FROM jsonb_array_elements(t.payload -> 'item_skus') WITH ORDINALITY AS e (v, ord)))
WHERE jsonb_typeof(t.payload -> 'item_skus') = 'array' AND jsonb_array_length(t.payload -> 'item_skus') > 0;
ALTER TABLE item_skus DROP COLUMN pack_unit;
UPDATE items SET version = version + 1;
