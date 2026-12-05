package db

import (
	"context"
	"fmt"
	"io/fs"
	"log/slog"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Temporary, for the v0.1.0 squash: delete this file and squash_test.go
// once no schema or backup from before v0.1.0 is left (the nightly backups
// are kept 14 days), and before adding migration 00002, which the test
// refuses while this file is here.
//
// Migrations 00001–00019 became one 00001_init.sql, which builds exactly
// the schema they built (with Tyres & Wheels as a built-in category). A
// schema they built records versions 0–19 in goose_db_version, so goose
// would see a version 1 and nothing to do, but would later count 2–19 as
// applied and skip the next migrations of those numbers. resetSquashed
// moves such a schema over: it takes 2–19 out of the record, and gives
// settings.categories the init's default, changing no row.

// squashedThrough is the last migration 00001_init.sql took in: a fact
// about the migration history, not a preference.
const squashedThrough = 19

// preSquashImage is the last image built with the migrations before the
// squash, which brings an older schema to 19.
const preSquashImage = "sha-26ae350"

// resetSquashed moves a schema at 0–19 over to the squashed init, in one
// transaction. A fresh schema (no record, or 0 only) and one at 0–1 are left as
// they are; any other record is refused, so goose never runs the init
// over tables that are already there. It does nothing once there is more
// than one migration (TestResetSquashedIsTemporary says to delete it).
func resetSquashed(ctx context.Context, pool *pgxpool.Pool) error {
	files, err := fs.Glob(migrations, "migrations/*.sql")
	if err != nil {
		return err
	}
	if len(files) != 1 {
		return nil
	}
	return pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		var exists bool
		if err := tx.QueryRow(ctx, `SELECT to_regclass('goose_db_version') IS NOT NULL`).Scan(&exists); err != nil {
			return fmt.Errorf("squash: %w", err)
		}
		if !exists {
			return nil
		}
		// No migration may run alongside: goose writes this table.
		if _, err := tx.Exec(ctx, `LOCK TABLE goose_db_version IN EXCLUSIVE MODE`); err != nil {
			return fmt.Errorf("squash: %w", err)
		}
		var applied []int64
		var notApplied int
		if err := tx.QueryRow(ctx, `
			SELECT COALESCE(array_agg(version_id ORDER BY version_id) FILTER (WHERE is_applied), '{}'),
			       count(*) FILTER (WHERE NOT is_applied)
			FROM goose_db_version`).Scan(&applied, &notApplied); err != nil {
			return fmt.Errorf("squash: %w", err)
		}
		switch {
		case notApplied == 0 && (len(applied) == 0 || slices.Equal(applied, upTo(0)) || slices.Equal(applied, upTo(1))):
			return nil // fresh (its init still to run), or moved over already
		case notApplied == 0 && slices.Equal(applied, upTo(squashedThrough)):
		case notApplied == 0 && len(applied) > 1 && slices.Equal(applied, upTo(applied[len(applied)-1])) && applied[len(applied)-1] < squashedThrough:
			return fmt.Errorf("this schema is at migration %d, from before v0.1.0: start image %s on it once, which brings it to %d, then this one; nothing was changed",
				applied[len(applied)-1], preSquashImage, squashedThrough)
		default:
			return fmt.Errorf("this schema's migration record (%s) is from no Pitbox release this one can move over: restore a backup; nothing was changed", versionList(applied, notApplied))
		}
		if _, err := tx.Exec(ctx, `DELETE FROM goose_db_version WHERE version_id BETWEEN 2 AND $1`, squashedThrough); err != nil {
			return fmt.Errorf("squash: %w", err)
		}
		// The init's default (stock.DefaultSettings): only a new settings
		// row would take it, and there is one already.
		if _, err := tx.Exec(ctx, `ALTER TABLE settings ALTER COLUMN categories SET DEFAULT ARRAY[
			'Oil & Fluids', 'Filters', 'Brakes', 'Gaskets & O-Rings', 'Chain & Sprockets',
			'Electrical', 'Tyres & Wheels', 'Cleaning & Care', 'Hardware', 'Tools',
			'Maintenance Kits', 'Bearings & Seals', 'Controls & Cables', 'Suspension']`); err != nil {
			return fmt.Errorf("squash: %w", err)
		}
		slog.Info("migration record moved over to the squashed init: 00002–00019 are in 00001_init.sql; no row changed")
		return nil
	})
}

// upTo returns 0, 1, …, n.
func upTo(n int64) []int64 {
	out := make([]int64, 0, n+1)
	for v := int64(0); v <= n; v++ {
		out = append(out, v)
	}
	return out
}

// versionList writes the applied versions for a message, with the count
// of rows that undid one.
func versionList(applied []int64, notApplied int) string {
	s := make([]string, len(applied))
	for i, v := range applied {
		s[i] = fmt.Sprint(v)
	}
	out := "applied " + strings.Join(s, ", ")
	if notApplied > 0 {
		out += fmt.Sprintf("; %d undone", notApplied)
	}
	return out
}
