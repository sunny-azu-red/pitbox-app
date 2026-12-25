package db

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"io/fs"
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"

	"github.com/sunny-azu-red/pitbox-app/internal/config"
	"github.com/sunny-azu-red/pitbox-app/internal/stock"
)

// migrationDB opens a throwaway test_* schema with no migrations applied,
// and a goose provider for stepping through them. (internal/testdb
// migrates all the way, and it can't be imported from here.)
func migrationDB(t *testing.T) (*pgxpool.Pool, *goose.Provider) {
	t.Helper()
	dbCfg, err := config.LoadDB()
	if err != nil {
		t.Fatal(err)
	}
	if os.Getenv("DB_HOST") == "" {
		t.Skip("no database configured (set DB_* or create .env)")
	}
	buf := make([]byte, 6)
	_, _ = rand.Read(buf)
	dbCfg.Schema = "test_" + hex.EncodeToString(buf)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	pool, err := Open(ctx, dbCfg)
	if err != nil {
		t.Fatalf("open test database: %v", err)
	}
	t.Cleanup(func() {
		if err := DropSchema(context.Background(), pool, dbCfg.Schema); err != nil {
			t.Errorf("drop schema %s: %v", dbCfg.Schema, err)
		}
		pool.Close()
	})
	sqlDB := stdlib.OpenDBFromPool(pool)
	t.Cleanup(func() { sqlDB.Close() })
	sub, err := fs.Sub(migrations, "migrations")
	if err != nil {
		t.Fatal(err)
	}
	provider, err := goose.NewProvider(goose.DialectPostgres, sqlDB, sub)
	if err != nil {
		t.Fatal(err)
	}
	return pool, provider
}

// dump returns every row of every table, without the version column, in
// a stable order: equal dumps mean nothing else changed. A trash entry
// labelled except is left out.
func dump(t *testing.T, pool *pgxpool.Pool, except string) string {
	t.Helper()
	var b strings.Builder
	for _, table := range []string{"vehicles", "items", "item_skus", "item_vehicles", "item_photos", "service_kits",
		"service_kit_lines", "service_records", "stock_movements", "shopping_entries", "trash"} {
		where := "true"
		if table == "trash" {
			where = "t.label <> $1" // leaves out the snapshot taken between Up and Down
		}
		var rows string
		err := pool.QueryRow(context.Background(), `
			SELECT COALESCE(jsonb_agg(to_jsonb(t) - 'version' ORDER BY to_jsonb(t)::text), '[]')::text
			FROM `+table+` t WHERE `+where+` OR $1 = ''`, except).Scan(&rows)
		if err != nil {
			t.Fatal(err)
		}
		b.WriteString(table)
		b.WriteString(": ")
		b.WriteString(rows)
		b.WriteByte('\n')
	}
	return b.String()
}

// checkLedger fails if an item's quantity differs from its stock changes.
func checkLedger(t *testing.T, pool *pgxpool.Pool) {
	t.Helper()
	var off int
	err := pool.QueryRow(context.Background(), `
		SELECT count(*) FROM items i
		WHERE i.quantity <> COALESCE((SELECT sum(delta) FROM stock_movements m WHERE m.item_id = i.id), 0)`).Scan(&off)
	if err != nil || off != 0 {
		t.Fatalf("ledger: %d items off (%v)", off, err)
	}
}

// Every session Open makes is in UTC, whatever the server's default:
// nothing in SQL can then decide a day in the database's zone.
func TestOpenPinsTheSessionToUTC(t *testing.T) {
	pool, _ := migrationDB(t)
	ctx := context.Background()
	conns := make([]*pgxpool.Conn, 3) // more than one connection of the pool
	for i := range conns {
		c, err := pool.Acquire(ctx)
		if err != nil {
			t.Fatal(err)
		}
		conns[i] = c
		var tz string
		if err := c.QueryRow(ctx, `SHOW timezone`).Scan(&tz); err != nil || tz != "UTC" {
			t.Errorf("connection %d: timezone = %q, %v; want UTC", i, tz, err)
		}
	}
	for _, c := range conns {
		c.Release()
	}
}

// refused runs sql in a transaction that is rolled back, and returns its
// error.
func refused(t *testing.T, pool *pgxpool.Pool, sql string) error {
	t.Helper()
	ctx := context.Background()
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	_, err = tx.Exec(ctx, sql)
	return err
}

// amountColumns hold quantities in base units, at most two decimals.
var amountColumns = [][2]string{{"items", "quantity"}, {"items", "min_quantity"}, {"item_skus", "pack_size"},
	{"service_kit_lines", "quantity"}, {"stock_movements", "delta"}, {"shopping_entries", "quantity"}}

