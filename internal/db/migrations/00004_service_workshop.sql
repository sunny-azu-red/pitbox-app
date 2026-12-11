-- Who did a service: its workshop, from the same suggestion list as a
-- purchase's Shop (the dealer sells the parts and does the work;
-- store.serviceWorkshopSpellings). Empty for work done yourself. Old trash
-- snapshots have none and come back with ''.

-- +goose Up
ALTER TABLE service_records ADD COLUMN workshop text NOT NULL DEFAULT '';
SELECT reorder_columns('service_records', ARRAY['id', 'version', 'vehicle_id', 'kit_id', 'kit_tier', 'performed_on',
    'odometer', 'odometer_before', 'workshop', 'title', 'labor_cost', 'notes', 'created_at']);

-- +goose Down
-- A service deleted since keeps its workshop in its trash snapshot, which
-- Undo would put in a column no longer there: take it out.
UPDATE trash SET payload = jsonb_set(payload, '{service_records}', COALESCE((
    SELECT jsonb_agg(r - 'workshop' ORDER BY n)
      FROM jsonb_array_elements(payload -> 'service_records') WITH ORDINALITY AS e (r, n)), '[]'))
 WHERE jsonb_typeof(payload -> 'service_records') = 'array'
   AND EXISTS (SELECT 1 FROM jsonb_array_elements(payload -> 'service_records') r WHERE r ? 'workshop');
ALTER TABLE service_records DROP COLUMN workshop;
