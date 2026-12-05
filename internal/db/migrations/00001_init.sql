-- +goose Up
-- The whole schema. The 19 migrations before v0.1.0 were squashed into
-- this one file in December 2026 (the old files are in git history), and
-- an earlier 22 before them on 2026-11-21. It builds only the schema they
-- left: what they did to existing rows and trash snapshots is not needed
-- on an empty one. A schema they built is moved over without touching a
-- row (internal/db/squash.go). Never edit this file: add 00002 and on.
--
-- Every table keeps one column order: id, then version, then its own
-- columns (related ones together, notes last), then created_at,
-- updated_at, archived_at and deleted_at, whichever it has (TestColumnOrder).
-- A migration that adds a column puts it in its place with reorder_columns
-- (below).
--
-- Quantities are in the item's base unit (pieces, millilitres, grams, or
-- for a US item fluid ounces or ounces) with at most two decimals,
-- numeric(12,2): "1.234 g" would read as 1234 g, and stock.ParseAmount
-- refuses finer input rather than round it.
-- Calendar days (date columns) have no default: the day is decided in Go,
-- in the app's zone, never by the database (current_date is UTC's day), so
-- an insert that forgets one fails instead of quietly taking UTC's.
-- version is for optimistic concurrency: edit forms and record buttons
-- carry the version they were opened with and the store refuses a stale
-- one; the writes that bump it are listed in AGENTS.md.

