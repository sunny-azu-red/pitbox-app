-- +goose Up
-- An item can be counted in US imperial units too: a volume in fluid
-- ounces (fl_oz; qt and gal are 32 and 128 of them), a weight in ounces
-- (oz; a lb is 16). Its amounts are stored in that base unit, as an item
-- in ml or g stores its own: an item keeps to one system, so nothing is
-- converted between them or rounded (stock.Unit). A shopping entry's unit
-- (the item's, or a free-text entry's) follows. Nothing changes for the
-- items there are.
ALTER TABLE items DROP CONSTRAINT items_unit_check,
    ADD CONSTRAINT items_unit_check CHECK (unit IN ('piece', 'ml', 'g', 'fl_oz', 'oz'));
ALTER TABLE shopping_entries DROP CONSTRAINT shopping_entries_unit_check,
    ADD CONSTRAINT shopping_entries_unit_check CHECK (unit IN ('piece', 'ml', 'g', 'fl_oz', 'oz'));

-- +goose Down
-- Stops, changing nothing, while an item or a shopping entry is in an
-- imperial unit (in the trash too): its amounts would have no unit then.
-- +goose StatementBegin
DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM items WHERE unit IN ('fl_oz', 'oz'))
       OR EXISTS (SELECT 1 FROM shopping_entries WHERE unit IN ('fl_oz', 'oz'))
       OR EXISTS (SELECT 1 FROM trash WHERE payload::text ~ '"unit": ?"(fl_oz|oz)"') THEN
        RAISE EXCEPTION 'Migration 00015 down stopped, nothing was changed: items or shopping entries are in fl oz or oz.';
    END IF;
END
$$;
-- +goose StatementEnd
ALTER TABLE items DROP CONSTRAINT items_unit_check,
    ADD CONSTRAINT items_unit_check CHECK (unit IN ('piece', 'ml', 'g'));
ALTER TABLE shopping_entries DROP CONSTRAINT shopping_entries_unit_check,
    ADD CONSTRAINT shopping_entries_unit_check CHECK (unit IN ('piece', 'ml', 'g'));
