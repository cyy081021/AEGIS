package workflow

import (
	"context"
	"database/sql"
	_ "embed"
	"errors"
)

//go:embed context_runs_v1.sql
var contextRunDDL string

type schemaQuerier interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

// EnsureContextRuns is called after both Workflow and Core-B are installed.
func EnsureContextRuns(ctx context.Context, tx *sql.Tx) error {
	var exists bool
	if err := tx.QueryRowContext(ctx, "SELECT to_regclass('workflow_context_runs') IS NOT NULL").Scan(&exists); err != nil {
		return err
	}
	if !exists {
		if _, err := tx.ExecContext(ctx, contextRunDDL); err != nil {
			return err
		}
	}
	return CheckContextRuns(ctx, tx)
}

func CheckContextRuns(ctx context.Context, q schemaQuerier) error {
	var valid bool
	err := q.QueryRowContext(ctx, `SELECT
		to_regclass('workflow_context_runs') IS NOT NULL AND to_regclass('workflow_invocation_links') IS NOT NULL
		AND NOT EXISTS (SELECT FROM (VALUES ('workflow_context_runs','retain_workflow_context_run'),
			('workflow_invocation_links','retain_workflow_invocation_link')) t(rel,trig)
			WHERE NOT EXISTS (SELECT FROM pg_trigger WHERE tgrelid=to_regclass(t.rel) AND tgname=t.trig AND tgenabled IN ('O','A')))
		AND NOT EXISTS (SELECT FROM (VALUES ('workflow_context_runs','workflow_runs'),
			('workflow_context_runs','fixed_context_snapshots'), ('workflow_invocation_links','workflow_context_runs'),
			('workflow_invocation_links','fixed_context_invocations'), ('workflow_invocation_links','evidence')) t(src,dst)
			WHERE NOT EXISTS (SELECT FROM pg_constraint WHERE conrelid=to_regclass(t.src) AND confrelid=to_regclass(t.dst)
				AND contype='f' AND convalidated))`).Scan(&valid)
	if err != nil {
		return err
	}
	if !valid {
		return errors.New("workflow context schema is incomplete")
	}
	return nil
}