// The rules AGENTS.md leans on the database for, as the migrations leave
// it: amounts keep two decimals, no date column has a default (days are
// decided in Go), a service's parts point at it and can't lose it, a
// service without labour holds none, never 0, and the vehicle, kit, item
// and SKU rules the store and the schedules count on.
func TestSchemaInvariants(t *testing.T) {
	pool, provider := migrationDB(t)
	ctx := context.Background()
	if _, err := provider.Up(ctx); err != nil {
		t.Fatal(err)
	}
	for _, c := range amountColumns {
		var scale int
		if err := pool.QueryRow(ctx, `SELECT numeric_scale FROM information_schema.columns
			WHERE table_schema = current_schema() AND table_name = $1 AND column_name = $2`, c[0], c[1]).Scan(&scale); err != nil {
			t.Fatal(err)
		}
		if scale != 2 {
			t.Errorf("%s.%s keeps %d decimals, want 2", c[0], c[1], scale)
		}
	}
	var dated string
	if err := pool.QueryRow(ctx, `SELECT COALESCE(string_agg(table_name || '.' || column_name, ', ' ORDER BY 1), '')
		FROM information_schema.columns WHERE table_schema = current_schema() AND data_type = 'date' AND column_default IS NOT NULL`).Scan(&dated); err != nil {
		t.Fatal(err)
	}
	if dated != "" {
		t.Errorf("date columns with a default: %s (days are decided in Go)", dated)
	}

	if _, err := pool.Exec(ctx, `
		INSERT INTO vehicles (name, odometer, purchased_on, odometer_at_purchase) VALUES ('KTM 390', 0, '2020-01-01', 0);
		INSERT INTO items (name, quantity) VALUES ('15W50', 1000);
		INSERT INTO stock_movements (item_id, kind, delta, total_price, occurred_on) VALUES (1, 'bought', 2000, 39.80, '2026-04-20');
		INSERT INTO service_records (vehicle_id, performed_on, odometer, title) VALUES (1, '2026-05-01', 100, 'Oil service');
		INSERT INTO stock_movements (item_id, kind, delta, occurred_on, service_record_id) VALUES (1, 'service', -1000, '2026-05-01', 1);
	`); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ name, sql, want string }{
		{"service part without a service", `INSERT INTO stock_movements (item_id, kind, delta, occurred_on) VALUES (1, 'service', -1, '2026-05-01')`,
			"stock_movements_service_record_check"},
		{"service as another kind", `INSERT INTO stock_movements (item_id, kind, delta, occurred_on, service_record_id) VALUES (1, 'used', -1, '2026-05-01', 1)`,
			"stock_movements_service_record_check"},
		{"deleting a service with parts", `DELETE FROM service_records WHERE id = 1`, "stock_movements_service_record_id_fkey"},
		{"deleting its vehicle", `DELETE FROM vehicles WHERE id = 1`, "stock_movements_service_record_id_fkey"},
		{"labour 0", `UPDATE service_records SET labor_cost = 0`, "service_records_labor_cost_check"},
		{"a service without a reading", `UPDATE service_records SET odometer = NULL`, `null value in column "odometer"`},
		{"an unknown kit tier", `UPDATE service_records SET kit_tier = 'half'`, "service_records_kit_tier_check"},
		{"a second break-in of a kit on a vehicle", `
			INSERT INTO service_kits (vehicle_id, name, interval_distance) VALUES (1, 'Oil', 5000);
			INSERT INTO service_records (vehicle_id, kit_id, kit_tier, performed_on, odometer, title) VALUES
				(1, 1, 'break_in', '2026-05-02', 1000, 'Break-in'), (1, 1, 'break_in', '2026-05-03', 1100, 'Break-in')`,
			"service_records_one_break_in"},
		{"a vehicle without an odometer", `UPDATE vehicles SET odometer = NULL`, `null value in column "odometer"`},
		{"a vehicle without a purchase day", `UPDATE vehicles SET purchased_on = NULL`, `null value in column "purchased_on"`},
		{"a vehicle without a purchase reading", `UPDATE vehicles SET odometer_at_purchase = NULL`, `null value in column "odometer_at_purchase"`},
		{"bought above 0 without a registration", `UPDATE vehicles SET odometer_at_purchase = 5`, "vehicles_bought_new_at_0_check"},
		{"registered after the purchase", `UPDATE vehicles SET first_registered_on = '2021-01-01', odometer_at_purchase = 5`,
			"vehicles_first_registered_on_check"},
		{"a distance unit of miles", `UPDATE vehicles SET distance_unit = 'miles'`, "vehicles_distance_unit_check"},
		{"a VIN that isn't one", `UPDATE vehicles SET vin = 'SMP1'`, "vehicles_vin_check"},
		{"a VIN with an O", `UPDATE vehicles SET vin = 'SMPTEST01234567O9'`, "vehicles_vin_check"},
		{"a VIN another vehicle has", `
			UPDATE vehicles SET vin = 'SMPTEST0123456789';
			INSERT INTO vehicles (name, vin, odometer, purchased_on, odometer_at_purchase) VALUES ('Duke', 'SMPTEST0123456789', 0, '2020-01-01', 0)`,
			"vehicles_vin_key"},
		{"a halfway service without an interval", `INSERT INTO service_kits (vehicle_id, name, halfway) VALUES (1, 'Wash', true)`,
			"service_kits_halfway_needs_interval"},
		{"twenty inspections", `INSERT INTO service_kits (vehicle_id, name, interval_distance, inspections) VALUES (1, 'Filter', 210000, 20)`,
			"service_kits_inspections_check"},
		{"Break-in by without Break-in at", `INSERT INTO service_kits (vehicle_id, name, interval_distance, break_in_months) VALUES (1, 'Oil', 10000, 6)`,
			"service_kits_break_in_months_need_reading"},
		{"Break-in by at the kit's months", `INSERT INTO service_kits (vehicle_id, name, interval_distance, interval_months, break_in_at, break_in_months) VALUES (1, 'Oil', 10000, 12, 1000, 12)`,
			"service_kits_break_in_months_before_interval"},
		{"Break-in by of 0 months", `INSERT INTO service_kits (vehicle_id, name, interval_distance, break_in_at, break_in_months) VALUES (1, 'Oil', 10000, 1000, 0)`,
			"service_kits_break_in_months_check"},
		{"inspections and a halfway service", `INSERT INTO service_kits (vehicle_id, name, interval_distance, halfway, inspections) VALUES (1, 'Filter', 40000, true, 1)`,
			"service_kits_inspections_not_halfway"},
		{"inspections without an interval", `INSERT INTO service_kits (vehicle_id, name, inspections) VALUES (1, 'Filter', 1)`,
			"service_kits_inspections_need_interval"},
		{"inspections in uneven steps of the distance", `INSERT INTO service_kits (vehicle_id, name, interval_distance, inspections) VALUES (1, 'Filter', 50000, 2)`,
			"service_kits_inspections_whole_steps"},
		{"inspections in uneven steps of the time", `INSERT INTO service_kits (vehicle_id, name, interval_months, inspections) VALUES (1, 'Filter', 10, 3)`,
			"service_kits_inspections_whole_steps"},
		{"a unit it doesn't know", `UPDATE items SET unit = 'l'`, "items_unit_check"},
		{"shown in another unit's", `UPDATE items SET shown_in = 'qt'`, "items_shown_in_check"},
		{"a free-text entry shown in another unit's", `INSERT INTO shopping_entries (free_text, unit, shown_in) VALUES ('Rags', 'g', 'l')`,
			"shopping_entries_shown_in_check"},
		{"a pack unit without a pack", `INSERT INTO item_skus (item_id, code, pack_unit) VALUES (1, 'X1', 'l')`, "item_skus_pack_unit_check"},
	} {
		if err := refused(t, pool, tc.sql); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: %v, want %s to refuse it", tc.name, err, tc.want)
		}
	}
	// What the rules allow: two vehicles without a VIN, a used one with its
	// registration, a kit with a time only and a halfway service
	// (halfway through the time), kits with inspections in whole steps (19
	// of them, every year of 20) and a service logged as one, a break-in
	// with its own time, and US units shown in their larger ones.
	if _, err := pool.Exec(ctx, `
		INSERT INTO vehicles (name, odometer, first_registered_on, purchased_on, odometer_at_purchase, distance_unit) VALUES
			('Golf', 9000, '2019-05-01', '2020-01-01', 8000, 'mi');
		INSERT INTO service_kits (vehicle_id, name, interval_months, halfway) VALUES (1, 'Coolant', 48, true);
		INSERT INTO service_kits (vehicle_id, name, interval_distance, interval_months, inspections) VALUES (1, 'Air filter', 60000, 36, 2), (1, 'Cabin filter', NULL, 12, 3),
			(1, 'Rear coolant', NULL, 240, 19);
		INSERT INTO service_kits (vehicle_id, name, interval_distance, interval_months, break_in_at, break_in_months) VALUES (1, 'Oil', 10000, 12, 1000, 6);
		INSERT INTO service_records (vehicle_id, kit_id, kit_tier, performed_on, odometer, title) SELECT 1, id, 'inspection', '2026-05-04', 200, 'Air filter (Inspection)' FROM service_kits WHERE name = 'Air filter';
		INSERT INTO items (name, unit, shown_in) VALUES ('5W40', 'fl_oz', 'qt'), ('Grease', 'oz', 'lb'), ('Coolant', 'ml', 'l');
		INSERT INTO item_skus (item_id, code, pack_size, pack_unit) VALUES (2, 'M1', 160, 'qt');
		INSERT INTO shopping_entries (free_text, unit, shown_in) VALUES ('Degreaser', 'ml', NULL)`); err != nil {
		t.Errorf("what the rules allow was refused: %v", err)
	}
	var rows int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM settings`).Scan(&rows); err != nil || rows != 1 {
		t.Errorf("settings: %d rows (%v), want the one", rows, err)
	}
}

// Migrate reports the migrations it ran, which main logs: every file on an
// empty schema, then none, at the same version.
func TestMigrateReportsApplied(t *testing.T) {
	pool, _ := migrationDB(t)
	ctx := context.Background()
	entries, err := fs.ReadDir(migrations, "migrations")
	if err != nil {
		t.Fatal(err)
	}
	var files []string
	for _, e := range entries {
		files = append(files, e.Name())
	}
	last, err := strconv.ParseInt(strings.SplitN(files[len(files)-1], "_", 2)[0], 10, 64)
	if err != nil {
		t.Fatal(err)
	}

	applied, version, err := Migrate(ctx, pool)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, a := range applied {
		got = append(got, a.File)
	}
	if !slices.Equal(got, files) || version != last {
		t.Errorf("first run: applied %v at version %d, want %v at %d", got, version, files, last)
	}

	applied, version, err = Migrate(ctx, pool)
	if err != nil {
		t.Fatal(err)
	}
	if len(applied) != 0 || version != last {
		t.Errorf("second run: applied %v at version %d, want none at %d", applied, version, last)
	}
}

// Down takes everything away, the function too, and Up builds the same
// schema again: the migrations' Down sections work.
func TestMigrationsDownUp(t *testing.T) {
	pool, provider := migrationDB(t)
	ctx := context.Background()
	if _, err := provider.Up(ctx); err != nil {
		t.Fatal(err)
	}
	before := schemaShape(t, pool)
	order := columnOrder(t, pool)
	if _, err := provider.DownTo(ctx, 0); err != nil {
		t.Fatal(err)
	}
	var left string
	if err := pool.QueryRow(ctx, `
		SELECT COALESCE(string_agg(name, ', ' ORDER BY name), '') FROM (
			SELECT relname::text AS name FROM pg_class WHERE relnamespace = current_schema()::regnamespace AND relname NOT LIKE 'goose_db_version%'
			UNION ALL SELECT proname::text FROM pg_proc WHERE pronamespace = current_schema()::regnamespace) s`).Scan(&left); err != nil {
		t.Fatal(err)
	}
	if left != "" {
		t.Errorf("after Down: left %s", left)
	}
	if _, err := provider.Up(ctx); err != nil {
		t.Fatal(err)
	}
	if got := schemaShape(t, pool); got != before {
		t.Errorf("after Down and Up: the schema differs:\n%s", lineDiff(got, before))
	}
	if got := columnOrder(t, pool); !mapsEqual(got, order) {
		t.Errorf("after Down and Up: columns = %v, want %v", got, order)
	}
}

// 00003 renames the intermediate service Halfway in the data too: the
// columns, the kind, the titles the app gave, and the trash's snapshots,
// which still restore (restoring inserts a snapshot's own keys). Its Down
// puts every row back as it was.
func TestHalfwayMigration(t *testing.T) {
	pool, provider := migrationDB(t)
	ctx := context.Background()
	if _, err := provider.UpTo(ctx, 2); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `
		INSERT INTO vehicles (name, odometer, purchased_on, odometer_at_purchase) VALUES ('KTM 390', 12000, '2024-03-01', 0);
		INSERT INTO items (name, unit, quantity) VALUES ('15W50', 'ml', 0);
		INSERT INTO service_kits (vehicle_id, name, interval_distance, interval_months, intermediate) VALUES
			(1, 'Oil Service', 7500, 12, true), (1, 'Old oil', 7500, 12, true);
		INSERT INTO service_kit_lines (kit_id, item_id, quantity, intermediate) VALUES (1, 1, 1700, false), (1, 1, 1000, true), (2, 1, 900, true);
		INSERT INTO service_records (vehicle_id, kit_id, kit_tier, performed_on, odometer, title) VALUES
			(1, 1, 'intermediate', '2026-05-01', 7500, 'Oil Service (Intermediate)'),
			(1, 1, 'full', '2026-06-01', 9000, 'Notes (Intermediate)'),
			(1, 1, 'intermediate', '2026-07-01', 11000, 'Oil change'),
			(1, 1, 'intermediate', '2026-08-01', 11500, 'Oil Service (Intermediate)');
		INSERT INTO trash (kind, label, payload) SELECT 'kit', 'Kit: Old oil · KTM 390', jsonb_build_object(
			'service_kits', (SELECT jsonb_agg(to_jsonb(k)) FROM service_kits k WHERE id = 2),
			'service_kit_lines', (SELECT jsonb_agg(to_jsonb(l)) FROM service_kit_lines l WHERE kit_id = 2));
		INSERT INTO trash (kind, label, payload) SELECT 'service', 'Service: Oil Service (Intermediate) · KTM 390 · 1 Aug 2026', jsonb_build_object(
			'service_records', (SELECT jsonb_agg(to_jsonb(s)) FROM service_records s WHERE id = 4), 'stock_movements', '[]'::jsonb);
		DELETE FROM service_records WHERE id = 4;
		DELETE FROM service_kit_lines WHERE kit_id = 2;
		DELETE FROM service_kits WHERE id = 2;`); err != nil {
		t.Fatal(err)
	}
	before := dump(t, pool, "")
	if _, err := provider.UpTo(ctx, 3); err != nil {
		t.Fatal(err)
	}
	var got string
	if err := pool.QueryRow(ctx, `
		SELECT (SELECT string_agg(halfway::text, ',' ORDER BY id) FROM service_kits) || ' | ' ||
		       (SELECT string_agg(halfway::text, ',' ORDER BY id) FROM service_kit_lines) || ' | ' ||
		       (SELECT string_agg(kit_tier || ' ' || title, ', ' ORDER BY id) FROM service_records) || ' | ' ||
		       (SELECT string_agg(label, ', ' ORDER BY id) FROM trash)`).Scan(&got); err != nil {
		t.Fatal(err)
	}
	if want := "true | false,true | halfway Oil Service (Halfway), full Notes (Intermediate), halfway Oil change | " +
		"Kit: Old oil · KTM 390, Service: Oil Service (Halfway) · KTM 390 · 1 Aug 2026"; got != want {
		t.Errorf("after 00003:\n got %s\nwant %s", got, want)
	}
	// Undo, as store.restoreRows does it: the snapshot's keys are the columns.
	for _, table := range []string{"service_kits", "service_kit_lines", "service_records"} {
		var cols, fields string
		if err := pool.QueryRow(ctx, `SELECT string_agg(c, ', '), string_agg('r.' || c, ', ') FROM (
			SELECT DISTINCT quote_ident(k) AS c FROM trash, jsonb_array_elements(payload -> $1) e, jsonb_object_keys(e) k) s`,
			table).Scan(&cols, &fields); err != nil {
			t.Fatal(err)
		}
		if _, err := pool.Exec(ctx, `INSERT INTO `+table+` (`+cols+`) OVERRIDING SYSTEM VALUE
			SELECT `+fields+` FROM trash t, jsonb_populate_recordset(NULL::`+table+`, t.payload -> $1) r WHERE t.payload ? $1`, table); err != nil {
			t.Errorf("restoring %s from the trash: %v", table, err)
		}
	}
	if err := pool.QueryRow(ctx, `
		SELECT (SELECT string_agg(name || ' ' || halfway::text, ', ' ORDER BY id) FROM service_kits) || ' | ' ||
		       (SELECT kit_tier || ' ' || title FROM service_records WHERE id = 4)`).Scan(&got); err != nil {
		t.Fatal(err)
	}
	if want := "Oil Service true, Old oil true | halfway Oil Service (Halfway)"; got != want {
		t.Errorf("restored after 00003: %s, want %s", got, want)
	}
	if _, err := pool.Exec(ctx, `DELETE FROM service_records WHERE id = 4; DELETE FROM service_kit_lines WHERE kit_id = 2; DELETE FROM service_kits WHERE id = 2`); err != nil {
		t.Fatal(err)
	}
	if _, err := provider.DownTo(ctx, 2); err != nil {
		t.Fatal(err)
	}
	if after := dump(t, pool, ""); after != before {
		t.Errorf("after 00003's Down:\n%s", lineDiff(after, before))
	}
}

// 00004's Down takes the workshop out of the trash's services, so Undo
// (store.restoreRows: the snapshot's keys are the columns) still brings
// back a service deleted while it was there.
func TestWorkshopMigrationDown(t *testing.T) {
	pool, provider := migrationDB(t)
	ctx := context.Background()
	if _, err := provider.UpTo(ctx, 4); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `
		INSERT INTO vehicles (name, odometer, purchased_on, odometer_at_purchase) VALUES ('KTM 390', 12000, '2024-03-01', 0);
		INSERT INTO service_records (vehicle_id, performed_on, odometer, workshop, title) VALUES
			(1, '2026-05-01', 7500, 'Moto24', 'Oil change'), (1, '2026-06-01', 8000, '', 'Chain');
		INSERT INTO trash (kind, label, payload) SELECT 'service', 'Service: Oil change · KTM 390 · 1 May 2026', jsonb_build_object(
			'service_records', (SELECT jsonb_agg(to_jsonb(s)) FROM service_records s WHERE id = 1), 'stock_movements', '[]'::jsonb);
		INSERT INTO trash (kind, label, payload) VALUES ('item', 'Item: Oil', '{"items": [{"id": 9, "name": "Oil"}]}');
		DELETE FROM service_records WHERE id = 1;`); err != nil {
		t.Fatal(err)
	}
	if _, err := provider.DownTo(ctx, 3); err != nil {
		t.Fatal(err)
	}
	var keys, item string
	if err := pool.QueryRow(ctx, `SELECT (SELECT string_agg(k, ',' ORDER BY k) FROM trash, jsonb_array_elements(payload -> 'service_records') r, jsonb_object_keys(r) k),
		(SELECT payload::text FROM trash WHERE kind = 'item')`).Scan(&keys, &item); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(keys, "workshop") || !strings.Contains(keys, "title") {
		t.Errorf("the snapshot's service has %s, want its columns without workshop", keys)
	}
	if item != `{"items": [{"id": 9, "name": "Oil"}]}` {
		t.Errorf("another entry changed: %s", item)
	}
	// Undo, as store.restoreRows does it.
	var cols, fields string
	if err := pool.QueryRow(ctx, `SELECT string_agg(c, ', '), string_agg('r.' || c, ', ') FROM (
		SELECT DISTINCT quote_ident(k) AS c FROM trash, jsonb_array_elements(payload -> 'service_records') e, jsonb_object_keys(e) k) s`).Scan(&cols, &fields); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO service_records (`+cols+`) OVERRIDING SYSTEM VALUE
		SELECT `+fields+` FROM trash t, jsonb_populate_recordset(NULL::service_records, t.payload -> 'service_records') r WHERE t.payload ? 'service_records'`); err != nil {
		t.Errorf("restoring the service after 00004's Down: %v", err)
	}
	// Up again: every service has a workshop, '' for the ones from before.
	if _, err := provider.UpTo(ctx, 4); err != nil {
		t.Fatal(err)
	}
	var got string
	if err := pool.QueryRow(ctx, `SELECT string_agg(title || ' ' || quote_literal(workshop), ', ' ORDER BY id) FROM service_records`).Scan(&got); err != nil {
		t.Fatal(err)
	}
	if want := "Oil change '', Chain ''"; got != want {
		t.Errorf("after Up again: %s, want %s", got, want)
	}
}

