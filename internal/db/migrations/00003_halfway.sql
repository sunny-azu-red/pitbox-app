-- The intermediate service is Halfway (2026-12-09: "intermediate" sounded
-- too close to "inspection"): service_kits.halfway and
-- service_kit_lines.halfway, kit_tier 'halfway', and the constraints named
-- after them. A service's title the app gave it, "Oil Service
-- (Intermediate)", reads "Oil Service (Halfway)". The trash's snapshots
-- follow, so Undo still puts a deleted kit or service back: restoring
-- inserts a snapshot's own keys (store.restoreRows).

-- +goose Up
ALTER TABLE service_kits RENAME COLUMN intermediate TO halfway;
ALTER TABLE service_kits RENAME CONSTRAINT service_kits_intermediate_not_null TO service_kits_halfway_not_null;
ALTER TABLE service_kits RENAME CONSTRAINT service_kits_intermediate_needs_interval TO service_kits_halfway_needs_interval;
ALTER TABLE service_kits RENAME CONSTRAINT service_kits_inspections_not_intermediate TO service_kits_inspections_not_halfway;
ALTER TABLE service_kit_lines RENAME COLUMN intermediate TO halfway;
ALTER TABLE service_kit_lines RENAME CONSTRAINT service_kit_lines_intermediate_not_null TO service_kit_lines_halfway_not_null;
ALTER TABLE service_kit_lines RENAME CONSTRAINT service_kit_lines_kit_id_item_id_intermediate_key TO service_kit_lines_kit_id_item_id_halfway_key;

ALTER TABLE service_records DROP CONSTRAINT service_records_kit_tier_check;
-- What the edit form shows changes: bump, so a form opened before can't
-- post the old kind back.
UPDATE service_records
   SET kit_tier = 'halfway',
       title = CASE WHEN title LIKE '% (Intermediate)' THEN left(title, -length(' (Intermediate)')) || ' (Halfway)' ELSE title END,
       version = version + 1
 WHERE kit_tier = 'intermediate';
ALTER TABLE service_records
    ADD CONSTRAINT service_records_kit_tier_check CHECK (kit_tier IN ('full', 'halfway', 'break_in', 'inspection'));

UPDATE trash SET payload = jsonb_set(payload, '{service_kits}', COALESCE((
    SELECT jsonb_agg(CASE WHEN r ? 'intermediate' THEN (r - 'intermediate') || jsonb_build_object('halfway', r -> 'intermediate') ELSE r END ORDER BY n)
      FROM jsonb_array_elements(payload -> 'service_kits') WITH ORDINALITY AS e (r, n)), '[]'))
 WHERE jsonb_typeof(payload -> 'service_kits') = 'array';
UPDATE trash SET payload = jsonb_set(payload, '{service_kit_lines}', COALESCE((
    SELECT jsonb_agg(CASE WHEN r ? 'intermediate' THEN (r - 'intermediate') || jsonb_build_object('halfway', r -> 'intermediate') ELSE r END ORDER BY n)
      FROM jsonb_array_elements(payload -> 'service_kit_lines') WITH ORDINALITY AS e (r, n)), '[]'))
 WHERE jsonb_typeof(payload -> 'service_kit_lines') = 'array';
UPDATE trash
   SET label = CASE WHEN kind = 'service' THEN replace(label, ' (Intermediate)', ' (Halfway)') ELSE label END,
       payload = jsonb_set(payload, '{service_records}', COALESCE((
    SELECT jsonb_agg(CASE WHEN r ->> 'kit_tier' = 'intermediate' THEN jsonb_set(
               CASE WHEN r ->> 'title' LIKE '% (Intermediate)'
                    THEN jsonb_set(r, '{title}', to_jsonb(left(r ->> 'title', -length(' (Intermediate)')) || ' (Halfway)')) ELSE r END,
               '{kit_tier}', '"halfway"') ELSE r END ORDER BY n)
      FROM jsonb_array_elements(payload -> 'service_records') WITH ORDINALITY AS e (r, n)), '[]'))
 WHERE jsonb_typeof(payload -> 'service_records') = 'array'
   AND EXISTS (SELECT 1 FROM jsonb_array_elements(payload -> 'service_records') r WHERE r ->> 'kit_tier' = 'intermediate');

