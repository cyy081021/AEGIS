package coreb

import (
	"context"
	"database/sql"
	_ "embed"
	"errors"
	"fmt"
)

//go:embed c2_projection.sql
var c2ProjectionSQL string

//go:embed c2_history.sql
var c2HistorySQL string

//go:embed c2_reuse.sql
var c2ReuseSQL string

//go:embed c2_archive.sql
var c2ArchiveSQL string

// EnsureCoreC2Tx performs the offline cutover under bootstrap's migration lock.
func EnsureCoreC2Tx(ctx context.Context, tx *sql.Tx) error {
	if err := EnsureCoreC1Tx(ctx, tx); err != nil {
		return err
	}
	var version int
	var fresh bool
	if err := tx.QueryRowContext(ctx, "SELECT version, xmin=pg_current_xact_id()::text::xid FROM fixed_context_schema").Scan(&version, &fresh); err != nil {
		return err
	}
	if version == 2 {
		if !fresh {
			var busy bool
			if err := tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT FROM pg_stat_activity WHERE datname=current_database() AND backend_type='client backend' AND pid<>pg_backend_pid())").Scan(&busy); err != nil {
				return err
			}
			if busy {
				return errors.New("C.2 offline upgrade requires other clients to disconnect")
			}
		}
		for _, script := range []string{c2ProjectionSQL, c2HistorySQL, c2ReuseSQL, c2ArchiveSQL} {
			if _, err := tx.ExecContext(ctx, script); err != nil {
				return fmt.Errorf("install C.2 lifecycle: %w", err)
			}
		}
		if _, err := tx.ExecContext(ctx, `ALTER TABLE fixed_context_schema DROP CONSTRAINT fixed_context_schema_version_check;
            UPDATE fixed_context_schema SET version=3;
            ALTER TABLE fixed_context_schema ADD CONSTRAINT fixed_context_schema_version_check CHECK(version=3)`); err != nil {
			return err
		}
	}
	return checkC2(ctx, tx)
}

func CheckCoreC2(ctx context.Context, db *sql.DB) error {
	if err := CheckCoreC1(ctx, db); err != nil {
		return err
	}
	return checkC2(ctx, db)
}

func checkC2(ctx context.Context, db bindingsQueryer) error {
	var ok bool
	err := db.QueryRowContext(ctx, `SELECT (SELECT count(*)=1 AND min(version) IN (3,4,5,6,7,8) FROM fixed_context_schema)
       AND to_regclass('corec2_blob_inventory') IS NOT NULL
       AND to_regclass('coreb_history_grants') IS NOT NULL
       AND to_regclass('coreb_history_dependencies') IS NOT NULL
       AND NOT EXISTS (SELECT FROM (VALUES ('corec2_invocation_outputs','retain_corec2_output'),
           ('coreb_history_summaries','retain_coreb_history_summary'),('coreb_invocation_history','retain_coreb_invocation_history'),
           ('coreb_history_dependencies','retain_coreb_history_dependency'),('coreb_history_grants','seal_coreb_history_grant'),
           ('fixed_context_source_members','validate_fixed_projection_member')) required(rel,trig)
           WHERE NOT EXISTS (SELECT FROM pg_trigger WHERE tgrelid=to_regclass(required.rel) AND tgname=required.trig AND tgenabled IN ('O','A')))
       AND to_regclass('c2_review_revision_key') IS NOT NULL
       AND NOT EXISTS (SELECT FROM unnest(ARRAY['c2_fixed_one_parent','c2_fixed_fact_pair','c2_fixed_review_pair','c2_fixed_fact_fk','c2_fixed_review_fk']) n
           WHERE NOT EXISTS (SELECT FROM pg_constraint WHERE conrelid='fixed_context_source_members'::regclass AND conname=n AND convalidated))
       AND NOT EXISTS (SELECT FROM (VALUES ('coreb_history_summaries','coreb_messages'),('coreb_invocation_history','coreb_history_summaries'),
           ('coreb_history_grants','coreb_history_summaries'),('coreb_history_dependencies','coreb_history_grants'),
           ('coreb_history_dependencies','coreb_invocations'),('corec2_invocation_outputs','coreb_invocations')) required(child,parent)
           WHERE NOT EXISTS (SELECT FROM pg_constraint WHERE conrelid=to_regclass(required.child) AND confrelid=to_regclass(required.parent)
             AND contype='f' AND convalidated))`).Scan(&ok)
	if err != nil {
		return err
	}
	if !ok {
		return errors.New("incomplete C.2 history, reuse or output archive schema")
	}
	return nil
}