// 00005 adds "Engine & Drivetrain" to the settings' categories only where
// they still are the old defaults, bumping the version (so a Settings form
// opened before can't post the old list back); a list the user changed
// keeps its own, and Down takes the category back out of the defaults.
func TestEngineCategoryMigration(t *testing.T) {
	pool, provider := migrationDB(t)
	ctx := context.Background()
	read := func() (version int, cats string) {
		t.Helper()
		if err := pool.QueryRow(ctx, `SELECT version, array_to_string(categories, '|') FROM settings WHERE id = 1`).Scan(&version, &cats); err != nil {
			t.Fatal(err)
		}
		return version, cats
	}
	const old = "Oil & Fluids|Filters|Brakes|Gaskets & O-Rings|Chain & Sprockets|Electrical|Tyres & Wheels|Cleaning & Care|" +
		"Hardware|Tools|Maintenance Kits|Bearings & Seals|Controls & Cables|Suspension"
	const added = old + "|Engine & Drivetrain"

	// At the defaults: the category added, the version bumped.
	if _, err := provider.UpTo(ctx, 4); err != nil {
		t.Fatal(err)
	}
	if v, cats := read(); v != 1 || cats != old {
		t.Fatalf("before 00005: version %d, %s", v, cats)
	}
	if _, err := provider.UpTo(ctx, 5); err != nil {
		t.Fatal(err)
	}
	if v, cats := read(); v != 2 || cats != added {
		t.Errorf("after 00005: version %d, %s; want 2, %s", v, cats, added)
	}
	// Down: back to the old defaults.
	if _, err := provider.DownTo(ctx, 4); err != nil {
		t.Fatal(err)
	}
	if v, cats := read(); v != 3 || cats != old {
		t.Errorf("after 00005's Down: version %d, %s; want 3, %s", v, cats, old)
	}

	// A list the user changed, the category in it already or not: kept.
	for _, mine := range []string{"Lubricants|Fasteners", "Engine & Drivetrain|" + old, old + "|Engine & Drivetrain|Tyres"} {
		if _, err := pool.Exec(ctx, `UPDATE settings SET categories = string_to_array($1, '|'), version = 7 WHERE id = 1`, mine); err != nil {
			t.Fatal(err)
		}
		if _, err := provider.UpTo(ctx, 5); err != nil {
			t.Fatal(err)
		}
		if v, cats := read(); v != 7 || cats != mine {
			t.Errorf("%s after 00005: version %d, %s", mine, v, cats)
		}
		if _, err := provider.DownTo(ctx, 4); err != nil {
			t.Fatal(err)
		}
		if v, cats := read(); v != 7 || cats != mine {
			t.Errorf("%s after 00005's Down: version %d, %s", mine, v, cats)
		}
	}
	var def string
	if err := pool.QueryRow(ctx, `SELECT column_default FROM information_schema.columns
		WHERE table_schema = current_schema() AND table_name = 'settings' AND column_name = 'categories'`).Scan(&def); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(def, "Engine") {
		t.Errorf("the default after Down: %s", def)
	}
}

