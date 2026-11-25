// Package bootstrap owns the immutable, numbered PostgreSQL schema migrations.
package bootstrap

import (
	"context"
	"database/sql"
	"embed"
	"errors"
	"fmt"
)

//go:embed migrations/*.sql
var migrations embed.FS

const lockID int64 = 5270145023

var steps = [...][]string{{"migrations/001_initial.sql"}, {"migrations/002_jobs_v2.sql"},
	{"migrations/003a_artifact.sql", "migrations/003b_graph.sql", "migrations/003c_findings.sql"},
	{"migrations/004a_blob.sql", "migrations/004b_execution.sql", "migrations/004c_review.sql"},
	{"migrations/005a_agent_config.sql", "migrations/005b_agent_caps.sql", "migrations/005c_agent_sessions.sql"}}

// CurrentVersion is the last migration supported by this binary.
func CurrentVersion() int { return len(steps) }

// Init applies every outstanding version in one transaction.
// It is safe to call repeatedly.
func Init(ctx context.Context, db *sql.DB) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	// Keep an unqualified DDL name from resolving to a different schema
	// later in the connection's search_path.
	if _, err = tx.ExecContext(ctx, "SELECT set_config('search_path',quote_ident(current_schema()),true)"); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, "SELECT pg_advisory_xact_lock($1)", lockID); err != nil {
		return err
	}
	var exists bool
	if err = tx.QueryRowContext(ctx, "SELECT to_regclass('aegis_version') IS NOT NULL").Scan(&exists); err != nil {
		return err
	}
	if !exists {
		var occupied bool
		if err = tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM pg_class WHERE relnamespace=current_schema()::regnamespace AND relkind IN ('r','p','v','m','S','f'))").Scan(&occupied); err != nil {
			return err
		}
		if occupied {
			return errors.New("AEGIS needs a dedicated empty schema")
		}
	}
	version := 0
	if exists {
		version, err = readVersion(ctx, tx)
		if err != nil {
			return err
		}
		if version < 1 || version > len(steps) {
			return fmt.Errorf("unsupported AEGIS schema version %d", version)
		}
	}
	if err = applyMigrations(ctx, tx, version); err != nil {
		return err
	}
	if err = checkSchema(ctx, tx); err != nil {
		return err
	}
	return tx.Commit()
}

func applyMigrations(ctx context.Context, tx *sql.Tx, current int) error {
	for version := current + 1; version <= len(steps); version++ {
		for _, name := range steps[version-1] {
			body, err := migrations.ReadFile(name)
			if err != nil {
				return err
			}
			if _, err = tx.ExecContext(ctx, string(body)); err != nil {
				return fmt.Errorf("apply %s: %w", name, err)
			}
		}
	}
	return nil
}

// Check verifies the current schema without modifying it.
func Check(ctx context.Context, db *sql.DB) error {
	return checkSchema(ctx, db)
}

type queryRower interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

func readVersion(ctx context.Context, q queryRower) (int, error) {
	var count, version int
	if err := q.QueryRowContext(ctx, "SELECT count(*),coalesce(min(version),0) FROM aegis_version").Scan(&count, &version); err != nil {
		return 0, err
	}
	if count != 1 {
		return 0, errors.New("invalid AEGIS version table: expected exactly one row")
	}
	return version, nil
}