-- +goose Down
UPDATE trash
   SET label = CASE WHEN kind = 'service' THEN replace(label, ' (Halfway)', ' (Intermediate)') ELSE label END,
       payload = jsonb_set(payload, '{service_records}', COALESCE((
    SELECT jsonb_agg(CASE WHEN r ->> 'kit_tier' = 'halfway' THEN jsonb_set(
               CASE WHEN r ->> 'title' LIKE '% (Halfway)'
                    THEN jsonb_set(r, '{title}', to_jsonb(left(r ->> 'title', -length(' (Halfway)')) || ' (Intermediate)')) ELSE r END,
               '{kit_tier}', '"intermediate"') ELSE r END ORDER BY n)
      FROM jsonb_array_elements(payload -> 'service_records') WITH ORDINALITY AS e (r, n)), '[]'))
 WHERE jsonb_typeof(payload -> 'service_records') = 'array'
   AND EXISTS (SELECT 1 FROM jsonb_array_elements(payload -> 'service_records') r WHERE r ->> 'kit_tier' = 'halfway');
UPDATE trash SET payload = jsonb_set(payload, '{service_kit_lines}', COALESCE((
    SELECT jsonb_agg(CASE WHEN r ? 'halfway' THEN (r - 'halfway') || jsonb_build_object('intermediate', r -> 'halfway') ELSE r END ORDER BY n)
      FROM jsonb_array_elements(payload -> 'service_kit_lines') WITH ORDINALITY AS e (r, n)), '[]'))
 WHERE jsonb_typeof(payload -> 'service_kit_lines') = 'array';
UPDATE trash SET payload = jsonb_set(payload, '{service_kits}', COALESCE((
    SELECT jsonb_agg(CASE WHEN r ? 'halfway' THEN (r - 'halfway') || jsonb_build_object('intermediate', r -> 'halfway') ELSE r END ORDER BY n)
      FROM jsonb_array_elements(payload -> 'service_kits') WITH ORDINALITY AS e (r, n)), '[]'))
 WHERE jsonb_typeof(payload -> 'service_kits') = 'array';

ALTER TABLE service_records DROP CONSTRAINT service_records_kit_tier_check;
UPDATE service_records
   SET kit_tier = 'intermediate',
       title = CASE WHEN title LIKE '% (Halfway)' THEN left(title, -length(' (Halfway)')) || ' (Intermediate)' ELSE title END,
       version = version + 1
 WHERE kit_tier = 'halfway';
ALTER TABLE service_records
    ADD CONSTRAINT service_records_kit_tier_check CHECK (kit_tier IN ('full', 'intermediate', 'break_in', 'inspection'));

ALTER TABLE service_kit_lines RENAME CONSTRAINT service_kit_lines_kit_id_item_id_halfway_key TO service_kit_lines_kit_id_item_id_intermediate_key;
ALTER TABLE service_kit_lines RENAME CONSTRAINT service_kit_lines_halfway_not_null TO service_kit_lines_intermediate_not_null;
ALTER TABLE service_kit_lines RENAME COLUMN halfway TO intermediate;
ALTER TABLE service_kits RENAME CONSTRAINT service_kits_inspections_not_halfway TO service_kits_inspections_not_intermediate;
ALTER TABLE service_kits RENAME CONSTRAINT service_kits_halfway_needs_interval TO service_kits_intermediate_needs_interval;
ALTER TABLE service_kits RENAME CONSTRAINT service_kits_halfway_not_null TO service_kits_intermediate_not_null;
ALTER TABLE service_kits RENAME COLUMN halfway TO intermediate;
