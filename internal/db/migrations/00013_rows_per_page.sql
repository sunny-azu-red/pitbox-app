-- Settings' "Rows per page", as the pages show their lists now:
--   - "Visits per vehicle" goes: a vehicle's page links to Services instead
--     of listing them.
--   - An item's page has pages of its own, instead of the first 100 changes
--     and a link to the rest, so item_history is item_page_size.
--   - The dashboard's number of rows is every card's, not only the stock
--     changes', so dashboard_recent is dashboard_rows.
--   - The defaults are sizes one looks through: 6 on the dashboard (from 8),
--     25 on an item and on Services (from 100), 50 on Activity (from 200).
--     A saved value that was the old default goes to the new one; any other
--     stays.

-- +goose Up
ALTER TABLE settings DROP COLUMN vehicle_services;
ALTER TABLE settings RENAME COLUMN dashboard_recent TO dashboard_rows;
ALTER TABLE settings RENAME CONSTRAINT settings_dashboard_recent_check TO settings_dashboard_rows_check;
ALTER TABLE settings RENAME CONSTRAINT settings_dashboard_recent_not_null TO settings_dashboard_rows_not_null;
ALTER TABLE settings RENAME COLUMN item_history TO item_page_size;
ALTER TABLE settings RENAME CONSTRAINT settings_item_history_check TO settings_item_page_size_check;
ALTER TABLE settings RENAME CONSTRAINT settings_item_history_not_null TO settings_item_page_size_not_null;
ALTER TABLE settings ALTER COLUMN dashboard_rows SET DEFAULT 6,
    ALTER COLUMN item_page_size SET DEFAULT 25,
    ALTER COLUMN services_page_size SET DEFAULT 25,
    ALTER COLUMN activity_page_size SET DEFAULT 50;
-- Bump, so a Settings page opened before, with other fields and the old
-- numbers, is stale.
UPDATE settings SET version = version + 1,
    dashboard_rows = CASE dashboard_rows WHEN 8 THEN 6 ELSE dashboard_rows END,
    item_page_size = CASE item_page_size WHEN 100 THEN 25 ELSE item_page_size END,
    services_page_size = CASE services_page_size WHEN 100 THEN 25 ELSE services_page_size END,
    activity_page_size = CASE activity_page_size WHEN 200 THEN 50 ELSE activity_page_size END;

-- +goose Down
-- A number that is the new default goes back to the old one, chosen or not:
-- which it was isn't known. Visits per vehicle comes back as its default.
ALTER TABLE settings RENAME COLUMN dashboard_rows TO dashboard_recent;
ALTER TABLE settings RENAME CONSTRAINT settings_dashboard_rows_check TO settings_dashboard_recent_check;
ALTER TABLE settings RENAME CONSTRAINT settings_dashboard_rows_not_null TO settings_dashboard_recent_not_null;
ALTER TABLE settings RENAME COLUMN item_page_size TO item_history;
ALTER TABLE settings RENAME CONSTRAINT settings_item_page_size_check TO settings_item_history_check;
ALTER TABLE settings RENAME CONSTRAINT settings_item_page_size_not_null TO settings_item_history_not_null;
ALTER TABLE settings ALTER COLUMN dashboard_recent SET DEFAULT 8,
    ALTER COLUMN item_history SET DEFAULT 100,
    ALTER COLUMN services_page_size SET DEFAULT 100,
    ALTER COLUMN activity_page_size SET DEFAULT 200;
UPDATE settings SET version = version + 1,
    dashboard_recent = CASE dashboard_recent WHEN 6 THEN 8 ELSE dashboard_recent END,
    item_history = CASE item_history WHEN 25 THEN 100 ELSE item_history END,
    services_page_size = CASE services_page_size WHEN 25 THEN 100 ELSE services_page_size END,
    activity_page_size = CASE activity_page_size WHEN 50 THEN 200 ELSE activity_page_size END;
ALTER TABLE settings ADD COLUMN vehicle_services integer NOT NULL DEFAULT 10 CHECK (vehicle_services BETWEEN 1 AND 100);
SELECT reorder_columns('settings', ARRAY['id', 'version', 'currency', 'number_format', 'date_format', 'days_ago', 'months_up_to', 'dashboard_recent',
    'item_history', 'services_page_size', 'vehicle_services', 'activity_page_size',
    'sku_search_url', 'sku_search_prefix', 'expiring_days', 'categories',
    'quick_step_piece', 'quick_step_ml', 'quick_step_g', 'quick_step_fl_oz', 'quick_step_oz',
    'due_soon_days', 'due_soon_percent', 'due_soon_min_km', 'due_soon_min_mi', 'work_names',
    'warranty_soon_km', 'warranty_soon_mi', 'warranty_soon_days', 'warranty_grace_percent', 'warranty_grace_cap_days',
    'created_at', 'updated_at']);
