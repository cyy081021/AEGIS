package coreb

import (
	"context"
	"database/sql"
	_ "embed"
	"errors"
)

//go:embed c0_binding_v1.sql
var bindingsMigration string

type bindingsQueryer interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

func ensureBindings(ctx context.Context, tx *sql.Tx) error {
	var installed bool
	if err := tx.QueryRowContext(ctx, "SELECT to_regclass('fixed_context_schema') IS NOT NULL").Scan(&installed); err != nil {
		return err
	}
	if !installed {
		if _, err := tx.ExecContext(ctx, bindingsMigration); err != nil {
			return err
		}
	}
	return checkBindings(ctx, tx)
}

func checkBindings(ctx context.Context, db bindingsQueryer) error {
	var ok bool
	err := db.QueryRowContext(ctx, `SELECT (SELECT count(*)=1 AND min(version) IN (1,2,3,4,5,6,7,8) FROM fixed_context_schema)
        AND to_regclass('semantic_searches_provenance_key') IS NOT NULL
        AND EXISTS (SELECT FROM pg_trigger WHERE tgrelid='fixed_context_snapshots'::regclass AND tgname='retain_fixed_context' AND tgenabled IN ('O','A'))
        AND EXISTS (SELECT FROM pg_trigger WHERE tgrelid='fixed_context_invocations'::regclass AND tgname='retain_fixed_invocation' AND tgenabled IN ('O','A'))
        AND EXISTS (SELECT FROM pg_constraint WHERE conrelid='fixed_context_snapshots'::regclass AND confrelid='semantic_searches'::regclass AND contype='f' AND convalidated)
        AND EXISTS (SELECT FROM pg_constraint WHERE conrelid='fixed_context_invocations'::regclass AND confrelid='coreb_invocations'::regclass AND contype='f' AND convalidated)
        AND EXISTS (SELECT FROM pg_constraint WHERE conrelid='fixed_context_invocations'::regclass AND confrelid='fixed_context_snapshots'::regclass AND contype='f' AND convalidated)`).Scan(&ok)
	if err != nil {
		return err
	}
	if !ok {
		return errors.New("fixed context schema v1 is incomplete")
	}
	return nil
}
