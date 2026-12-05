package db

import (
	"context"
	"io/fs"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
)

// Temporary, with squash.go: delete both together.

// preSquash makes a migrated test schema look like one the 19 migrations
// before the squash built: their versions in the record, and the old
// built-in categories as the default. (The schema is otherwise the same:
// the squash was checked against the old files and a copy of the real
// data's.)
func preSquash(t *testing.T, pool *pgxpool.Pool, through int) {
	t.Helper()
	ctx := context.Background()
	if _, err := pool.Exec(ctx, `INSERT INTO goose_db_version (version_id, is_applied) SELECT v, true FROM generate_series(2, $1::int) v`, through); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `ALTER TABLE settings ALTER COLUMN categories SET DEFAULT ARRAY['Oil & Fluids', 'Filters', 'Brakes',
		'Gaskets & O-Rings', 'Chain & Sprockets', 'Electrical', 'Tyres', 'Cleaning & Care', 'Hardware', 'Tools',
		'Maintenance Kits', 'Bearings & Seals', 'Controls & Cables', 'Suspension']`); err != nil {
		t.Fatal(err)
	}
}

// record returns the applied versions, and the categories default.
func record(t *testing.T, pool *pgxpool.Pool) (versions, categories string) {
	t.Helper()
	if err := pool.QueryRow(context.Background(), `
		SELECT (SELECT string_agg(version_id::text || CASE WHEN is_applied THEN '' ELSE '-' END, ',' ORDER BY id) FROM goose_db_version),
		       (SELECT pg_get_expr(d.adbin, d.adrelid) FROM pg_attrdef d JOIN pg_attribute a ON a.attrelid = d.adrelid AND a.attnum = d.adnum
		        WHERE d.adrelid = 'settings'::regclass AND a.attname = 'categories')`).Scan(&versions, &categories); err != nil {
		t.Fatal(err)
	}
	return versions, categories
}

// A schema at 0–19 is moved over, changing no row: the record says 0–1,
// the categories default is a fresh schema's, and goose then has nothing
// to do. Starting again changes nothing.
func TestResetSquashed(t *testing.T) {
	fresh, provider := migrationDB(t)
	ctx := context.Background()
	if _, err := provider.Up(ctx); err != nil {
		t.Fatal(err)
	}
	wantVersions, wantCategories := record(t, fresh)
	if wantVersions != "0,1" || !strings.Contains(wantCategories, "'Tyres & Wheels'") {
		t.Fatalf("a fresh schema: %s, %s", wantVersions, wantCategories)
	}

	pool, provider := migrationDB(t)
	if _, err := provider.Up(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `
		INSERT INTO vehicles (name, odometer, purchased_on, odometer_at_purchase) VALUES ('GreyJoy', 12000, '2024-03-01', 0);
		INSERT INTO items (name, unit, quantity) VALUES ('15W50', 'ml', 1000);
		INSERT INTO stock_movements (item_id, kind, delta, total_price, occurred_on) VALUES (1, 'bought', 1000, 19.90, '2026-04-20');
		INSERT INTO trash (kind, label, payload) VALUES ('vehicle', 'Vehicle: Sold', '{"vehicles": [{"id": 60, "name": "Sold"}]}');
		UPDATE settings SET categories = ARRAY['Oil & Fluids', 'Tyres & Wheels'], version = 4`); err != nil {
		t.Fatal(err)
	}
	preSquash(t, pool, squashedThrough)
	rows := dump(t, pool, "")
	var settings string
	if err := pool.QueryRow(ctx, `SELECT to_jsonb(s)::text FROM settings s`).Scan(&settings); err != nil {
		t.Fatal(err)
	}

	for _, run := range []string{"first start", "second start"} {
		if err := Migrate(ctx, pool); err != nil {
			t.Fatalf("%s: %v", run, err)
		}
		if v, c := record(t, pool); v != wantVersions || c != wantCategories {
			t.Errorf("%s: record %s, categories %s; want a fresh schema's %s, %s", run, v, c, wantVersions, wantCategories)
		}
		if got := dump(t, pool, ""); got != rows {
			t.Errorf("%s: rows changed:\n%s", run, lineDiff(got, rows))
		}
		var got string
		if err := pool.QueryRow(ctx, `SELECT to_jsonb(s)::text FROM settings s`).Scan(&got); err != nil || got != settings {
			t.Errorf("%s: settings %s (%v), want %s", run, got, err, settings)
		}
		checkLedger(t, pool)
	}
	if got, want := schemaShapeNoSchema(t, pool), schemaShapeNoSchema(t, fresh); got != want {
		t.Errorf("moved over, the schema differs from a fresh one:\n%s", lineDiff(got, want))
	}
}

