-- The warranty's grace on a time is now Grace (%) of it, at most this many
-- days (stock.WarrantyGraceDays): the column was the days themselves, and
-- is renamed to say it is the cap. Its value stays (30 by default).

-- +goose Up
ALTER TABLE settings RENAME COLUMN warranty_grace_days TO warranty_grace_cap_days;
ALTER TABLE settings RENAME CONSTRAINT settings_warranty_grace_days_check TO settings_warranty_grace_cap_days_check;
ALTER TABLE settings RENAME CONSTRAINT settings_warranty_grace_days_not_null TO settings_warranty_grace_cap_days_not_null;
-- The Settings page posts the field under its new name: bump, so a form
-- opened before is stale rather than saving without it.
UPDATE settings SET version = version + 1;

-- +goose Down
ALTER TABLE settings RENAME CONSTRAINT settings_warranty_grace_cap_days_not_null TO settings_warranty_grace_days_not_null;
ALTER TABLE settings RENAME CONSTRAINT settings_warranty_grace_cap_days_check TO settings_warranty_grace_days_check;
ALTER TABLE settings RENAME COLUMN warranty_grace_cap_days TO warranty_grace_days;
UPDATE settings SET version = version + 1;
