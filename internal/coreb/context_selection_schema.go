package coreb

import (
	"context"
	"database/sql"
	_ "embed"
	"errors"
)

//go:embed context_selection.sql
var contextSelectionSQL string

//go:embed context_selection_protocol.sql
var contextSelectionProtocolSQL string

//go:embed feedback_contracts_v8.sql
var feedbackContractsSQL string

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
		version = 6
	}
	if version == 6 {
		if busy && !fresh {
			return errors.New("context selection protocol offline upgrade requires other clients to disconnect")
		}
		if _, err := tx.ExecContext(ctx, contextSelectionProtocolSQL); err != nil {
			return err
		}
		version = 7
	}
	if version == 7 {
		if busy && !fresh {
			return errors.New("feedback contracts offline upgrade requires other clients to disconnect")
		}
		if _, err := tx.ExecContext(ctx, feedbackContractsSQL); err != nil {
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
	if err := q.QueryRowContext(ctx, `SELECT (SELECT count(*)=1 AND min(version)=8 FROM fixed_context_schema)
	  AND EXISTS (SELECT FROM pg_constraint WHERE conrelid='coreb_manifests'::regclass
	    AND conname='coreb_manifest_contract_shape' AND convalidated
	    AND strpos(pg_get_constraintdef(oid),'context-selection-v2')>0
	    AND strpos(pg_get_constraintdef(oid),'export-field-check')>0)
	  AND NOT EXISTS (SELECT FROM unnest(ARRAY['coreb_selector_wire_request_shape','coreb_selector_wire_result_shape']) n
	    WHERE NOT EXISTS (SELECT FROM pg_constraint WHERE conrelid=to_regclass('coreb_invocations')
	      AND conname=n AND convalidated))
	  AND NOT EXISTS (SELECT FROM (VALUES ('selector_wire_request','bytea'::regtype),('selector_wire_result','jsonb'::regtype)) c(name, kind)
	    WHERE NOT EXISTS (SELECT FROM pg_attribute WHERE attrelid=to_regclass('coreb_invocations')
	      AND attname=c.name AND atttypid=c.kind AND NOT attisdropped))
	  AND EXISTS (SELECT FROM pg_trigger WHERE tgrelid=to_regclass('coreb_invocations')
	    AND tgname='retain_selector_wire_evidence' AND tgenabled IN ('O','A'))
	  AND EXISTS (SELECT FROM pg_trigger WHERE tgrelid=to_regclass('coreb_context_selection_publications')
	  AND tgname='retain_context_selection_publication' AND tgenabled IN ('O','A'))`).Scan(&ready); err != nil {
		return err
	}
	if !ready {
		return errors.New("incomplete context selection schema")
	}
	return nil
}