// 00006–00008: up to 19 inspections, Break-in by and the Grace cap. Each
// keeps what is saved, and each Down refuses what it would lose rather than
// change it.
func TestMigrationsBreakInBy(t *testing.T) {
	pool, provider := migrationDB(t)
	ctx := context.Background()
	if _, err := provider.UpTo(ctx, 5); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `
		INSERT INTO vehicles (name, odometer, purchased_on, odometer_at_purchase) VALUES ('Duke', 500, '2026-03-01', 0);
		INSERT INTO service_kits (vehicle_id, name, interval_distance, interval_months, break_in_at) VALUES (1, 'Oil', 10000, 12, 1000);
		UPDATE settings SET warranty_grace_days = 21, version = 4 WHERE id = 1`); err != nil {
		t.Fatal(err)
	}
	if _, err := provider.UpTo(ctx, 8); err != nil {
		t.Fatal(err)
	}
	var days, version int
	var by *int
	if err := pool.QueryRow(ctx, `SELECT warranty_grace_cap_days, version FROM settings WHERE id = 1`).Scan(&days, &version); err != nil {
		t.Fatal(err)
	}
	if days != 21 || version != 5 {
		t.Errorf("after 00008: Grace cap %d, version %d; want 21, 5 (an open Settings form is stale)", days, version)
	}
	if err := pool.QueryRow(ctx, `SELECT break_in_months FROM service_kits WHERE name = 'Oil'`).Scan(&by); err != nil || by != nil {
		t.Errorf("after 00007: Break-in by %v (%v), want empty: the kit's months, as before", by, err)
	}
	if _, err := pool.Exec(ctx, `
		UPDATE service_kits SET break_in_months = 6 WHERE name = 'Oil';
		INSERT INTO service_kits (vehicle_id, name, interval_months, inspections) VALUES (1, 'Coolant', 240, 19)`); err != nil {
		t.Fatal(err)
	}

	// The Downs refuse while a kit uses what they take away.
	if _, err := provider.DownTo(ctx, 7); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `SELECT warranty_grace_days FROM settings WHERE id = 1`).Scan(&days); err != nil || days != 21 {
		t.Errorf("after 00008's Down: Grace %d (%v), want 21", days, err)
	}
	if _, err := provider.DownTo(ctx, 6); err == nil || !strings.Contains(err.Error(), "Break-in by") {
		t.Errorf("00007's Down with a Break-in by: %v, want it refused", err)
	}
	if _, err := pool.Exec(ctx, `UPDATE service_kits SET break_in_months = NULL`); err != nil {
		t.Fatal(err)
	}
	if _, err := provider.DownTo(ctx, 6); err != nil {
		t.Fatal(err)
	}
	if _, err := provider.DownTo(ctx, 5); err == nil || !strings.Contains(err.Error(), "more than 3 inspections") {
		t.Errorf("00006's Down with 19 inspections: %v, want it refused", err)
	}
	if _, err := pool.Exec(ctx, `UPDATE service_kits SET interval_months = 48, inspections = 3 WHERE name = 'Coolant'`); err != nil {
		t.Fatal(err)
	}
	if _, err := provider.DownTo(ctx, 5); err != nil {
		t.Fatal(err)
	}
}

