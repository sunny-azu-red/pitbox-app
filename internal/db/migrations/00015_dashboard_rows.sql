-- The dashboard's Recent activity shows six stock changes, as many rows as
-- its other cards show, from eight. A saved value that was the old default
-- goes to the new one; any other stays.

-- +goose Up
ALTER TABLE settings ALTER COLUMN dashboard_recent SET DEFAULT 6;
-- Bump, so a Settings page opened before can't put the old number back.
UPDATE settings SET version = version + 1, dashboard_recent = 6 WHERE dashboard_recent = 8;

-- +goose Down
-- A six goes back to eight, chosen or not: which it was isn't known.
ALTER TABLE settings ALTER COLUMN dashboard_recent SET DEFAULT 8;
UPDATE settings SET version = version + 1, dashboard_recent = 8 WHERE dashboard_recent = 6;
