-- Who did a service: its workshop, from the same suggestion list as a
-- purchase's Shop (the dealer sells the parts and does the work;
-- store.serviceWorkshopSpellings). Empty for work done yourself. Old trash
-- snapshots have none and come back with ''.

-- +goose Up
ALTER TABLE service_records ADD COLUMN workshop text NOT NULL DEFAULT '';
SELECT reorder_columns('service_records', ARRAY['id', 'version', 'vehicle_id', 'kit_id', 'kit_tier', 'performed_on',
    'odometer', 'odometer_before', 'workshop', 'title', 'labor_cost', 'notes', 'created_at']);

-- +goose Down
ALTER TABLE service_records DROP COLUMN workshop;
