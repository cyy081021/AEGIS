package coreb

import (
	"context"
	"database/sql"
	_ "embed"
	"errors"
)

//go:embed document_feedback.sql
var feedbackSQL string

func EnsureDocumentFeedbackTx(ctx context.Context, tx *sql.Tx) error {
	if err := EnsureCoreC31Tx(ctx, tx); err != nil {
		return err
	}
	var version int
	var busy bool
	if err := tx.QueryRowContext(ctx, `SELECT version, EXISTS (SELECT FROM pg_stat_activity
		WHERE datname=current_database() AND backend_type='client backend' AND pid<>pg_backend_pid()) FROM fixed_context_schema`).Scan(&version, &busy); err != nil {
		return err
	}
	if version == 4 {
		if busy {
			return errors.New("document feedback offline upgrade requires other clients to disconnect")
		}
		if _, err := tx.ExecContext(ctx, feedbackSQL); err != nil {
			return err
		}
	}
	return checkFeedback(ctx, tx)
}

func CheckDocumentFeedback(ctx context.Context, db *sql.DB) error {
	if err := CheckCoreC31(ctx, db); err != nil {
		return err
	}
	return checkFeedback(ctx, db)
}

func checkFeedback(ctx context.Context, q bindingsQueryer) error {
	var ready bool
	if err := q.QueryRowContext(ctx, `SELECT (SELECT count(*)=1 AND min(version) IN (5,6,7,8) FROM fixed_context_schema)
		AND EXISTS(SELECT FROM pg_trigger WHERE tgrelid=to_regclass('coreb_document_feedback')
		AND tgname='retain_document_feedback' AND tgenabled IN ('O','A'))`).Scan(&ready); err != nil {
		return err
	}
	if !ready {
		return errors.New("incomplete document feedback schema")
	}
	return nil
}
