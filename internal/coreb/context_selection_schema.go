package coreb

import (
	"context"
	"database/sql"
	_ "embed"
	"errors"
)

//go:embed context_selection.sql
var contextSelectionSQL string

func EnsureContextSelectionTx(ctx context.Context, tx *sql.Tx) error {
	if err := EnsureDocumentFeedbackTx(ctx, tx); err != nil {
		return err
	}
	var version int
	var busy, fresh bool
	if err := tx.QueryRowContext(ctx, `SELECT version,xmin=pg_current_xact_id()::text::xid,EXISTS(
		SELECT FROM pg_stat_activity WHERE datname=current_database() AND backend_type='client backend'
		AND pid<>pg_backend_pid()) FROM fixed_context_schema`).Scan(&version, &fresh, &busy); err != nil {
		return err
	}
	if version == 5 {
		if busy && !fresh {
			return errors.New("context selection offline upgrade requires other clients to disconnect")
		}
		if _, err := tx.ExecContext(ctx, contextSelectionSQL); err != nil {
			return err
		}
	}
	return checkContextSelection(ctx, tx)
}
func CheckContextSelection(ctx context.Context, db *sql.DB) error {
	if err := CheckDocumentFeedback(ctx, db); err != nil {
		return err
	}
	return checkContextSelection(ctx, db)
}
func checkContextSelection(ctx context.Context, q bindingsQueryer) error {
	var ready bool
	if err := q.QueryRowContext(ctx, `SELECT (SELECT count(*)=1 AND min(version)=6 FROM fixed_context_schema)
	  AND EXISTS (SELECT FROM pg_trigger WHERE tgrelid=to_regclass('coreb_context_selection_publications')
	  AND tgname='retain_context_selection_publication' AND tgenabled IN ('O','A'))`).Scan(&ready); err != nil {
		return err
	}
	if !ready {
		return errors.New("incomplete context selection schema")
	}
	return nil
}