// 00009: “Months” up to starts at what the app did, months to nearly two
// years; the version moves on, so a Settings form opened before is stale.
func TestMonthsUpToMigration(t *testing.T) {
	pool, provider := migrationDB(t)
	ctx := context.Background()
	if _, err := provider.UpTo(ctx, 8); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `UPDATE settings SET days_ago = 14, dashboard_recent = 5, version = 4 WHERE id = 1`); err != nil {
		t.Fatal(err)
	}
	if _, err := provider.UpTo(ctx, 9); err != nil {
		t.Fatal(err)
	}
	var days, months, recent, version int
	if err := pool.QueryRow(ctx, `SELECT days_ago, months_up_to, dashboard_recent, version FROM settings WHERE id = 1`).Scan(&days, &months, &recent, &version); err != nil {
		t.Fatal(err)
	}
	if days != 14 || months != 23 || recent != 5 || version != 5 {
		t.Errorf("after 00009: days %d, months %d, recent %d, version %d; want 14, 23, 5, 5", days, months, recent, version)
	}
	for _, n := range []int{10, 241} {
		if _, err := pool.Exec(ctx, `UPDATE settings SET months_up_to = $1`, n); err == nil {
			t.Errorf("months_up_to %d was taken", n)
		}
	}
	if _, err := provider.DownTo(ctx, 8); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `SELECT days_ago, dashboard_recent, version FROM settings WHERE id = 1`).Scan(&days, &recent, &version); err != nil {
		t.Fatal(err)
	}
	if days != 14 || recent != 5 || version != 6 {
		t.Errorf("after 00009's Down: days %d, recent %d, version %d; want 14, 5, 6", days, recent, version)
	}
}

