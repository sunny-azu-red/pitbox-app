-- Rows per page: an item's page has pages of its own now, instead of the
-- first 100 changes and a link to the rest, so its setting is a page size
-- like the others; and all three start at sizes one looks through (25, 25
-- and 50, from 100, 100 and 200). A saved value that was the old default
-- goes to the new one; any other stays.

-- +goose Up
ALTER TABLE settings RENAME COLUMN item_history TO item_page_size;
ALTER TABLE settings RENAME CONSTRAINT settings_item_history_check TO settings_item_page_size_check;
ALTER TABLE settings RENAME CONSTRAINT settings_item_history_not_null TO settings_item_page_size_not_null;
ALTER TABLE settings ALTER COLUMN item_page_size SET DEFAULT 25,
    ALTER COLUMN services_page_size SET DEFAULT 25,
    ALTER COLUMN activity_page_size SET DEFAULT 50;
-- Bump, so a Settings page opened before can't put the old sizes back.
UPDATE settings SET version = version + 1,
    item_page_size = CASE item_page_size WHEN 100 THEN 25 ELSE item_page_size END,
    services_page_size = CASE services_page_size WHEN 100 THEN 25 ELSE services_page_size END,
    activity_page_size = CASE activity_page_size WHEN 200 THEN 50 ELSE activity_page_size END;

-- +goose Down
-- A size that is the new default goes back to the old one, chosen or not:
-- which it was isn't known.
ALTER TABLE settings RENAME COLUMN item_page_size TO item_history;
ALTER TABLE settings RENAME CONSTRAINT settings_item_page_size_check TO settings_item_history_check;
ALTER TABLE settings RENAME CONSTRAINT settings_item_page_size_not_null TO settings_item_history_not_null;
ALTER TABLE settings ALTER COLUMN item_history SET DEFAULT 100,
    ALTER COLUMN services_page_size SET DEFAULT 100,
    ALTER COLUMN activity_page_size SET DEFAULT 200;
UPDATE settings SET version = version + 1,
    item_history = CASE item_history WHEN 25 THEN 100 ELSE item_history END,
    services_page_size = CASE services_page_size WHEN 25 THEN 100 ELSE services_page_size END,
    activity_page_size = CASE activity_page_size WHEN 50 THEN 200 ELSE activity_page_size END;
