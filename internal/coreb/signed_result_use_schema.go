package coreb

import (
	"context"
	"database/sql"
	_ "embed"
	"errors"
	"fmt"
)

//go:embed signed_result_use_v1.sql
var signedResultUseSQL string

// EnsureSignedResultUseTx runs after the original Core-B and archive installers
// in the same transaction as the exact bootstrap version boundary.
func EnsureSignedResultUseTx(ctx context.Context, tx *sql.Tx) error {
	var installed bool
	if err := tx.QueryRowContext(ctx, "SELECT to_regclass('coreb_signed_result_publications') IS NOT NULL").Scan(&installed); err != nil {
		return err
	}
	if !installed {
		if _, err := tx.ExecContext(ctx, signedResultUseSQL); err != nil {
			return fmt.Errorf("install signed-result-use@1: %w", err)
		}
	}
	return checkSignedResultUse(ctx, tx)
}

func CheckSignedResultUse(ctx context.Context, db *sql.DB) error {
	return checkSignedResultUse(ctx, db)
}

func checkSignedResultUse(ctx context.Context, db bindingsQueryer) error {
	var ready bool
	err := db.QueryRowContext(ctx, `SELECT to_regclass('coreb_signed_result_publications') IS NOT NULL
	  AND NOT EXISTS (SELECT FROM (VALUES ('coreb_invocations','result_use_contract','text'::regtype),
	       ('corec2_invocation_outputs','signed_http','jsonb'::regtype),
	       ('corec2_invocation_outputs','signed_body_bytes','bigint'::regtype),
	       ('corec2_invocation_outputs','signed_request_sha256','text'::regtype),
	       ('corec2_invocation_outputs','signed_captured_at','timestamptz'::regtype)) required(rel,col,kind)
	    WHERE NOT EXISTS(SELECT FROM pg_attribute WHERE attrelid=to_regclass(required.rel)
	      AND attname=required.col AND atttypid=required.kind AND NOT attisdropped))
	  AND NOT EXISTS (SELECT FROM (VALUES ('coreb_invocations','coreb_result_use_contract_check'),
	       ('coreb_invocations','coreb_invocations_state_check'),('corec2_invocation_outputs','corec2_signed_http_shape'),
	       ('coreb_signed_result_publications','coreb_signed_result_publications_pkey'),
	       ('coreb_signed_result_publications','coreb_signed_publication_receipt'),
	       ('coreb_signed_result_publications','coreb_signed_publication_result')) required(rel,con)
	    WHERE NOT EXISTS(SELECT FROM pg_constraint WHERE conrelid=to_regclass(required.rel) AND conname=required.con AND convalidated))
	  AND NOT EXISTS (SELECT FROM (VALUES ('coreb_invocations','retain_coreb_result_use_contract'),
	       ('coreb_invocations','check_coreb_signed_terminal'),('corec2_invocation_outputs','check_coreb_signed_capture'),
	       ('coreb_signed_result_publications','retain_coreb_signed_publication'),
	       ('coreb_signed_result_publications','check_coreb_signed_publication')) required(rel,trig)
	    WHERE NOT EXISTS(SELECT FROM pg_trigger WHERE tgrelid=to_regclass(required.rel)
	      AND tgname=required.trig AND tgenabled IN ('O','A')))
	  AND strpos(pg_get_viewdef(to_regclass('corec2_blob_inventory')), 'signed_body_bytes')>0`).Scan(&ready)
	if err != nil {
		return err
	}
	if !ready {
		return errors.New("incomplete signed-result-use@1 schema")
	}
	return nil
}
