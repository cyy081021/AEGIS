package workflow

import (
	"context"
	"database/sql"
	_ "embed"
	"errors"
)

//go:embed typed_invocation_v1.sql
var typedInvocationSQL string

// EnsureTypedInvocations installs the relationships after Core-B and fixed
// snapshots exist, in the same transaction as the base v12 migration.
func EnsureTypedInvocations(ctx context.Context, tx *sql.Tx) error {
	var links, results bool
	if err := tx.QueryRowContext(ctx, `SELECT to_regclass('workflow_step_invocations') IS NOT NULL,
		to_regclass('workflow_step_results') IS NOT NULL`).Scan(&links, &results); err != nil {
		return err
	}
	if !links && !results {
		if _, err := tx.ExecContext(ctx, typedInvocationSQL); err != nil {
			return err
		}
	}
	return CheckTypedInvocations(ctx, tx)
}

func CheckTypedInvocations(ctx context.Context, q schemaQuerier) error {
	var valid bool
	err := q.QueryRowContext(ctx, `SELECT NOT EXISTS (
		SELECT FROM (VALUES ('workflow_step_invocations','retain_workflow_step_invocation'),
			('workflow_step_results','retain_workflow_step_result')) required(tbl,trig)
		WHERE NOT EXISTS (SELECT FROM pg_trigger WHERE tgrelid=to_regclass(required.tbl)
			AND tgname=required.trig AND tgenabled IN ('O','A')))
		AND (SELECT count(*)=3 FROM pg_constraint WHERE conrelid=to_regclass('workflow_step_invocations') AND contype='f' AND convalidated)
		AND (SELECT count(*)=2 FROM pg_constraint WHERE conrelid=to_regclass('workflow_step_results') AND contype='f' AND convalidated)`).Scan(&valid)
	if err == nil && !valid {
		return errors.New("typed workflow invocation extension is incomplete")
	}
	return err
}
