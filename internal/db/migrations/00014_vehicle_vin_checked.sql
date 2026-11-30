-- +goose Up
-- A vehicle's VIN stays optional, but one that is entered is a real one
-- and only one vehicle has it, so Pitbox Tap's readings can find their
-- vehicle by it: 17 letters and digits without I, O or Q (ISO 3779, what
-- every car and motorcycle since 1981 carries), upper case as the form
-- saves it (stock.VehicleInput.Normalize), and unique among the vehicles,
-- archived ones too.
--
-- First every VIN, in the vehicles and the trash's snapshots, is written as
-- a save now writes it (stock.VehicleInput.Normalize): its spaces dropped,
-- upper case. Before, a VIN was saved as typed, inner spaces and all, and
-- such a one would otherwise stop this migration with an app that can't
-- start to fix it. A vehicle whose VIN changes this way moves its version
-- on. Then the block below stops the migration, changing nothing (the tidy
-- is rolled back with it), on a vehicle whose VIN still breaks either rule,
-- and on a vehicle in the trash that would not restore after it: correct
-- (or clear) the VIN on its edit form first, or restore it and do so, or
-- empty it from the trash.
UPDATE vehicles SET version = version + 1, vin = upper(regexp_replace(vin, '\s', '', 'g'))
WHERE vin <> upper(regexp_replace(vin, '\s', '', 'g'));
UPDATE trash t SET payload = jsonb_set(t.payload, '{vehicles}', (
    SELECT jsonb_agg(CASE WHEN jsonb_typeof(v -> 'vin') = 'string'
                          THEN v || jsonb_build_object('vin', upper(regexp_replace(v ->> 'vin', '\s', '', 'g')))
                          ELSE v END ORDER BY ord)
    FROM jsonb_array_elements(t.payload -> 'vehicles') WITH ORDINALITY AS e (v, ord)))
WHERE jsonb_typeof(t.payload -> 'vehicles') = 'array' AND jsonb_array_length(t.payload -> 'vehicles') > 0;
-- +goose StatementBegin
DO $$
DECLARE
    bad text;
BEGIN
    SELECT string_agg(format('%s (%s)', name, vin), ', ' ORDER BY id) INTO bad
    FROM vehicles
    WHERE vin <> '' AND (vin !~ '^[A-HJ-NPR-Z0-9]{17}$'
                         OR vin IN (SELECT vin FROM vehicles WHERE vin <> '' GROUP BY vin HAVING count(*) > 1));
    IF bad IS NOT NULL THEN
        RAISE EXCEPTION 'Migration 00014 stopped, nothing was changed: vehicles % have a VIN that is not 17 letters and digits without I, O or Q, or that another vehicle has too. Correct or clear it on the vehicle''s edit form first.', bad;
    END IF;
    SELECT string_agg(DISTINCT t.id::text, ', ') INTO bad
    FROM trash t
    WHERE EXISTS (SELECT 1 FROM jsonb_array_elements(CASE WHEN jsonb_typeof(t.payload -> 'vehicles') = 'array' THEN t.payload -> 'vehicles' END) v
                  WHERE COALESCE(v ->> 'vin', '') <> ''
                    AND (v ->> 'vin' !~ '^[A-HJ-NPR-Z0-9]{17}$'
                         OR EXISTS (SELECT 1 FROM vehicles x WHERE x.vin = v ->> 'vin')));
    IF bad IS NOT NULL THEN
        RAISE EXCEPTION 'Migration 00014 stopped, nothing was changed: trash entries % hold a vehicle whose VIN is not 17 letters and digits without I, O or Q, or is another vehicle''s. Restore it and correct the VIN, or empty it from the trash, first.', bad;
    END IF;
END
$$;
-- +goose StatementEnd
ALTER TABLE vehicles
    ADD CONSTRAINT vehicles_vin_check CHECK (vin = '' OR vin ~ '^[A-HJ-NPR-Z0-9]{17}$');
CREATE UNIQUE INDEX vehicles_vin_key ON vehicles (vin) WHERE vin <> '';

-- +goose Down
DROP INDEX vehicles_vin_key;
ALTER TABLE vehicles DROP CONSTRAINT vehicles_vin_check;
