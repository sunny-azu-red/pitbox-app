-- Inspections between a kit's full services (docs/kit-schedules.md,
-- Inspections): service_kits.inspections is how many (0 to 3,
-- stock.MaxInspections), at equal steps of the interval's distance and time,
-- never on a kit with an intermediate service; a service logged as one has
-- kit_tier 'inspection'.

-- +goose Up
ALTER TABLE service_kits
    ADD COLUMN inspections smallint NOT NULL DEFAULT 0 CHECK (inspections BETWEEN 0 AND 3),
    -- One grid or the other (stock.KitInput.Validate says so first).
    ADD CONSTRAINT service_kits_inspections_not_intermediate CHECK (inspections = 0 OR NOT intermediate),
    ADD CONSTRAINT service_kits_inspections_need_interval CHECK (inspections = 0 OR interval_distance IS NOT NULL OR interval_months IS NOT NULL),
    -- Whole steps, so the last inspection and the full service add up to
    -- the interval (stock.Kit.InspectionStep, InspectionMonths).
    ADD CONSTRAINT service_kits_inspections_whole_steps CHECK (
        inspections = 0 OR ((interval_distance IS NULL OR interval_distance % (inspections + 1) = 0)
                        AND (interval_months IS NULL OR interval_months % (inspections + 1) = 0)));
SELECT reorder_columns('service_kits', ARRAY['id', 'version', 'vehicle_id', 'name', 'interval_distance', 'interval_months',
    'intermediate', 'inspections', 'break_in_at', 'warranty_required', 'notes', 'created_at', 'updated_at', 'archived_at']);

ALTER TABLE service_records
    DROP CONSTRAINT service_records_kit_tier_check,
    ADD CONSTRAINT service_records_kit_tier_check CHECK (kit_tier IN ('full', 'intermediate', 'break_in', 'inspection'));

-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM service_records WHERE kit_tier = 'inspection') OR EXISTS (SELECT 1 FROM service_kits WHERE inspections > 0) THEN
        RAISE EXCEPTION 'kits with inspections, or services logged as one, are in use: change them first';
    END IF;
END $$;
-- +goose StatementEnd
ALTER TABLE service_records
    DROP CONSTRAINT service_records_kit_tier_check,
    ADD CONSTRAINT service_records_kit_tier_check CHECK (kit_tier IN ('full', 'intermediate', 'break_in'));
ALTER TABLE service_kits
    DROP CONSTRAINT service_kits_inspections_whole_steps,
    DROP CONSTRAINT service_kits_inspections_need_interval,
    DROP CONSTRAINT service_kits_inspections_not_intermediate,
    DROP COLUMN inspections;
