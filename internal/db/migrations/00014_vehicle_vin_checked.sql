-- +goose Up
-- A vehicle's VIN stays optional, but one that is entered is a real one
-- and only one vehicle has it, so Pitbox Tap's readings can find their
-- vehicle by it: 17 letters and digits without I, O or Q (ISO 3779, what
-- every car and motorcycle since 1981 carries), upper case as the form
-- saves it (stock.VehicleInput.Normalize), and unique among the vehicles,
-- archived ones too.
--
-- Nothing is changed. The block below stops the migration, changing
-- nothing, on a vehicle whose VIN breaks either rule, and on a vehicle in
-- the trash that would not restore after it: correct (or clear) the VIN on
-- its edit form first, or restore it and do so, or empty it from the trash.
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