-- Vehicles with services or kits are archived instead of deleted, so their
-- history stays. A vehicle's distances (its odometer, purchase reading,
-- warranty, its services' readings and its kits' intervals) are in its
-- distance_unit; it is only a label, and nothing is converted. Every
-- schedule counts from the odometer and the purchase, so they are
-- required. first_registered_on (the registration certificate's date) is
-- empty exactly when the vehicle was bought new, at 0 (stock.Vehicle.BoughtNew).
-- The warranty ends on a day, past a reading, or both, whichever comes
-- first (stock.WarrantyOf). A VIN is optional; one entered is 17 letters
-- and digits without I, O or Q (ISO 3779), upper case, and no other
-- vehicle's, archived ones too, so Pitbox Tap's readings find one vehicle.
CREATE TABLE vehicles (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    version integer NOT NULL DEFAULT 1,
    name text NOT NULL,
    kind text NOT NULL DEFAULT 'motorcycle' CHECK (kind IN ('motorcycle', 'car', 'other')),
    make text NOT NULL DEFAULT '',
    model text NOT NULL DEFAULT '',
    year integer CHECK (year BETWEEN 1900 AND 2100),
    plate text NOT NULL DEFAULT '',
    vin text NOT NULL DEFAULT '',
    distance_unit text NOT NULL DEFAULT 'km' CHECK (distance_unit IN ('km', 'mi')),
    color text NOT NULL DEFAULT '#f97316' CHECK (color ~ '^#[0-9a-fA-F]{6}$'),
    odometer integer NOT NULL CHECK (odometer >= 0),
    first_registered_on date,
    purchased_on date NOT NULL,
    odometer_at_purchase integer NOT NULL CHECK (odometer_at_purchase >= 0),
    warranty_ends_on date,
    warranty_ends_at integer CHECK (warranty_ends_at > 0),
    notes text NOT NULL DEFAULT '',
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    archived_at timestamptz,
    CONSTRAINT vehicles_first_registered_on_check CHECK (first_registered_on <= purchased_on),
    CONSTRAINT vehicles_bought_new_at_0_check CHECK (first_registered_on IS NOT NULL OR odometer_at_purchase = 0),
    CONSTRAINT vehicles_vin_check CHECK (vin = '' OR vin ~ '^[A-HJ-NPR-Z0-9]{17}$')
);
-- Two vehicles can't share a name, whatever its case, nor a VIN.
CREATE UNIQUE INDEX vehicles_name_key ON vehicles (lower(name));
CREATE UNIQUE INDEX vehicles_vin_key ON vehicles (vin) WHERE vin <> '';

-- Items with history are archived instead of deleted, so services, kits and
-- spending keep referring to them. Every change to quantity is a row in
-- stock_movements, written in the same transaction: the ledger adds up.
-- An item keeps to one system: metric (ml, g) or US (fl_oz, oz), never
-- converted between them. shown_in is the unit its amounts read in (a sub
-- unit value of unit), display only; NULL is Auto, the largest unit that
-- shows the amount exactly.
CREATE TABLE items (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    version integer NOT NULL DEFAULT 1,
    name text NOT NULL CHECK (name <> ''),
    brand text NOT NULL DEFAULT '',
    category text NOT NULL DEFAULT '',
    unit text NOT NULL DEFAULT 'piece' CHECK (unit IN ('piece', 'ml', 'g', 'fl_oz', 'oz')),
    shown_in text,
    quantity numeric(12,2) NOT NULL DEFAULT 0 CONSTRAINT items_quantity_non_negative CHECK (quantity >= 0),
    min_quantity numeric(12,2) CHECK (min_quantity >= 0),
    expires_on date,
    location text NOT NULL DEFAULT '',
    notes text NOT NULL DEFAULT '',
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    archived_at timestamptz,
    CONSTRAINT items_shown_in_check CHECK (shown_in IS NULL OR (
        (unit = 'piece' AND shown_in = 'pcs')
        OR (unit = 'ml' AND shown_in = 'ml') OR (unit = 'ml' AND shown_in = 'l')
        OR (unit = 'g' AND shown_in = 'g') OR (unit = 'g' AND shown_in = 'kg')
        OR (unit = 'fl_oz' AND shown_in = 'floz') OR (unit = 'fl_oz' AND shown_in = 'qt') OR (unit = 'fl_oz' AND shown_in = 'gal')
        OR (unit = 'oz' AND shown_in = 'oz') OR (unit = 'oz' AND shown_in = 'lb')))
);
CREATE INDEX items_name_idx ON items (lower(name));

-- An item's part numbers and barcodes. brand's NOT NULL keeps the name it
-- got when the column was called label. pack_unit is the unit the pack
-- size was typed in ("l" for a 1 L bottle), so it reads as its label does:
-- display only, pack_size is in base units. Which units fit the item's is
-- checked in Go (stock.ItemInput.Validate), the unit being in items.
CREATE TABLE item_skus (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    item_id bigint NOT NULL REFERENCES items (id) ON DELETE CASCADE,
    code text NOT NULL CHECK (code <> ''),
    kind text NOT NULL DEFAULT 'oem' CHECK (kind IN ('oem', 'manufacturer', 'barcode', 'retailer', 'other')),
    brand text DEFAULT '' CONSTRAINT item_skus_label_not_null NOT NULL,
    pack_size numeric(12,2) CHECK (pack_size > 0),
    pack_unit text,
    UNIQUE (item_id, code),
    CONSTRAINT item_skus_pack_unit_check CHECK (pack_unit IS NULL OR (pack_size IS NOT NULL
        AND pack_unit IN ('pcs', 'ml', 'l', 'g', 'kg', 'floz', 'qt', 'gal', 'oz', 'lb')))
);
CREATE INDEX item_skus_code_idx ON item_skus (lower(code));

-- Which vehicles an item is for (its tags).
CREATE TABLE item_vehicles (
    item_id bigint NOT NULL REFERENCES items (id) ON DELETE CASCADE,
    vehicle_id bigint NOT NULL REFERENCES vehicles (id) ON DELETE CASCADE,
    PRIMARY KEY (item_id, vehicle_id)
);
CREATE INDEX item_vehicles_vehicle_idx ON item_vehicles (vehicle_id);

CREATE TABLE item_photos (
    item_id bigint PRIMARY KEY REFERENCES items (id) ON DELETE CASCADE,
    content_type text NOT NULL,
    image bytea NOT NULL,
    thumb bytea NOT NULL,
    updated_at timestamptz NOT NULL DEFAULT now()
);

-- A named list of parts for a recurring job on one vehicle, repeated every
-- interval_distance and/or interval_months (docs/kit-schedules.md). Its
-- intermediate service, if it has one, comes halfway through the distance
-- at the full time, or on a kit with a time only halfway through the time
-- (stock.Kit.InterMonths), with its own parts. break_in_at is the reading a
-- new vehicle's break-in is due at; warranty_required says the vehicle's
-- warranty asks for it on time. Kits with logged services are archived
-- instead of deleted, so those services keep their kit.
CREATE TABLE service_kits (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    version integer NOT NULL DEFAULT 1,
    vehicle_id bigint NOT NULL REFERENCES vehicles (id) ON DELETE CASCADE,
    name text NOT NULL CHECK (name <> ''),
    interval_distance integer CHECK (interval_distance > 0),
    interval_months integer CHECK (interval_months > 0),
    intermediate boolean NOT NULL DEFAULT false,
    break_in_at integer CHECK (break_in_at > 0),
    warranty_required boolean NOT NULL DEFAULT false,
    notes text NOT NULL DEFAULT '',
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    archived_at timestamptz,
    CONSTRAINT service_kits_intermediate_needs_interval CHECK (NOT intermediate OR interval_distance IS NOT NULL OR interval_months IS NOT NULL)
);
CREATE INDEX service_kits_vehicle_idx ON service_kits (vehicle_id);

-- A kit's parts; intermediate says which service they belong to.
CREATE TABLE service_kit_lines (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    kit_id bigint NOT NULL REFERENCES service_kits (id) ON DELETE CASCADE,
    item_id bigint NOT NULL REFERENCES items (id) ON DELETE CASCADE,
    quantity numeric(12,2) NOT NULL CHECK (quantity > 0),
    intermediate boolean NOT NULL DEFAULT false,
    UNIQUE (kit_id, item_id, intermediate)
);
-- Which kits use an item: the unique key above can't serve a lookup by item.
CREATE INDEX service_kit_lines_item_idx ON service_kit_lines (item_id);

-- A performed job. Every service has a reading, which the schedules count
-- from. odometer_before is the reading logging it moved the vehicle's
-- odometer from, set exactly when it did, so deleting it can put it back.
-- A service logged with a kit is one of its tiers: a full service, the
-- intermediate one, or the break-in (a new vehicle's first service, once
-- per kit and vehicle). A service without labour has none (NULL), never 0.
CREATE TABLE service_records (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    version integer NOT NULL DEFAULT 1,
    vehicle_id bigint NOT NULL REFERENCES vehicles (id) ON DELETE CASCADE,
    kit_id bigint REFERENCES service_kits (id) ON DELETE SET NULL,
    kit_tier text NOT NULL DEFAULT 'full' CHECK (kit_tier IN ('full', 'intermediate', 'break_in')),
    performed_on date NOT NULL,
    odometer integer NOT NULL CHECK (odometer >= 0),
    odometer_before integer CHECK (odometer_before >= 0),
    title text NOT NULL CHECK (title <> ''),
    labor_cost numeric(12,2) CHECK (labor_cost > 0),
    notes text NOT NULL DEFAULT '',
    created_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX service_records_vehicle_idx ON service_records (vehicle_id, performed_on DESC);
CREATE INDEX service_records_kit_idx ON service_records (kit_id, performed_on DESC);
-- store.checkKitTier says so first, with a message; this holds when two
-- saves race.
CREATE UNIQUE INDEX service_records_one_break_in ON service_records (kit_id, vehicle_id) WHERE kit_tier = 'break_in';

-- The ledger: every change to items.quantity. Money figures read only
-- 'bought' rows. A service's parts always point at it, and nothing else
-- points at a service: kind = 'service' exactly when service_record_id is
-- set, and deleting a service with parts is refused (RESTRICT), so the
-- store returns the parts and deletes their rows first.
CREATE TABLE stock_movements (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    version integer NOT NULL DEFAULT 1,
    item_id bigint NOT NULL REFERENCES items (id) ON DELETE CASCADE,
    kind text NOT NULL CHECK (kind IN ('starting', 'bought', 'used', 'adjusted', 'service')),
    delta numeric(12,2) NOT NULL CHECK (delta <> 0),
    total_price numeric(12,2) CHECK (total_price >= 0),
    supplier text NOT NULL DEFAULT '',
    note text NOT NULL DEFAULT '',
    occurred_on date NOT NULL,
    service_record_id bigint REFERENCES service_records (id) ON DELETE RESTRICT,
    created_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT stock_movements_service_record_check CHECK ((kind = 'service') = (service_record_id IS NOT NULL))
);
CREATE INDEX stock_movements_item_idx ON stock_movements (item_id, created_at DESC);
CREATE INDEX stock_movements_service_idx ON stock_movements (service_record_id);
CREATE INDEX stock_movements_created_idx ON stock_movements (created_at DESC);

-- An item, or free text with its own unit and Shown in (an entry for an
-- item uses the item's). An item is on the list at most once.
CREATE TABLE shopping_entries (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    version integer NOT NULL DEFAULT 1,
    item_id bigint REFERENCES items (id) ON DELETE CASCADE,
    free_text text NOT NULL DEFAULT '',
    quantity numeric(12,2) CHECK (quantity > 0),
    unit text NOT NULL DEFAULT 'piece' CHECK (unit IN ('piece', 'ml', 'g', 'fl_oz', 'oz')),
    shown_in text,
    note text NOT NULL DEFAULT '',
    created_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT shopping_entries_check CHECK (item_id IS NOT NULL OR free_text <> ''),
    CONSTRAINT shopping_entries_shown_in_check CHECK (shown_in IS NULL OR (
        (unit = 'piece' AND shown_in = 'pcs')
        OR (unit = 'ml' AND shown_in = 'ml') OR (unit = 'ml' AND shown_in = 'l')
        OR (unit = 'g' AND shown_in = 'g') OR (unit = 'g' AND shown_in = 'kg')
        OR (unit = 'fl_oz' AND shown_in = 'floz') OR (unit = 'fl_oz' AND shown_in = 'qt') OR (unit = 'fl_oz' AND shown_in = 'gal')
        OR (unit = 'oz' AND shown_in = 'oz') OR (unit = 'oz' AND shown_in = 'lb')))
);
CREATE UNIQUE INDEX shopping_entries_item_key ON shopping_entries (item_id) WHERE item_id IS NOT NULL;

-- Deleted things, kept as a JSON snapshot of their rows (arrays under each
-- table's name) until the trash is emptied, so they restore with their
-- original ids. Snapshot keys are column names: a migration that renames a
-- column or changes its values rewrites the snapshots too.
CREATE TABLE trash (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    kind text NOT NULL CHECK (kind IN ('service', 'kit', 'movement', 'shopping', 'item', 'vehicle', 'photo', 'bought')),
    label text NOT NULL,
    payload jsonb NOT NULL,
    deleted_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX trash_deleted_idx ON trash (deleted_at DESC);
-- Restores ask whether a row is itself in the trash by containment
-- (payload @> '{"items": [{"id": 5}]}').
CREATE INDEX trash_payload_idx ON trash USING gin (payload jsonb_path_ops);

-- One-time form keys: a create or edit claims its form's key here first, so
-- posting the same form again (a double click, a retry, Back and Save) saves
-- nothing; result_id is the record the first save made or changed. Kept for
-- a day (claims prune older ones by created_at, an instant).
CREATE TABLE form_submissions (
    key text PRIMARY KEY CHECK (key ~ '^[0-9a-f]{32}$'),
    result_id bigint,
    created_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX form_submissions_created_idx ON form_submissions (created_at);

-- The app's preferences and the rules' thresholds, set on the Settings page
-- (stock.Settings): one row, made here at the defaults, which are
-- stock.DefaultSettings() (TestSettingsRow). The columns follow the page's
-- sections. A new setting is a later migration's ADD COLUMN with its value
-- as the default, then reorder_columns (AGENTS.md); TestSettingsComplete
-- checks the rest.
CREATE TABLE settings (
    id integer PRIMARY KEY DEFAULT 1 CHECK (id = 1),
    version integer NOT NULL DEFAULT 1,
    currency text NOT NULL DEFAULT 'EUR' CHECK (char_length(currency) BETWEEN 1 AND 10),
    number_format text NOT NULL DEFAULT 'space_dot'
        CHECK (number_format IN ('space_dot', 'space_comma', 'comma_dot', 'dot_comma')),
    date_format text NOT NULL DEFAULT '2 Jan 2006'
        CHECK (date_format IN ('2 Jan 2006', '02.01.2006', '2006-01-02', '02/01/2006', '01/02/2006')),
    days_ago integer NOT NULL DEFAULT 30 CHECK (days_ago BETWEEN 0 AND 365),
    dashboard_recent integer NOT NULL DEFAULT 8 CHECK (dashboard_recent BETWEEN 1 AND 50),
    item_history integer NOT NULL DEFAULT 100 CHECK (item_history BETWEEN 10 AND 1000),
    services_page_size integer NOT NULL DEFAULT 100 CHECK (services_page_size BETWEEN 10 AND 1000),
    vehicle_services integer NOT NULL DEFAULT 10 CHECK (vehicle_services BETWEEN 1 AND 100),
    activity_page_size integer NOT NULL DEFAULT 200 CHECK (activity_page_size BETWEEN 10 AND 1000),
    sku_search_url text NOT NULL DEFAULT 'https://www.google.com/search?q={q}' CHECK (char_length(sku_search_url) BETWEEN 1 AND 500),
    sku_search_prefix text NOT NULL DEFAULT '' CHECK (char_length(sku_search_prefix) <= 100),
    expiring_days integer NOT NULL DEFAULT 60 CHECK (expiring_days BETWEEN 1 AND 365),
    categories text[] NOT NULL DEFAULT ARRAY['Oil & Fluids', 'Filters', 'Brakes', 'Gaskets & O-Rings', 'Chain & Sprockets',
        'Electrical', 'Tyres & Wheels', 'Cleaning & Care', 'Hardware', 'Tools',
        'Maintenance Kits', 'Bearings & Seals', 'Controls & Cables', 'Suspension']
        CHECK (cardinality(categories) <= 100),
    quick_step_piece integer NOT NULL DEFAULT 1 CHECK (quick_step_piece BETWEEN 1 AND 1000),
    quick_step_ml integer NOT NULL DEFAULT 100 CHECK (quick_step_ml BETWEEN 1 AND 10000),
    quick_step_g integer NOT NULL DEFAULT 50 CHECK (quick_step_g BETWEEN 1 AND 10000),
    quick_step_fl_oz integer NOT NULL DEFAULT 8 CHECK (quick_step_fl_oz BETWEEN 1 AND 1000),
    quick_step_oz integer NOT NULL DEFAULT 4 CHECK (quick_step_oz BETWEEN 1 AND 1000),
    due_soon_days integer NOT NULL DEFAULT 30 CHECK (due_soon_days BETWEEN 0 AND 365),
    due_soon_percent integer NOT NULL DEFAULT 10 CHECK (due_soon_percent BETWEEN 0 AND 50),
    due_soon_min_km integer NOT NULL DEFAULT 500 CHECK (due_soon_min_km BETWEEN 0 AND 100000),
    due_soon_min_mi integer NOT NULL DEFAULT 300 CHECK (due_soon_min_mi BETWEEN 0 AND 100000),
    work_names text[] NOT NULL DEFAULT ARRAY['Oil Service', 'Air Filter', 'Brake Pads (Front)', 'Brake Pads (Rear)',
        'Brake Fluid', 'Cabin Filter', 'Clutch Fluid', 'Coolant',
        'Spark Plugs', 'Valve Check']
        CHECK (cardinality(work_names) <= 100),
    warranty_soon_km integer NOT NULL DEFAULT 1000 CHECK (warranty_soon_km BETWEEN 0 AND 100000),
    warranty_soon_mi integer NOT NULL DEFAULT 600 CHECK (warranty_soon_mi BETWEEN 0 AND 100000),
    warranty_soon_days integer NOT NULL DEFAULT 30 CHECK (warranty_soon_days BETWEEN 0 AND 365),
    warranty_grace_percent integer NOT NULL DEFAULT 10 CHECK (warranty_grace_percent BETWEEN 0 AND 50),
    warranty_grace_days integer NOT NULL DEFAULT 30 CHECK (warranty_grace_days BETWEEN 0 AND 365),
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now()
);
INSERT INTO settings DEFAULT VALUES;

-- Every table keeps one column order: id, then version, then its own
-- columns (related ones together, notes last), then created_at, updated_at,
-- archived_at and deleted_at, whichever it has (TestColumnOrder). Postgres
-- only ever adds a column at the end, so reorder_columns rebuilds a table in
-- the order given, keeping its rows, ids, sequence values, defaults,
-- constraints and indexes under their names, and the foreign keys of other
-- tables pointing at it. A later migration that adds a column calls it
-- right after the ADD COLUMN.
--
-- It refuses (and changes nothing) when the list isn't exactly the table's
-- columns, or the table has something a rebuild would lose without a word:
-- triggers, rules or views, policies, inheritance, grants, comments, and so
-- on. Trash snapshots are jsonb, whose keys have no order, and restore by
-- column name, so they don't change; neither does any value or version.
-- The rows wait in an ordinary table, never a temporary one (Pitbox makes
-- no temporary tables: Postgres keeps a pg_temp schema pair for every
-- connection slot that ever made one).
-- +goose StatementBegin
CREATE FUNCTION reorder_columns(tbl regclass, cols text[]) RETURNS void
LANGUAGE plpgsql AS $$
DECLARE
    rel      pg_class;
    qname    text;
    scratch  text; -- where the rows wait while the table is rebuilt
    have     text[];
    list     text;
    problems text[] := '{}';
    defs     text[] := '{}';
    restore  text[] := '{}'; -- setval, constraints and indexes, in that order
    drops    text[] := '{}'; -- other tables' foreign keys to this one
    adds     text[] := '{}';
    stmt     text;
    r        record;
    last     bigint;
    called   boolean;
BEGIN
    SELECT * INTO rel FROM pg_class WHERE oid = tbl;
    qname := format('%I.%I', (SELECT nspname FROM pg_namespace WHERE oid = rel.relnamespace), rel.relname);
    scratch := format('%I.reorder_columns_rows', (SELECT nspname FROM pg_namespace WHERE oid = rel.relnamespace));
    EXECUTE format('LOCK TABLE %s IN ACCESS EXCLUSIVE MODE', qname);

    -- The list is the table's columns, each once.
    SELECT array_agg(attname::text ORDER BY attnum) INTO have
    FROM pg_attribute WHERE attrelid = tbl AND attnum > 0 AND NOT attisdropped;
    IF cols IS NULL OR array_position(cols, NULL) IS NOT NULL THEN
        problems := problems || 'the column list holds NULL'::text;
    END IF;
    SELECT string_agg(c, ', ' ORDER BY n) INTO list FROM unnest(have) WITH ORDINALITY AS u(c, n) WHERE NOT c = ANY(COALESCE(cols, '{}'));
    IF list IS NOT NULL THEN problems := problems || format('columns missing from the list: %s', list); END IF;
    SELECT string_agg(c, ', ' ORDER BY n) INTO list FROM unnest(cols) WITH ORDINALITY AS u(c, n) WHERE NOT c = ANY(have);
    IF list IS NOT NULL THEN problems := problems || format('no such columns: %s', list); END IF;
    SELECT string_agg(c, ', ' ORDER BY c) INTO list FROM (SELECT c FROM unnest(cols) AS u(c) GROUP BY c HAVING count(*) > 1) AS d;
    IF list IS NOT NULL THEN problems := problems || format('columns listed twice: %s', list); END IF;

    -- What a rebuild would lose or change.
    IF rel.relkind <> 'r' OR rel.relpersistence <> 'p' OR rel.reloftype <> 0 THEN
        problems := problems || 'not a plain table'::text;
    END IF;
    IF rel.relispartition OR EXISTS (SELECT 1 FROM pg_inherits WHERE inhrelid = tbl OR inhparent = tbl) THEN
        problems := problems || 'inheritance or partitions'::text;
    END IF;
    IF EXISTS (SELECT 1 FROM pg_trigger WHERE tgrelid = tbl AND NOT tgisinternal) THEN
        problems := problems || 'triggers'::text;
    END IF;
    IF EXISTS (SELECT 1 FROM pg_depend WHERE classid = 'pg_rewrite'::regclass AND refclassid = 'pg_class'::regclass AND refobjid = tbl) THEN
        problems := problems || 'rules or views'::text;
    END IF;
    IF rel.relrowsecurity OR EXISTS (SELECT 1 FROM pg_policy WHERE polrelid = tbl) THEN
        problems := problems || 'row security'::text;
    END IF;
    IF pg_get_userbyid(rel.relowner) <> current_user THEN
        problems := problems || format('owned by %s, not %s', pg_get_userbyid(rel.relowner), current_user);
    END IF;
    IF rel.relacl IS NOT NULL OR EXISTS (SELECT 1 FROM pg_attribute WHERE attrelid = tbl AND attacl IS NOT NULL) THEN
        problems := problems || 'grants'::text;
    END IF;
    IF rel.reloptions IS NOT NULL OR rel.relreplident <> 'd' THEN
        problems := problems || 'storage options or a replica identity'::text;
    END IF;
    IF EXISTS (SELECT 1 FROM pg_description
               WHERE (classoid = 'pg_class'::regclass AND objoid IN (SELECT tbl UNION SELECT indexrelid FROM pg_index WHERE indrelid = tbl))
                  OR (classoid = 'pg_constraint'::regclass AND objoid IN (SELECT oid FROM pg_constraint WHERE conrelid = tbl))) THEN
        problems := problems || 'comments'::text;
    END IF;
    IF EXISTS (SELECT 1 FROM pg_publication_rel WHERE prrelid = tbl)
       OR EXISTS (SELECT 1 FROM pg_statistic_ext WHERE stxrelid = tbl) THEN
        problems := problems || 'publications or extended statistics'::text;
    END IF;
    IF EXISTS (SELECT 1 FROM pg_attribute a JOIN pg_type t ON t.oid = a.atttypid
               WHERE a.attrelid = tbl AND a.attnum > 0 AND NOT a.attisdropped
                 AND (a.attgenerated <> '' OR a.attcollation <> t.typcollation)) THEN
        problems := problems || 'generated columns or column collations'::text;
    END IF;
    -- Sequences: only identity columns' own, under the name a new one gets,
    -- with the default options; a serial's sequence would go with the table.
    IF EXISTS (SELECT 1 FROM pg_depend d JOIN pg_class s ON s.oid = d.objid AND s.relkind = 'S'
               JOIN pg_sequence q ON q.seqrelid = s.oid
               JOIN pg_attribute a ON a.attrelid = tbl AND a.attnum = d.refobjsubid
               WHERE d.classid = 'pg_class'::regclass AND d.refclassid = 'pg_class'::regclass AND d.refobjid = tbl
                 AND (d.deptype <> 'i' OR s.relname <> format('%s_%s_seq', rel.relname, a.attname)
                      OR s.relnamespace <> rel.relnamespace OR q.seqtypid <> a.atttypid
                      OR q.seqstart <> 1 OR q.seqincrement <> 1 OR q.seqmin <> 1 OR q.seqcache <> 1 OR q.seqcycle)) THEN
        problems := problems || 'sequences other than identity columns'' own with default options'::text;
    END IF;
    IF to_regclass(scratch) IS NOT NULL THEN
        problems := problems || format('%s is in the way', scratch);
    END IF;
    IF cardinality(problems) > 0 THEN
        RAISE EXCEPTION 'reorder_columns(%) stopped, nothing was changed: %.', qname, array_to_string(problems, '; ');
    END IF;

    -- The columns in the new order, with their defaults, identity and NOT
    -- NULL (and its constraint name, since Postgres 18 names them).
    FOR r IN
        SELECT a.attname, format_type(a.atttypid, a.atttypmod) AS typ, a.attnotnull, a.attidentity,
               pg_get_expr(d.adbin, d.adrelid) AS def,
               (SELECT c.conname FROM pg_constraint c WHERE c.conrelid = tbl AND c.contype = 'n' AND c.conkey = ARRAY[a.attnum]) AS nn
        FROM unnest(cols) WITH ORDINALITY AS u(c, n)
        JOIN pg_attribute a ON a.attrelid = tbl AND a.attname = u.c
        LEFT JOIN pg_attrdef d ON d.adrelid = tbl AND d.adnum = a.attnum
        ORDER BY u.n
    LOOP
        defs := defs || concat_ws(' ', quote_ident(r.attname), r.typ,
            CASE r.attidentity WHEN 'a' THEN 'GENERATED ALWAYS AS IDENTITY' WHEN 'd' THEN 'GENERATED BY DEFAULT AS IDENTITY' END,
            'DEFAULT ' || r.def,
            CASE WHEN r.attnotnull THEN COALESCE('CONSTRAINT ' || quote_ident(r.nn) || ' ', '') || 'NOT NULL' END);
        IF r.attidentity <> '' THEN
            EXECUTE format('SELECT last_value, is_called FROM %s', pg_get_serial_sequence(qname, r.attname)) INTO last, called;
            restore := restore || format('SELECT setval(pg_get_serial_sequence(%L, %L), %s, %L)', qname, r.attname, last, called);
        END IF;
    END LOOP;
    SELECT string_agg(quote_ident(c), ', ' ORDER BY n) INTO list FROM unnest(cols) WITH ORDINALITY AS u(c, n);

    -- Its constraints (keys before the checks and foreign keys that may
    -- need them), then the indexes no constraint owns.
    FOR r IN
        SELECT conname, pg_get_constraintdef(oid) AS def FROM pg_constraint
        WHERE conrelid = tbl AND contype IN ('p', 'u', 'x', 'c', 'f')
        ORDER BY position(contype::text IN 'puxcf'), conname
    LOOP
        restore := restore || format('ALTER TABLE %s ADD CONSTRAINT %I %s', qname, r.conname, r.def);
    END LOOP;
    FOR r IN
        SELECT pg_get_indexdef(i.indexrelid) AS def FROM pg_index i
        WHERE i.indrelid = tbl
          AND NOT EXISTS (SELECT 1 FROM pg_constraint c WHERE c.conrelid = tbl AND c.conindid = i.indexrelid AND c.contype IN ('p', 'u', 'x'))
        ORDER BY i.indexrelid::regclass::text
    LOOP
        restore := restore || r.def;
    END LOOP;
    FOR r IN
        SELECT conrelid::regclass::text AS other, conname, pg_get_constraintdef(oid) AS def FROM pg_constraint
        WHERE confrelid = tbl AND conrelid <> tbl AND contype = 'f'
        ORDER BY conrelid::regclass::text, conname
    LOOP
        drops := drops || format('ALTER TABLE %s DROP CONSTRAINT %I', r.other, r.conname);
        adds := adds || format('ALTER TABLE %s ADD CONSTRAINT %I %s', r.other, r.conname, r.def);
    END LOOP;

    -- Rebuild. DROP TABLE without CASCADE fails on anything still depending
    -- on the table that the checks above didn't think of. The rows wait in
    -- an ordinary table, never a temporary one (Postgres keeps a pg_temp
    -- schema pair for every connection slot that ever made one); it is
    -- made and dropped in this transaction, so no other session sees it.
    EXECUTE format('CREATE TABLE %s AS SELECT * FROM %s', scratch, qname);
    FOREACH stmt IN ARRAY drops LOOP EXECUTE stmt; END LOOP;
    EXECUTE format('DROP TABLE %s', qname);
    EXECUTE format('CREATE TABLE %s (%s)', qname, array_to_string(defs, ', '));
    EXECUTE format('INSERT INTO %1$s (%2$s) OVERRIDING SYSTEM VALUE SELECT %2$s FROM %3$s', qname, list, scratch);
    FOREACH stmt IN ARRAY restore LOOP EXECUTE stmt; END LOOP;
    FOREACH stmt IN ARRAY adds LOOP EXECUTE stmt; END LOOP;
    EXECUTE format('DROP TABLE %s', scratch);
    EXECUTE format('ANALYZE %s', qname);
END
$$;
-- +goose StatementEnd

-- +goose Down
DROP FUNCTION reorder_columns(regclass, text[]);
DROP TABLE settings;
DROP TABLE form_submissions;
DROP TABLE trash;
DROP TABLE shopping_entries;
DROP TABLE stock_movements;
DROP TABLE service_records;
DROP TABLE service_kit_lines;
DROP TABLE service_kits;
DROP TABLE item_photos;
DROP TABLE item_vehicles;
DROP TABLE item_skus;
DROP TABLE items;
DROP TABLE vehicles;
