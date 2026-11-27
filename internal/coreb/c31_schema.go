package coreb

import (
	"context"
	"database/sql"
	_ "embed"
	"errors"
	"fmt"
)

//go:embed c31_document.sql
var documentSQL string

func EnsureCoreC31Tx(ctx context.Context, tx *sql.Tx) error {
	if err := EnsureCoreC2Tx(ctx, tx); err != nil {
		return err
	}
	var version int
	var fresh bool
	if err := tx.QueryRowContext(ctx, "SELECT version, xmin=pg_current_xact_id()::text::xid FROM fixed_context_schema").Scan(&version, &fresh); err != nil {
		return err
	}
	if version == 3 {
		if !fresh {
			var busy bool
			if err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT FROM pg_stat_activity WHERE datname=current_database() AND backend_type='client backend' AND pid<>pg_backend_pid())`).Scan(&busy); err != nil {
				return err
			}
			if busy {
				return errors.New("C.3.1 offline upgrade requires other clients to disconnect")
			}
		}
		if _, err := tx.ExecContext(ctx, documentSQL); err != nil {
			return fmt.Errorf("install document review contracts: %w", err)
		}
	}
	return checkC31(ctx, tx)
}

func CheckCoreC31(ctx context.Context, db *sql.DB) error {
	if err := CheckCoreC2(ctx, db); err != nil {
		return err
	}
	return checkC31(ctx, db)
}

func checkC31(ctx context.Context, q bindingsQueryer) error {
	var ready bool
	err := q.QueryRowContext(ctx, `SELECT (SELECT count(*)=1 AND min(version) IN (4,5,6,7,8) FROM fixed_context_schema)
	  AND NOT EXISTS (SELECT FROM (VALUES ('fixed_context_snapshots','c31_fixed_sources_shape'),
	    ('coreb_invocations','c31_invocation_source_count')) c(rel,name) WHERE NOT EXISTS
	    (SELECT FROM pg_constraint WHERE conrelid=to_regclass(c.rel) AND conname=c.name AND convalidated))
	  AND EXISTS(SELECT FROM pg_trigger WHERE tgrelid=to_regclass('coreb_invocations')
	    AND tgname='c31_require_document_profile' AND tgenabled IN ('O','A'))`).Scan(&ready)
	if err != nil {
		return err
	}
	if !ready {
		return errors.New("incomplete C.3.1 document review schema")
	}
	return nil
}
