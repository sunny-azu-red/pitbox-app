-- Up to 19 inspections between a kit's full services (docs/kit-schedules.md,
-- Inspections): an interval splits into at most 20 equal steps, a yearly
-- check on the longest interval (20 years; stock.MaxInspections). The
-- steps stay whole (service_kits_inspections_whole_steps), and the form
-- offers only steps of at least 1 000 km (600 mi) and 6 months.

-- +goose Up
ALTER TABLE service_kits
    DROP CONSTRAINT service_kits_inspections_check,
    ADD CONSTRAINT service_kits_inspections_check CHECK (inspections BETWEEN 0 AND 19);

-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM service_kits WHERE inspections > 3) THEN
        RAISE EXCEPTION 'kits with more than 3 inspections are in use: change them first';
    END IF;
END $$;
-- +goose StatementEnd
ALTER TABLE service_kits
    DROP CONSTRAINT service_kits_inspections_check,
    ADD CONSTRAINT service_kits_inspections_check CHECK (inspections BETWEEN 0 AND 3);
