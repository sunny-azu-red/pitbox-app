-- "Visits per vehicle" goes: a vehicle's page no longer lists its services,
-- it links to them (Services, which has "Visits per page").

-- +goose Up
ALTER TABLE settings DROP COLUMN vehicle_services;
-- The Settings page no longer posts the field: bump, so a form opened before
-- is stale rather than saved without a word about it.
UPDATE settings SET version = version + 1;

-- +goose Down
ALTER TABLE settings ADD COLUMN vehicle_services integer NOT NULL DEFAULT 10 CHECK (vehicle_services BETWEEN 1 AND 100);
SELECT reorder_columns('settings', ARRAY['id', 'version', 'currency', 'number_format', 'date_format', 'days_ago', 'months_up_to', 'dashboard_recent',
    'item_history', 'services_page_size', 'vehicle_services', 'activity_page_size',
    'sku_search_url', 'sku_search_prefix', 'expiring_days', 'categories',
    'quick_step_piece', 'quick_step_ml', 'quick_step_g', 'quick_step_fl_oz', 'quick_step_oz',
    'due_soon_days', 'due_soon_percent', 'due_soon_min_km', 'due_soon_min_mi', 'work_names',
    'warranty_soon_km', 'warranty_soon_mi', 'warranty_soon_days', 'warranty_grace_percent', 'warranty_grace_cap_days',
    'created_at', 'updated_at']);
UPDATE settings SET version = version + 1;
