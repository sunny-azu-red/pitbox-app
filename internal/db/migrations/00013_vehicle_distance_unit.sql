-- +goose Up
-- Each vehicle has its own distance unit, km or mi (the vehicle form's
-- Distance unit), instead of one free-text label for the whole app: a
-- garage can mix them, and Pitbox Tap's readings (km) can be matched to a
-- unit it knows. It is still only a label: a vehicle's readings, intervals
-- and warranty are stored as typed, and changing its unit converts nothing.
--
-- Every vehicle, and every vehicle in the trash, takes the unit the
-- setting had. The block below stops the migration, changing nothing,
-- when that setting is neither km nor mi (whatever the case or spaces): set
-- it to one of them on the Settings page first. The vehicles' versions move
-- on, as their edit form now has the field. The settings row's stays (a
-- new install's row is version 1, as stock.DefaultSettings): a Settings
-- page opened before is refused for the fields it lacks, never saved wrong.
-- +goose StatementBegin
DO $$
DECLARE
    unit text;
BEGIN
    SELECT lower(btrim(distance_unit)) INTO unit FROM settings WHERE id = 1;
    IF unit IS NOT NULL AND unit NOT IN ('km', 'mi') THEN
        RAISE EXCEPTION 'Migration 00013 stopped, nothing was changed: the Distance unit setting is %, not km or mi. Set it to km or mi on the Settings page first.', unit;
    END IF;
END
$$;
-- +goose StatementEnd
ALTER TABLE vehicles
    ADD COLUMN distance_unit text NOT NULL DEFAULT 'km' CHECK (distance_unit IN ('km', 'mi'));
UPDATE vehicles SET version = version + 1,
       distance_unit = COALESCE((SELECT lower(btrim(distance_unit)) FROM settings WHERE id = 1), 'km');
-- A snapshot restores every key it holds (store.restoreRows); one without
-- the key would take the column's default instead of the setting's unit.
UPDATE trash t SET payload = jsonb_set(t.payload, '{vehicles}', (
    SELECT jsonb_agg(v || jsonb_build_object('distance_unit',
               COALESCE((SELECT lower(btrim(distance_unit)) FROM settings WHERE id = 1), 'km')) ORDER BY ord)
    FROM jsonb_array_elements(t.payload -> 'vehicles') WITH ORDINALITY AS e (v, ord)))
WHERE jsonb_typeof(t.payload -> 'vehicles') = 'array' AND jsonb_array_length(t.payload -> 'vehicles') > 0;
SELECT reorder_columns('vehicles', ARRAY[
    'id', 'version', 'name', 'kind', 'make', 'model', 'year', 'plate', 'vin', 'distance_unit', 'color',
    'odometer', 'first_registered_on', 'purchased_on', 'odometer_at_purchase', 'warranty_ends_on', 'warranty_ends_at',
    'notes', 'created_at', 'updated_at', 'archived_at']);

-- The two distance thresholds were in the setting's unit; now there is one
-- for each unit. The km ones keep their values (the unit was km, or the
-- numbers carry over as typed), the mi ones start at the clean imperial
-- equivalents of the km defaults: 300 mi (500 km) and 600 mi (1 000 km).
ALTER TABLE settings RENAME COLUMN due_soon_min_distance TO due_soon_min_km;
ALTER TABLE settings RENAME CONSTRAINT settings_due_soon_min_distance_check TO settings_due_soon_min_km_check;
ALTER TABLE settings RENAME CONSTRAINT settings_due_soon_min_distance_not_null TO settings_due_soon_min_km_not_null;
ALTER TABLE settings RENAME COLUMN warranty_soon_distance TO warranty_soon_km;
ALTER TABLE settings RENAME CONSTRAINT settings_warranty_soon_distance_check TO settings_warranty_soon_km_check;
ALTER TABLE settings RENAME CONSTRAINT settings_warranty_soon_distance_not_null TO settings_warranty_soon_km_not_null;
ALTER TABLE settings
    ADD COLUMN due_soon_min_mi integer NOT NULL DEFAULT 300 CHECK (due_soon_min_mi BETWEEN 0 AND 100000),
    ADD COLUMN warranty_soon_mi integer NOT NULL DEFAULT 600 CHECK (warranty_soon_mi BETWEEN 0 AND 100000),
    DROP COLUMN distance_unit;
SELECT reorder_columns('settings', ARRAY[
    'id', 'version',
    'currency', 'number_format', 'date_format', 'days_ago', 'dashboard_recent',
    'item_history', 'services_page_size', 'vehicle_services', 'activity_page_size',
    'sku_search_url', 'sku_search_prefix', 'expiring_days', 'categories',
    'due_soon_days', 'due_soon_percent', 'due_soon_min_km', 'due_soon_min_mi', 'work_names',
    'warranty_soon_km', 'warranty_soon_mi', 'warranty_soon_days', 'warranty_grace_percent', 'warranty_grace_days',
    'created_at', 'updated_at']);

-- +goose Down
-- The setting takes the unit most vehicles have (km on a tie or none).
ALTER TABLE settings
    ADD COLUMN distance_unit text NOT NULL DEFAULT 'km' CHECK (char_length(distance_unit) BETWEEN 1 AND 10),
    DROP COLUMN due_soon_min_mi,
    DROP COLUMN warranty_soon_mi;
UPDATE settings SET distance_unit = COALESCE(
    (SELECT distance_unit FROM vehicles GROUP BY distance_unit ORDER BY count(*) DESC, distance_unit LIMIT 1), 'km');
ALTER TABLE settings RENAME COLUMN due_soon_min_km TO due_soon_min_distance;
ALTER TABLE settings RENAME CONSTRAINT settings_due_soon_min_km_check TO settings_due_soon_min_distance_check;
ALTER TABLE settings RENAME CONSTRAINT settings_due_soon_min_km_not_null TO settings_due_soon_min_distance_not_null;
ALTER TABLE settings RENAME COLUMN warranty_soon_km TO warranty_soon_distance;
ALTER TABLE settings RENAME CONSTRAINT settings_warranty_soon_km_check TO settings_warranty_soon_distance_check;
ALTER TABLE settings RENAME CONSTRAINT settings_warranty_soon_km_not_null TO settings_warranty_soon_distance_not_null;
SELECT reorder_columns('settings', ARRAY[
    'id', 'version',
    'currency', 'distance_unit', 'number_format', 'date_format', 'days_ago', 'dashboard_recent',
    'item_history', 'services_page_size', 'vehicle_services', 'activity_page_size',
    'sku_search_url', 'sku_search_prefix', 'expiring_days', 'categories',
    'due_soon_days', 'due_soon_percent', 'due_soon_min_distance', 'work_names',
    'warranty_soon_distance', 'warranty_soon_days', 'warranty_grace_percent', 'warranty_grace_days',
    'created_at', 'updated_at']);
UPDATE trash t SET payload = jsonb_set(t.payload, '{vehicles}', (
    SELECT jsonb_agg(v - 'distance_unit' ORDER BY ord)
    FROM jsonb_array_elements(t.payload -> 'vehicles') WITH ORDINALITY AS e (v, ord)))
WHERE jsonb_typeof(t.payload -> 'vehicles') = 'array' AND jsonb_array_length(t.payload -> 'vehicles') > 0;
ALTER TABLE vehicles DROP COLUMN distance_unit;
UPDATE vehicles SET version = version + 1;
