-- "Engine & Drivetrain" is a default category. The column's default gets
-- it, and so does a settings row still holding the old default list, so
-- the Settings page doesn't show it as changed; a list the user changed is
-- left as it is.

-- +goose Up
ALTER TABLE settings ALTER COLUMN categories SET DEFAULT ARRAY['Oil & Fluids', 'Filters', 'Brakes', 'Gaskets & O-Rings', 'Chain & Sprockets',
    'Electrical', 'Tyres & Wheels', 'Cleaning & Care', 'Hardware', 'Tools',
    'Maintenance Kits', 'Bearings & Seals', 'Controls & Cables', 'Suspension', 'Engine & Drivetrain'];
-- The Settings page shows the list: bump, so a form opened before can't
-- post the old one back.
UPDATE settings
   SET categories = categories || 'Engine & Drivetrain'::text, version = version + 1
 WHERE categories = ARRAY['Oil & Fluids', 'Filters', 'Brakes', 'Gaskets & O-Rings', 'Chain & Sprockets',
    'Electrical', 'Tyres & Wheels', 'Cleaning & Care', 'Hardware', 'Tools',
    'Maintenance Kits', 'Bearings & Seals', 'Controls & Cables', 'Suspension'];

-- +goose Down
UPDATE settings
   SET categories = categories[1:14], version = version + 1
 WHERE categories = ARRAY['Oil & Fluids', 'Filters', 'Brakes', 'Gaskets & O-Rings', 'Chain & Sprockets',
    'Electrical', 'Tyres & Wheels', 'Cleaning & Care', 'Hardware', 'Tools',
    'Maintenance Kits', 'Bearings & Seals', 'Controls & Cables', 'Suspension', 'Engine & Drivetrain'];
ALTER TABLE settings ALTER COLUMN categories SET DEFAULT ARRAY['Oil & Fluids', 'Filters', 'Brakes', 'Gaskets & O-Rings', 'Chain & Sprockets',
    'Electrical', 'Tyres & Wheels', 'Cleaning & Care', 'Hardware', 'Tools',
    'Maintenance Kits', 'Bearings & Seals', 'Controls & Cables', 'Suspension'];
