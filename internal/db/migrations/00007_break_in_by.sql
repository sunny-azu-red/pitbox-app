-- A break-in's own time (docs/kit-schedules.md, The break-in's time):
-- service_kits.break_in_months is Break-in by, months from new, when the
-- manual gives the break-in one (1 000 km or 6 months); NULL for the kit's
-- own months, as before (stock.Kit.BreakInMonths). Only with a Break-in at,
-- and before the kit's months (stock.KitInput.Validate says so first).

-- +goose Up
ALTER TABLE service_kits
    ADD COLUMN break_in_months integer CHECK (break_in_months BETWEEN 1 AND 240),
    ADD CONSTRAINT service_kits_break_in_months_need_reading CHECK (break_in_months IS NULL OR break_in_at IS NOT NULL),
    ADD CONSTRAINT service_kits_break_in_months_before_interval CHECK (break_in_months IS NULL OR interval_months IS NULL OR break_in_months < interval_months);
SELECT reorder_columns('service_kits', ARRAY['id', 'version', 'vehicle_id', 'name', 'interval_distance', 'interval_months',
    'halfway', 'inspections', 'break_in_at', 'break_in_months', 'warranty_required', 'notes', 'created_at', 'updated_at', 'archived_at']);

-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM service_kits WHERE break_in_months IS NOT NULL) THEN
        RAISE EXCEPTION 'kits with a Break-in by are in use: clear it first';
    END IF;
END $$;
-- +goose StatementEnd
ALTER TABLE service_kits
    DROP CONSTRAINT service_kits_break_in_months_before_interval,
    DROP CONSTRAINT service_kits_break_in_months_need_reading,
    DROP COLUMN break_in_months;