// 00010 says once what an entry is short for, on the list and in the
// trash, as stock.ShortNote does since; and a purchase ticked off the list
// is named after the list in the trash.
func TestShortNotesMigration(t *testing.T) {
	pool, provider := migrationDB(t)
	ctx := context.Background()
	if _, err := provider.UpTo(ctx, 9); err != nil {
		t.Fatal(err)
	}
	// Notes as the app wrote them until then, one reason for each kit, and
	// what they become.
	notes := []struct{ was, want string }{
		{"", ""},
		{"sintered", "sintered"},
		{"Short for the Oil Service kit", "Short for the Oil Service kit"},
		{"two per box; from Moto24", "two per box; from Moto24"},
		{"Short for the Oil Service kit; Short for the Winter kit", "Short for the Oil Service and Winter kits"},
		{"Below the minimum of 2 pcs; Short for the Oil Service kit; Short for the Coolant kit; Short for the Brakes kit", "Below the minimum of 2 pcs; Short for the Oil Service, Coolant and Brakes kits"},
		{"sintered; Short for the Oil Service kit; from Moto24; Short for the Coolant kit", "sintered; Short for the Oil Service and Coolant kits; from Moto24"},
		{"Short for the Oil Service kit; Short for the Oil change service; Short for the Coolant kit; Short for the Brake Service", "Short for the Oil Service and Coolant kits; Short for the Oil change and Brake services"},
		{"Short for the Oil Service kit; Short for the oil service kit", "Short for the Oil Service kit"},
		{"Short for a kit; Short for the trip", "Short for a kit; Short for the trip"},
	}
	for i, n := range notes {
		if _, err := pool.Exec(ctx, `INSERT INTO shopping_entries (free_text, note) VALUES ($1, $2)`, strconv.Itoa(i), n.was); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := pool.Exec(ctx, `
		INSERT INTO trash (kind, label, payload)
		SELECT 'shopping', 'Shopping list: all', jsonb_build_object('shopping_entries', jsonb_agg(to_jsonb(e) ORDER BY id)) FROM shopping_entries e
		UNION ALL SELECT 'bought', 'Bought: Chain lube', jsonb_build_object('movement_id', 7, 'shopping_entries', jsonb_build_array(
			jsonb_build_object('id', 99, 'note', 'Short for the Oil Service kit; Short for the Coolant kit')))
		UNION ALL SELECT 'movement', 'Bought: Chain lube (+2 pcs, 3 Jan 2027)', '{"stock_movements": []}'`); err != nil {
		t.Fatal(err)
	}
	if _, err := provider.UpTo(ctx, 10); err != nil {
		t.Fatal(err)
	}
	for i, n := range notes {
		want, wantVersion := n.want, 1
		if want != n.was {
			wantVersion = 2
		}
		// The app joins them with a dot since 00011.
		dots := strings.NewReplacer("; ", stock.NoteSep)
		if tidied := stock.TidyShortNotes(dots.Replace(n.was), nil); tidied != dots.Replace(want) {
			t.Errorf("stock.TidyShortNotes(%q) = %q, want what the migration makes, %q", n.was, tidied, want)
		}
		var got, kept string
		var version int
		if err := pool.QueryRow(ctx, `
			SELECT e.note, e.version, t.payload->'shopping_entries'->($1::int)->>'note'
			FROM shopping_entries e, trash t WHERE e.free_text = $1::int::text AND t.kind = 'shopping'`, i).Scan(&got, &version, &kept); err != nil {
			t.Fatal(err)
		}
		if got != want || kept != want || version != wantVersion {
			t.Errorf("%q\n  on the list %q (version %d)\n in the trash %q\n        want %q (version %d)", n.was, got, version, kept, want, wantVersion)
		}
	}
	labels := func() string {
		var s string
		if err := pool.QueryRow(ctx, `SELECT string_agg(label || ' ' || COALESCE(payload->'shopping_entries'->0->>'note', '-'), ' | ' ORDER BY id) FROM trash WHERE kind <> 'shopping'`).Scan(&s); err != nil {
			t.Fatal(err)
		}
		return s
	}
	const purchase = " | Bought: Chain lube (+2 pcs, 3 Jan 2027) -"
	if got, want := labels(), "Shopping list: Chain lube (bought) Short for the Oil Service and Coolant kits"+purchase; got != want {
		t.Errorf("the trash = %q, want %q", got, want)
	}
	if _, err := provider.DownTo(ctx, 9); err != nil {
		t.Fatal(err)
	}
	if got, want := labels(), "Bought: Chain lube Short for the Oil Service and Coolant kits"+purchase; got != want {
		t.Errorf("after Down the trash = %q, want %q", got, want)
	}
}

// 00011 joins an entry's reasons with a dot, on the list and in the trash,
// as stock.NoteSep does since, and leaves a semicolon of the user's own.
func TestNoteDotsMigration(t *testing.T) {
	pool, provider := migrationDB(t)
	ctx := context.Background()
	if _, err := provider.UpTo(ctx, 10); err != nil {
		t.Fatal(err)
	}
	notes := []struct{ was, want string }{
		{"", ""},
		{"sintered", "sintered"},
		{"two per box; from Moto24", "two per box; from Moto24"},
		{"Below the minimum of 2 pcs; Short for the Oil Service kit", "Below the minimum of 2 pcs · Short for the Oil Service kit"},
		{"two per box; from Moto24; Below the minimum of 2 pcs; the red ones", "two per box; from Moto24 · Below the minimum of 2 pcs · the red ones"},
		{"Short for the Oil and Coolant kits; Short for the Brake Service", "Short for the Oil and Coolant kits · Short for the Brake Service"},
		{"Short for a kit; Short for the trip; ask first", "Short for a kit · Short for the trip; ask first"},
		{"Short for the Pads; front kit", "Short for the Pads; front kit"}, // a kit's own semicolon
	}
	for i, n := range notes {
		if _, err := pool.Exec(ctx, `INSERT INTO shopping_entries (free_text, note) VALUES ($1, $2)`, strconv.Itoa(i), n.was); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := pool.Exec(ctx, `
		INSERT INTO trash (kind, label, payload)
		SELECT 'shopping', 'Shopping list: all', jsonb_build_object('shopping_entries', jsonb_agg(to_jsonb(e) ORDER BY id)) FROM shopping_entries e
		UNION ALL SELECT 'movement', 'Bought: Chain lube (+2 pcs, 3 Jan 2027)', '{"stock_movements": []}'`); err != nil {
		t.Fatal(err)
	}
	if _, err := provider.UpTo(ctx, 11); err != nil {
		t.Fatal(err)
	}
	for i, n := range notes {
		wantVersion := 1
		if n.want != n.was {
			wantVersion = 2
		}
		var got, kept string
		var version int
		if err := pool.QueryRow(ctx, `
			SELECT e.note, e.version, t.payload->'shopping_entries'->($1::int)->>'note'
			FROM shopping_entries e, trash t WHERE e.free_text = $1::int::text AND t.kind = 'shopping'`, i).Scan(&got, &version, &kept); err != nil {
			t.Fatal(err)
		}
		if got != n.want || kept != n.want || version != wantVersion {
			t.Errorf("%q\n  on the list %q (version %d)\n in the trash %q\n        want %q (version %d)", n.was, got, version, kept, n.want, wantVersion)
		}
	}
	if _, err := provider.DownTo(ctx, 10); err != nil {
		t.Fatal(err)
	}
}

// 00012 gives the notes of a stock row's − and + their new words, on the
// items and in the trash, and leaves what the user wrote.
func TestQuickNotesMigration(t *testing.T) {
	pool, provider := migrationDB(t)
	ctx := context.Background()
	if _, err := provider.UpTo(ctx, 11); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO items (name, unit, quantity) VALUES ('Chain lube', 'piece', 10)`); err != nil {
		t.Fatal(err)
	}
	notes := []struct {
		kind, was string
		delta     int
		want      string
	}{
		{"used", "Quick adjust", -1, "Quick −"},
		{"adjusted", "Quick adjust", 1, "Quick +"},
		{"adjusted", "Quick adjust", -1, "Quick −"}, // turned round on its edit form
		{"bought", "Quick adjust", 1, "Quick adjust"},
		{"adjusted", "Quick adjust, twice", 1, "Quick adjust, twice"},
		{"used", "", -1, ""},
	}
	for _, n := range notes {
		if _, err := pool.Exec(ctx, `INSERT INTO stock_movements (item_id, kind, delta, note, occurred_on) VALUES (1, $1, $2, $3, '2027-01-03')`, n.kind, n.delta, n.was); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := pool.Exec(ctx, `
		INSERT INTO trash (kind, label, payload)
		SELECT 'movement', 'All', jsonb_build_object('item_id', 1, 'stock_movements', jsonb_agg(to_jsonb(m) ORDER BY id)) FROM stock_movements m
		UNION ALL SELECT 'shopping', 'None', '{"shopping_entries": []}'`); err != nil {
		t.Fatal(err)
	}
	if _, err := provider.UpTo(ctx, 12); err != nil {
		t.Fatal(err)
	}
	for i, n := range notes {
		wantVersion := 1
		if n.want != n.was {
			wantVersion = 2
		}
		var got, kept string
		var version int
		if err := pool.QueryRow(ctx, `
			SELECT m.note, m.version, t.payload->'stock_movements'->($1::int)->>'note'
			FROM stock_movements m, trash t WHERE m.id = $1::int + 1 AND t.kind = 'movement'`, i).Scan(&got, &version, &kept); err != nil {
			t.Fatal(err)
		}
		if got != n.want || kept != n.want || version != wantVersion {
			t.Errorf("%s %+d %q: %q (version %d), in the trash %q, want %q (version %d)", n.kind, n.delta, n.was, got, version, kept, n.want, wantVersion)
		}
	}
	if _, err := provider.DownTo(ctx, 11); err != nil {
		t.Fatal(err)
	}
}

// 00013 takes a number of rows that was the old default to the new one and
// keeps any other, under the dashboard's and the item page's new names.
func TestRowsPerPageMigration(t *testing.T) {
	pool, provider := migrationDB(t)
	ctx := context.Background()
	if _, err := provider.UpTo(ctx, 12); err != nil {
		t.Fatal(err)
	}
	rows := func(dashboard, item string) (got [5]int) {
		t.Helper()
		if err := pool.QueryRow(ctx, `SELECT `+dashboard+`, `+item+`, services_page_size, activity_page_size, version FROM settings`).Scan(&got[0], &got[1], &got[2], &got[3], &got[4]); err != nil {
			t.Fatal(err)
		}
		return got
	}
	before := func() [5]int { return rows("dashboard_recent", "item_history") }
	after := func() [5]int { return rows("dashboard_rows", "item_page_size") }
	up := func() {
		t.Helper()
		if _, err := provider.UpTo(ctx, 13); err != nil {
			t.Fatal(err)
		}
	}
	down := func() {
		t.Helper()
		if _, err := provider.DownTo(ctx, 12); err != nil {
			t.Fatal(err)
		}
	}
	// The table's columns, their order and defaults, and its constraints.
	shape := func() (s string) {
		t.Helper()
		if err := pool.QueryRow(ctx, `SELECT (SELECT string_agg(column_name || ' ' || COALESCE(column_default, ''), ', ' ORDER BY ordinal_position)
				FROM information_schema.columns WHERE table_schema = current_schema() AND table_name = 'settings')
			|| (SELECT string_agg(conname || ' ' || pg_get_constraintdef(oid), ', ' ORDER BY conname) FROM pg_constraint WHERE conrelid = 'settings'::regclass)`).Scan(&s); err != nil {
			t.Fatal(err)
		}
		return s
	}
	v, was := before()[4], shape()
	up()
	if got, want := after(), [5]int{6, 25, 25, 50, v + 1}; got != want {
		t.Errorf("the defaults: %v, want %v", got, want)
	}
	var old int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM pg_constraint WHERE conrelid = 'settings'::regclass
		AND conname ~ 'item_history|dashboard_recent|vehicle_services'`).Scan(&old); err != nil || old != 0 {
		t.Errorf("%d constraints keep an old name, %v", old, err)
	}
	for _, refused := range []string{"item_page_size = 9", "dashboard_rows = 0", "dashboard_rows = 51"} {
		if _, err := pool.Exec(ctx, `UPDATE settings SET `+refused); err == nil {
			t.Errorf("%s was taken", refused)
		}
	}
	down()
	if got, want := before(), [5]int{8, 100, 100, 200, v + 2}; got != want {
		t.Errorf("back: %v, want %v", got, want)
	}
	if got := shape(); got != was {
		t.Errorf("the table went back to\n%s\nwant\n%s", got, was)
	}
	if _, err := pool.Exec(ctx, `UPDATE settings SET dashboard_recent = 12, item_history = 40, services_page_size = 200, activity_page_size = 100`); err != nil {
		t.Fatal(err)
	}
	up()
	if got, want := after(), [5]int{12, 40, 200, 100, v + 3}; got != want {
		t.Errorf("the user's own: %v, want %v", got, want)
	}
	down()
	if got, want := before(), [5]int{12, 40, 200, 100, v + 4}; got != want {
		t.Errorf("the user's own, back: %v, want %v", got, want)
	}
}