func checkSchema(ctx context.Context, q queryRower) error {
	version, err := readVersion(ctx, q)
	if err != nil {
		return err
	}
	if version != len(steps) {
		return fmt.Errorf("unsupported AEGIS schema version %d (want %d)", version, len(steps))
	}
	var valid bool
	err = q.QueryRowContext(ctx, `SELECT
		to_regclass('projects') IS NOT NULL AND to_regclass('members') IS NOT NULL AND to_regclass('materials') IS NOT NULL AND to_regclass('evidence') IS NOT NULL AND to_regclass('audit_events') IS NOT NULL
		AND to_regclass('jobs') IS NOT NULL
		AND to_regclass('artifacts') IS NOT NULL AND to_regclass('artifact_versions') IS NOT NULL
		AND to_regclass('graph_nodes') IS NOT NULL AND to_regclass('graph_node_versions') IS NOT NULL
		AND to_regclass('observation_evidence') IS NOT NULL
		AND to_regclass('graph_edges') IS NOT NULL AND to_regclass('findings') IS NOT NULL
		AND to_regclass('finding_reviews') IS NOT NULL AND to_regclass('goal_acceptances') IS NOT NULL
		AND to_regclass('execution_environments') IS NOT NULL AND to_regclass('execution_grants') IS NOT NULL
		AND to_regclass('executions_recovery') IS NOT NULL AND to_regclass('execution_grant_events') IS NOT NULL
		AND to_regclass('artifact_blob_chunks') IS NOT NULL AND to_regclass('artifact_blob_versions') IS NOT NULL
		AND to_regclass('finding_evidence_sets') IS NOT NULL AND to_regclass('finding_evidence_set_items') IS NOT NULL
		AND to_regclass('artifact_blob_store_identity') IS NOT NULL
		AND to_regclass('agent_sessions') IS NOT NULL AND to_regclass('agent_sessions_active') IS NOT NULL
		AND to_regclass('agent_profiles') IS NOT NULL AND to_regclass('agent_config_components') IS NOT NULL
		AND to_regclass('agent_capabilities') IS NOT NULL AND to_regclass('agent_capability_grants') IS NOT NULL
		AND to_regclass('agent_capability_grant_events') IS NOT NULL
		AND to_regclass('agent_tool_executions') IS NOT NULL AND to_regclass('agent_model_invocations') IS NOT NULL
		AND NOT EXISTS (
			SELECT FROM (VALUES ('materials','retain_material'), ('evidence','retain_evidence'),
				('artifact_versions','retain_artifact_version'), ('graph_node_versions','retain_graph_version'),
				('graph_edges','retain_graph_edge'), ('observation_evidence','retain_evidence_link'),
				('finding_reviews','retain_review'), ('goal_acceptances','retain_acceptance'),
				('artifact_blob_versions','retain_artifact_blob_version'), ('artifact_blob_chunks','retain_artifact_blob_chunk'),
				('finding_evidence_sets','retain_finding_evidence_set'), ('finding_evidence_set_items','retain_finding_evidence_set_item'),
				('agent_profile_versions','retain_agent_profile_version'), ('agent_config_component_versions','retain_agent_config_component_version'),
				('members','invalidate_agent_capability_role')) AS required(tbl,trig)
			WHERE NOT EXISTS (SELECT FROM pg_trigger t WHERE t.tgrelid=to_regclass(required.tbl)
				AND t.tgname=required.trig AND t.tgenabled IN ('O','A')))
		AND EXISTS (SELECT 1 FROM information_schema.columns WHERE table_schema=current_schema() AND table_name='jobs' AND column_name='revision' AND is_nullable='NO')
		AND EXISTS (SELECT 1 FROM information_schema.columns WHERE table_schema=current_schema() AND table_name='jobs' AND column_name='request_key' AND is_nullable='YES')
		AND EXISTS (SELECT 1 FROM information_schema.columns WHERE table_schema=current_schema() AND table_name='jobs' AND column_name='request_actor' AND is_nullable='YES')
		AND EXISTS (SELECT 1 FROM pg_indexes WHERE schemaname=current_schema() AND indexname='jobs_scan_idx')
		AND EXISTS (SELECT 1 FROM pg_indexes WHERE schemaname=current_schema() AND indexname='jobs_request_dedupe')
		AND (SELECT count(*)=2 FROM pg_constraint WHERE conrelid='jobs'::regclass AND contype='c' AND convalidated AND conname IN ('jobs_check','jobs_check1'))
		AND EXISTS (SELECT 1 FROM pg_constraint WHERE conrelid='jobs'::regclass AND confrelid='materials'::regclass AND contype='f' AND convalidated AND conname='jobs_project_id_material_id_fkey')
		AND EXISTS (SELECT 1 FROM pg_constraint WHERE conrelid='jobs'::regclass AND conname='jobs_state_check')
		AND EXISTS (SELECT 1 FROM pg_constraint WHERE conrelid='jobs'::regclass AND conname='jobs_revision_check')
		AND EXISTS (SELECT 1 FROM pg_constraint WHERE conrelid='aegis_version'::regclass AND conname='aegis_version_version_check')`).Scan(&valid)
	if err != nil {
		return err
	}
	if !valid {
		return fmt.Errorf("AEGIS schema version %d is incomplete", version)
	}
	return nil
}