// Any other record is refused, changing nothing: goose must never run the
// init over tables that are there.
func TestResetSquashedRefuses(t *testing.T) {
	ctx := context.Background()
	for _, tc := range []struct {
		name, sql, want string
	}{
		{"a schema from before 00019", `DELETE FROM goose_db_version WHERE version_id > 17`,
			"this schema is at migration 17, from before v0.1.0: start image sha-26ae350 on it once"},
		{"a gap", `DELETE FROM goose_db_version WHERE version_id = 5`, "(applied 0, 1, 2, 3, 4, 6,"},
		{"an undone migration", `INSERT INTO goose_db_version (version_id, is_applied) VALUES (19, false)`, "; 1 undone)"},
		{"the first squash's", `INSERT INTO goose_db_version (version_id, is_applied) SELECT v, true FROM generate_series(20, 22) v`,
			"is from no Pitbox release this one can move over"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			pool, provider := migrationDB(t)
			if _, err := provider.Up(ctx); err != nil {
				t.Fatal(err)
			}
			preSquash(t, pool, squashedThrough)
			if _, err := pool.Exec(ctx, tc.sql); err != nil {
				t.Fatal(err)
			}
			versions, categories := record(t, pool)
			err := Migrate(ctx, pool)
			if err == nil || !strings.Contains(err.Error(), tc.want) || !strings.Contains(err.Error(), "nothing was changed") {
				t.Errorf("Migrate = %v, want it refused with %q", err, tc.want)
			}
			if v, c := record(t, pool); v != versions || c != categories {
				t.Errorf("after the refusal: %s, %s; want %s, %s", v, c, versions, categories)
			}
		})
	}
}

// A record of version 0 only (a fresh schema whose init failed) is left
// for goose, as is no record at all.
func TestResetSquashedLeavesFresh(t *testing.T) {
	pool, provider := migrationDB(t)
	ctx := context.Background()
	if err := resetSquashed(ctx, pool); err != nil {
		t.Fatalf("no record: %v", err)
	}
	if _, err := provider.Up(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `DELETE FROM goose_db_version WHERE version_id = 1`); err != nil {
		t.Fatal(err)
	}
	if err := resetSquashed(ctx, pool); err != nil {
		t.Errorf("version 0 only: %v", err)
	}
	if v, _ := record(t, pool); v != "0" {
		t.Errorf("version 0 only: record %s, want it left", v)
	}
}

// The reset is for the squash alone: before migration 00002 is added, it
// goes (it would do nothing then, and the record it looks for could be a
// real one again).
func TestResetSquashedIsTemporary(t *testing.T) {
	files, err := fs.Glob(migrations, "migrations/*.sql")
	if err != nil {
		t.Fatal(err)
	}
	if len(files) != 1 {
		t.Errorf("%d migrations: delete internal/db/squash.go and squash_test.go (the v0.1.0 squash's reset) before adding 00002", len(files))
	}
}

// schemaShapeNoSchema is schemaShape without the schema's name, which
// index definitions carry, and the sequences' values, which rows move, so
// two schemas compare.
func schemaShapeNoSchema(t *testing.T, pool *pgxpool.Pool) string {
	t.Helper()
	var schema string
	if err := pool.QueryRow(context.Background(), `SELECT current_schema()`).Scan(&schema); err != nil {
		t.Fatal(err)
	}
	var keep []string
	for _, l := range strings.Split(schemaShape(t, pool), "\n") {
		if !strings.HasPrefix(l, "sequence ") {
			keep = append(keep, strings.ReplaceAll(l, schema+".", ""))
		}
	}
	return strings.Join(keep, "\n")
}
