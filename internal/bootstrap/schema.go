// Package bootstrap owns the immutable, numbered PostgreSQL schema migrations.
package bootstrap

import (
	"context"
	"database/sql"
	"embed"
	"errors"
	"fmt"
)

//go:embed migrations/*.sql
var migrations embed.FS

const lockID int64 = 5270145023

var steps = [...]string{"migrations/001_initial.sql", "migrations/002_jobs_v2.sql"}

// Init creates a fresh v2 database or upgrades a v1 database to v2 atomically.
// It is safe to call repeatedly.
func Init(ctx context.Context, db *sql.DB) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	// Keep an unqualified DDL name from resolving to a different schema
	// later in the connection's search_path.
	if _, err = tx.ExecContext(ctx, "SELECT set_config('search_path',quote_ident(current_schema()),true)"); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, "SELECT pg_advisory_xact_lock($1)", lockID); err != nil {
		return err
	}
	var exists bool
	if err = tx.QueryRowContext(ctx, "SELECT to_regclass('aegis_version') IS NOT NULL").Scan(&exists); err != nil {
		return err
	}
	if !exists {
		var occupied bool
		if err = tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM pg_class WHERE relnamespace=current_schema()::regnamespace AND relkind IN ('r','p','v','m','S','f'))").Scan(&occupied); err != nil {
			return err
		}
		if occupied {
			return errors.New("AEGIS needs a dedicated empty schema")
		}
	}
	version := 0
	if exists {
		version, err = readVersion(ctx, tx)
		if err != nil {
			return err
		}
		if version < 1 || version > len(steps) {
			return fmt.Errorf("unsupported AEGIS schema version %d", version)
		}
	}
	if err = applyMigrations(ctx, tx, version); err != nil {
		return err
	}
	if err = checkSchema(ctx, tx); err != nil {
		return err
	}
	return tx.Commit()
}

func applyMigrations(ctx context.Context, tx *sql.Tx, current int) error {
	for version := current + 1; version <= len(steps); version++ {
		name := steps[version-1]
		body, err := migrations.ReadFile(name)
		if err != nil {
			return err
		}
		if _, err = tx.ExecContext(ctx, string(body)); err != nil {
			return fmt.Errorf("apply migration %d: %w", version, err)
		}
	}
	return nil
}

// Check verifies a current v2 schema without modifying it.
func Check(ctx context.Context, db *sql.DB) error {
	return checkSchema(ctx, db)
}

type queryRower interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

func readVersion(ctx context.Context, q queryRower) (int, error) {
	var count, version int
	if err := q.QueryRowContext(ctx, "SELECT count(*),coalesce(min(version),0) FROM aegis_version").Scan(&count, &version); err != nil {
		return 0, err
	}
	if count != 1 {
		return 0, errors.New("invalid AEGIS version table: expected exactly one row")
	}
	return version, nil
}

func checkSchema(ctx context.Context, q queryRower) error {
	version, err := readVersion(ctx, q)
	if err != nil {
		return err
	}
	if version != len(steps) {
		return fmt.Errorf("unsupported AEGIS schema version %d (want %d)", version, len(steps))
	}
	var valid bool
	err = q.QueryRowContext(ctx, `SELECT
		to_regclass('projects') IS NOT NULL AND to_regclass('members') IS NOT NULL AND to_regclass('materials') IS NOT NULL AND to_regclass('evidence') IS NOT NULL AND to_regclass('audit_events') IS NOT NULL
		AND to_regclass('jobs') IS NOT NULL
		AND EXISTS (SELECT 1 FROM information_schema.columns WHERE table_schema=current_schema() AND table_name='jobs' AND column_name='revision' AND is_nullable='NO')
		AND EXISTS (SELECT 1 FROM information_schema.columns WHERE table_schema=current_schema() AND table_name='jobs' AND column_name='request_key' AND is_nullable='YES')
		AND EXISTS (SELECT 1 FROM information_schema.columns WHERE table_schema=current_schema() AND table_name='jobs' AND column_name='request_actor' AND is_nullable='YES')
		AND EXISTS (SELECT 1 FROM pg_indexes WHERE schemaname=current_schema() AND indexname='jobs_scan_idx')
		AND EXISTS (SELECT 1 FROM pg_indexes WHERE schemaname=current_schema() AND indexname='jobs_request_dedupe')
		AND (SELECT count(*)=2 FROM pg_constraint WHERE conrelid='jobs'::regclass AND contype='c' AND convalidated AND conname IN ('jobs_check','jobs_check1'))
		AND EXISTS (SELECT 1 FROM pg_constraint WHERE conrelid='jobs'::regclass AND confrelid='materials'::regclass AND contype='f' AND convalidated AND conname='jobs_project_id_material_id_fkey')
		AND EXISTS (SELECT 1 FROM pg_constraint WHERE conrelid='jobs'::regclass AND conname='jobs_state_check')
		AND EXISTS (SELECT 1 FROM pg_constraint WHERE conrelid='jobs'::regclass AND conname='jobs_revision_check')
		AND EXISTS (SELECT 1 FROM pg_constraint WHERE conrelid='aegis_version'::regclass AND conname='aegis_version_version_check')`).Scan(&valid)
	if err != nil {
		return err
	}
	if !valid {
		return errors.New("AEGIS schema version 2 is incomplete")
	}
	return nil
}
