-- “Months” up to (stock.Settings.MonthsUpTo): a time of more months than
-- this reads in years on the pages ("2.5 years"), whole years always do.
-- 23 by default, as before: months to nearly two years.

-- +goose Up
ALTER TABLE settings ADD COLUMN months_up_to integer NOT NULL DEFAULT 23 CHECK (months_up_to BETWEEN 11 AND 240);
SELECT reorder_columns('settings', ARRAY['id', 'version', 'currency', 'number_format', 'date_format', 'days_ago', 'months_up_to', 'dashboard_recent',
    'item_history', 'services_page_size', 'vehicle_services', 'activity_page_size',
    'sku_search_url', 'sku_search_prefix', 'expiring_days', 'categories',
    'quick_step_piece', 'quick_step_ml', 'quick_step_g', 'quick_step_fl_oz', 'quick_step_oz',
    'due_soon_days', 'due_soon_percent', 'due_soon_min_km', 'due_soon_min_mi', 'work_names',
    'warranty_soon_km', 'warranty_soon_mi', 'warranty_soon_days', 'warranty_grace_percent', 'warranty_grace_cap_days',
    'created_at', 'updated_at']);
-- The Settings page posts the new field: bump, so a form opened before is
-- stale rather than refused for the box it doesn't have.
UPDATE settings SET version = version + 1;

-- +goose Down
ALTER TABLE settings DROP COLUMN months_up_to;
UPDATE settings SET version = version + 1;
