package coreb

import (
	"context"
	"database/sql"
	_ "embed"
	"errors"
	"fmt"
)

//go:embed c1_fixed_sources_v1.sql
var c1SourcesSQL string

//go:embed c1_dispatch_v1.sql
var c1DispatchSQL string

// EnsureCoreC1Tx installs the extensions and advances the existing writer marker
// together. A version-1 binary checks this marker before serving or migrating.
func EnsureCoreC1Tx(ctx context.Context, tx *sql.Tx) error {
	if err := EnsureCoreC0Tx(ctx, tx); err != nil {
		return err
	}
	var version int
	var fresh bool
	if err := tx.QueryRowContext(ctx, "SELECT version, xmin=pg_current_xact_id()::text::xid FROM fixed_context_schema").Scan(&version, &fresh); err != nil {
		return err
	}
	if version == 1 {
		if !fresh {
			var occupied bool
			if err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT FROM pg_stat_activity WHERE datname=current_database() AND pid<>pg_backend_pid() AND backend_type='client backend')`).Scan(&occupied); err != nil {
				return err
			}
			if occupied {
				return errors.New("C.1 offline upgrade requires all other clients to disconnect")
			}
		}
		if _, err := tx.ExecContext(ctx, c1SourcesSQL); err != nil {
			return fmt.Errorf("install C.1 fixed inputs: %w", err)
		}
		if _, err := tx.ExecContext(ctx, c1DispatchSQL); err != nil {
			return fmt.Errorf("install C.1 model ledger: %w", err)
		}
		if _, err := tx.ExecContext(ctx, `ALTER TABLE fixed_context_schema DROP CONSTRAINT fixed_context_schema_version_check;
            UPDATE fixed_context_schema SET version=2;
            ALTER TABLE fixed_context_schema ADD CONSTRAINT fixed_context_schema_version_check CHECK(version=2)`); err != nil {
			return err
		}
	}
	return checkC1(ctx, tx)
}

func CheckCoreC1(ctx context.Context, db *sql.DB) error {
	if err := CheckCoreC0(ctx, db); err != nil {
		return err
	}
	return checkC1(ctx, db)
}

func checkC1(ctx context.Context, q bindingsQueryer) error {
	var valid bool
	err := q.QueryRowContext(ctx, `SELECT (SELECT count(*)=1 AND min(version) IN (2,3,4,5,6,7,8) FROM fixed_context_schema)
        AND to_regclass('fixed_context_source_members') IS NOT NULL
        AND to_regclass('fixed_context_v2_digest') IS NOT NULL
        AND NOT EXISTS (SELECT FROM unnest(ARRAY['fixed_context_snapshots','materials','artifact_versions','graph_node_versions']) parent
            WHERE NOT EXISTS (SELECT FROM pg_constraint WHERE conrelid=to_regclass('fixed_context_source_members')
                  AND confrelid=to_regclass(parent) AND contype='f' AND convalidated))
        AND NOT EXISTS (SELECT FROM (VALUES
            ('coreb_manifests','contract_version'),('coreb_manifests','result_profile'),('coreb_manifests','contracts'),('coreb_manifests','capacity_sha256'),
            ('coreb_invocations','capacity'),('coreb_invocations','capacity_status'),('coreb_invocations','budget_plan'),
            ('coreb_invocations','wire_request_sha256'),('coreb_invocations','provider_prompt_tokens'),('coreb_invocations','raw_result')
        ) c(rel,col) WHERE NOT EXISTS(SELECT FROM pg_attribute WHERE attrelid=to_regclass(c.rel) AND attname=c.col AND NOT attisdropped))
        AND NOT EXISTS (SELECT FROM (VALUES ('fixed_context_source_members','validate_fixed_source_member'),
            ('fixed_context_source_members','retain_fixed_source_member'),('fixed_context_snapshots','seal_fixed_source_members')) t(rel,trig)
            WHERE NOT EXISTS(SELECT FROM pg_trigger WHERE tgrelid=to_regclass(t.rel) AND tgname=t.trig AND tgenabled IN ('O','A')))
        AND NOT EXISTS (SELECT FROM (VALUES ('coreb_manifests','coreb_manifest_contract_shape'),('coreb_invocations','coreb_capacity_status'),
            ('fixed_context_snapshots','fixed_context_version_check')) c(rel,con)
            WHERE NOT EXISTS(SELECT FROM pg_constraint WHERE conrelid=to_regclass(c.rel) AND conname=c.con AND convalidated))
        AND EXISTS (SELECT FROM information_schema.columns WHERE table_schema=current_schema() AND table_name='fixed_context_snapshots' AND column_name='contract_version' AND is_nullable='NO')`).Scan(&valid)
	if err != nil {
		return err
	}
	if !valid {
		return errors.New("incomplete C.1 fixed input and capacity components")
	}
	return nil
}
