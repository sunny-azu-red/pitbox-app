-- +goose Up
-- The unit an item's amounts read in: the one picked beside In stock (a
-- sub unit value of its unit: oil in qt, coolant in gal, brake fluid in
-- fl oz, a metric oil in L). An amount reads in it when it is at least one
-- of it and exact in two decimals of it, else in the base unit
-- (stock.FormatIn): display only, nothing stored changes. NULL, for the
-- items there are, is the rule the app had: the largest unit that shows
-- the amount exactly. A free-text shopping entry keeps the unit it was
-- typed in the same way; a linked entry reads in its item's.
ALTER TABLE items ADD COLUMN shown_in text,
    ADD CONSTRAINT items_shown_in_check CHECK (shown_in IS NULL OR (unit, shown_in) IN (
        ('piece', 'pcs'), ('ml', 'ml'), ('ml', 'l'), ('g', 'g'), ('g', 'kg'),
        ('fl_oz', 'floz'), ('fl_oz', 'qt'), ('fl_oz', 'gal'), ('oz', 'oz'), ('oz', 'lb')));
SELECT reorder_columns('items', ARRAY[
    'id', 'version', 'name', 'brand', 'category', 'unit', 'shown_in', 'quantity', 'min_quantity', 'expires_on',
    'location', 'notes', 'created_at', 'updated_at', 'archived_at']);
ALTER TABLE shopping_entries ADD COLUMN shown_in text,
    ADD CONSTRAINT shopping_entries_shown_in_check CHECK (shown_in IS NULL OR (unit, shown_in) IN (
        ('piece', 'pcs'), ('ml', 'ml'), ('ml', 'l'), ('g', 'g'), ('g', 'kg'),
        ('fl_oz', 'floz'), ('fl_oz', 'qt'), ('fl_oz', 'gal'), ('oz', 'oz'), ('oz', 'lb')));
SELECT reorder_columns('shopping_entries', ARRAY[
    'id', 'version', 'item_id', 'free_text', 'quantity', 'unit', 'shown_in', 'note', 'created_at']);

-- +goose Down
-- Snapshots in the trash lose the column too, so they still restore.
UPDATE trash t SET payload = jsonb_set(t.payload, '{items}', (
    SELECT jsonb_agg(v - 'shown_in' ORDER BY ord)
    FROM jsonb_array_elements(t.payload -> 'items') WITH ORDINALITY AS e (v, ord)))
WHERE jsonb_typeof(t.payload -> 'items') = 'array' AND jsonb_array_length(t.payload -> 'items') > 0;
UPDATE trash t SET payload = jsonb_set(t.payload, '{shopping_entries}', (
    SELECT jsonb_agg(v - 'shown_in' ORDER BY ord)
    FROM jsonb_array_elements(t.payload -> 'shopping_entries') WITH ORDINALITY AS e (v, ord)))
WHERE jsonb_typeof(t.payload -> 'shopping_entries') = 'array' AND jsonb_array_length(t.payload -> 'shopping_entries') > 0;
ALTER TABLE items DROP COLUMN shown_in;
ALTER TABLE shopping_entries DROP COLUMN shown_in;
UPDATE items SET version = version + 1;
UPDATE shopping_entries SET version = version + 1;
