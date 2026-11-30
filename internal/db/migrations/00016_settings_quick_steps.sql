-- +goose Up
-- How much a stock row's quick + and - add or take, by what the item is
-- counted in: settings, as AGENTS.md asks of such a number, in a section
-- of their own after Stock. Pieces, ml and g keep what the code had (1,
-- 100, 50); the US ones are round steps in their own system, 8 fl oz (a
-- quarter of a qt) and 4 oz (a quarter of a lb), so a stock in qt or lb
-- still reads in it after a step (the code had 4 fl oz and 2 oz).
ALTER TABLE settings
    ADD COLUMN quick_step_piece integer NOT NULL DEFAULT 1 CHECK (quick_step_piece BETWEEN 1 AND 1000),
    ADD COLUMN quick_step_ml integer NOT NULL DEFAULT 100 CHECK (quick_step_ml BETWEEN 1 AND 10000),
    ADD COLUMN quick_step_g integer NOT NULL DEFAULT 50 CHECK (quick_step_g BETWEEN 1 AND 10000),
    ADD COLUMN quick_step_fl_oz integer NOT NULL DEFAULT 8 CHECK (quick_step_fl_oz BETWEEN 1 AND 1000),
    ADD COLUMN quick_step_oz integer NOT NULL DEFAULT 4 CHECK (quick_step_oz BETWEEN 1 AND 1000);
SELECT reorder_columns('settings', ARRAY[
    'id', 'version',
    'currency', 'number_format', 'date_format', 'days_ago', 'dashboard_recent',
    'item_history', 'services_page_size', 'vehicle_services', 'activity_page_size',
    'sku_search_url', 'sku_search_prefix', 'expiring_days', 'categories',
    'quick_step_piece', 'quick_step_ml', 'quick_step_g', 'quick_step_fl_oz', 'quick_step_oz',
    'due_soon_days', 'due_soon_percent', 'due_soon_min_km', 'due_soon_min_mi', 'work_names',
    'warranty_soon_km', 'warranty_soon_mi', 'warranty_soon_days', 'warranty_grace_percent', 'warranty_grace_days',
    'created_at', 'updated_at']);

-- +goose Down
ALTER TABLE settings
    DROP COLUMN quick_step_piece,
    DROP COLUMN quick_step_ml,
    DROP COLUMN quick_step_g,
    DROP COLUMN quick_step_fl_oz,
    DROP COLUMN quick_step_oz;
