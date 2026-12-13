// Package db opens the Postgres connection pool and applies migrations.
package db

import (
	"context"
	"embed"
	"errors"
	"fmt"
	"io/fs"
	"path"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"

	"github.com/sunny-azu-red/pitbox-app/internal/config"
)

//go:embed migrations/*.sql
var migrations embed.FS

// Open creates a connection pool whose sessions use UTC. When cfg.Schema
// is set, the schema is created if needed and used as the search_path for
// every connection.
func Open(ctx context.Context, cfg config.DB) (*pgxpool.Pool, error) {
	pcfg, err := pgxpool.ParseConfig(cfg.URL())
	if err != nil {
		return nil, fmt.Errorf("parse db config: %w", err)
	}
	// Timestamps are instants: pinning the session to UTC keeps anything
	// in SQL from deciding a calendar day in the database server's zone.
	// Days are decided in Go, in the app's zone (see AGENTS.md).
	pcfg.ConnConfig.RuntimeParams["timezone"] = "UTC"
	if cfg.Schema != "" {
		// Quoted, so a name like "e2e_x,public" cannot widen the search path.
		pcfg.ConnConfig.RuntimeParams["search_path"] = pgx.Identifier{cfg.Schema}.Sanitize()
	}
	pool, err := pgxpool.NewWithConfig(ctx, pcfg)
	if err != nil {
		return nil, fmt.Errorf("connect: %w", err)
	}
	pingCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	if err := pool.Ping(pingCtx); err != nil {
		pool.Close()
		return nil, fmt.Errorf("ping %s:%s/%s: %w", cfg.Host, cfg.Port, cfg.Database, err)
	}
	if cfg.Schema != "" {
		if _, err := pool.Exec(ctx, "CREATE SCHEMA IF NOT EXISTS "+pgx.Identifier{cfg.Schema}.Sanitize()); err != nil {
			pool.Close()
			return nil, fmt.Errorf("create schema %q: %w", cfg.Schema, err)
		}
	}
	return pool, nil
}

// Applied is a migration Migrate ran.
type Applied struct {
	File     string // its file name, e.g. 00004_service_workshop.sql
	Duration time.Duration
}

// Migrate applies all pending migrations. It returns the ones it ran, in
// order (also those that committed before one failed, with the error), and
// the schema's migration version after them.
func Migrate(ctx context.Context, pool *pgxpool.Pool) (applied []Applied, version int64, err error) {
	sqlDB := stdlib.OpenDBFromPool(pool)
	defer sqlDB.Close()

	sub, err := fs.Sub(migrations, "migrations")
	if err != nil {
		return nil, 0, err
	}
	provider, err := goose.NewProvider(goose.DialectPostgres, sqlDB, sub)
	if err != nil {
		return nil, 0, fmt.Errorf("migrations: %w", err)
	}
	results, err := provider.Up(ctx)
	if partial, ok := errors.AsType[*goose.PartialError](err); ok {
		results = partial.Applied
	}
	for _, r := range results {
		applied = append(applied, Applied{File: path.Base(r.Source.Path), Duration: r.Duration})
	}
	if err != nil {
		return applied, 0, fmt.Errorf("migrate up: %w", err)
	}
	if version, err = provider.GetDBVersion(ctx); err != nil {
		return applied, 0, fmt.Errorf("migration version: %w", err)
	}
	return applied, version, nil
}

// ErrUnsafeSchema is returned by DropSchema for schemas that do not look
// like throwaway test schemas.
var ErrUnsafeSchema = errors.New("refusing to drop a schema that is not prefixed with test_ or e2e_")

// DropSchema drops a throwaway schema (and everything in it). It only works
// for schemas named test_* or e2e_*, so it can never touch real data.
func DropSchema(ctx context.Context, pool *pgxpool.Pool, schema string) error {
	if !strings.HasPrefix(schema, "test_") && !strings.HasPrefix(schema, "e2e_") {
		return ErrUnsafeSchema
	}
	_, err := pool.Exec(ctx, "DROP SCHEMA IF EXISTS "+pgx.Identifier{schema}.Sanitize()+" CASCADE")
	return err
}
