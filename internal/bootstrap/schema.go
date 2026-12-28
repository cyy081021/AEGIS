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
	{"migrations/005a_agent_config.sql", "migrations/005b_agent_caps.sql", "migrations/005c_agent_sessions.sql"},
	{"migrations/006a_members.sql", "migrations/006b_workflow.sql", "migrations/006c_context.sql", "migrations/006d_version.sql"}, {"migrations/007_context_quality.sql"}, {"migrations/008_multilingual.sql"}, {"migrations/009_r1.sql", "migrations/009b_r1_runtime.sql"},
	{"migrations/010a_component_assembly.sql", "migrations/010b_skill_trust.sql"}, {"migrations/011_workflow_context.sql"},
	{"migrations/012_workflow_typed.sql"}, {"migrations/013_compatibility.sql"}, {"migrations/014_signed_result_use.sql"}, {"migrations/015_fixture_declaration.sql"},
	{"migrations/016_question_ledger.sql"}, {"migrations/017_question_evidence.sql"},
	{"migrations/018_question_correction.sql"},
	{"migrations/019_relax_question_statement_check.sql"}}

// CurrentVersion is the last migration supported by this binary.
func CurrentVersion() int { return len(steps) }

// Init applies every outstanding version in one transaction.
// It is safe to call repeatedly.
func Init(ctx context.Context, db *sql.DB) error {
	return InitWith(ctx, db, nil)
}

// InitWith applies the base schema and semantic v1, then runs an optional
// extension installer before committing. The callback shares the base schema's
// transaction so a later component failure rolls back the entire upgrade.
func InitWith(ctx context.Context, db *sql.DB, install func(context.Context, *sql.Tx) error) error {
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
	// Require a single writer generation during the dedicated database cutover.
	if version >= 8 && version < len(steps) {
		var occupied bool
		if err = tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT FROM pg_stat_activity
			WHERE datname=current_database() AND pid<>pg_backend_pid() AND backend_type='client backend')`).Scan(&occupied); err != nil {
			return err
		}
		if occupied {
			if version == 8 {
				return errors.New("R1 offline upgrade requires all other database clients to disconnect")
			}
			return errors.New("offline schema upgrade requires all other database clients to disconnect")
		}
	}
	if err = applyMigrations(ctx, tx, version); err != nil {
		return err
	}
	var semantic bool
	if err = tx.QueryRowContext(ctx, "SELECT to_regclass('semantic_schema') IS NOT NULL").Scan(&semantic); err != nil {
		return err
	}
	if !semantic {
		body, err := migrations.ReadFile("migrations/a3_semantic_v1.sql")
		if err != nil {
			return err
		}
		if _, err = tx.ExecContext(ctx, string(body)); err != nil {
			return fmt.Errorf("apply semantic v1: %w", err)
		}
	}
	var inputSizes bool
	if err = tx.QueryRowContext(ctx, "SELECT to_regclass('r1_workflow_input_sizes') IS NOT NULL").Scan(&inputSizes); err != nil {
		return err
	}
	if !inputSizes {
		body, err := migrations.ReadFile("migrations/r1_input_sizes_v1.sql")
		if err != nil {
			return err
		}
		if _, err = tx.ExecContext(ctx, string(body)); err != nil {
			return fmt.Errorf("apply R.1 fixed input sizes: %w", err)
		}
	}
	if err = checkSchema(ctx, tx); err != nil {
		return err
	}
	if install != nil {
		if err = install(ctx, tx); err != nil {
			return err
		}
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
        (SELECT count(*)=1 AND min(version)=1 FROM semantic_schema) AND
        to_regclass('semantic_materials') IS NOT NULL AND to_regclass('semantic_searches') IS NOT NULL AND
        EXISTS (SELECT FROM pg_trigger WHERE tgrelid=to_regclass('semantic_searches') AND tgname='retain_semantic_search' AND tgenabled IN ('O','A')) AND
		NOT EXISTS (SELECT FROM unnest(ARRAY['execution_input_members','execution_output_members','research_output_evidence','research_execution_retests','r1_workflow_inputs','r1_execution_requests','r1_fixture_grants','r1_fixture_grant_events','r1_workflow_input_sets','r1_output_derivations','execution_fixture_attestations']) rel WHERE to_regclass(rel) IS NULL)
        AND NOT EXISTS (SELECT FROM (VALUES ('research_output_evidence','retain_research_output_evidence'),('r1_workflow_inputs','retain_r1_workflow_inputs'),('r1_workflow_input_sizes','retain_r1_input_size'),('r1_workflow_inputs','capture_r1_input_size'),('r1_workflow_input_sets','retain_r1_workflow_input_set'),('r1_output_derivations','retain_r1_output_derivation'),('execution_input_members','retain_execution_input_member'),('execution_output_members','validate_execution_output_member'),('research_execution_retests','validate_execution_retest'),('r1_execution_requests','retain_r1_execution_requests')) t(rel,trig) WHERE NOT EXISTS (SELECT FROM pg_trigger WHERE tgrelid=to_regclass(t.rel) AND tgname=t.trig AND tgenabled IN ('O','A')))
        AND to_regclass('projects') IS NOT NULL AND to_regclass('members') IS NOT NULL AND to_regclass('materials') IS NOT NULL AND to_regclass('evidence') IS NOT NULL AND to_regclass('audit_events') IS NOT NULL
		AND to_regclass('jobs') IS NOT NULL AND to_regclass('project_member_epochs') IS NOT NULL
		AND NOT EXISTS (SELECT FROM unnest(ARRAY['workflow_definitions','workflow_definition_requests','workflow_definition_versions','workflow_runs','workflow_steps','workflow_step_attempts','workflow_checkpoints','workflow_gate_decisions','workflow_operations','jobs_one_per_managed_step_attempt','context_snapshots','context_snapshot_items','context_material_chunks','materials_context_fts_idx','materials_context_name_idx','context_material_identity','context_material_digest_idx','context_search_chunks','context_search_words_idx','context_search_chars_idx']) name WHERE to_regclass(name) IS NULL)
		AND NOT EXISTS (SELECT FROM (VALUES ('jobs','workflow_steps'),('workflow_checkpoints','workflow_step_attempts'),('workflow_steps','workflow_runs'),
			('workflow_gate_decisions','workflow_steps'),('context_snapshot_items','context_snapshots'),('context_material_chunks','materials')) link(child,parent)
			WHERE NOT EXISTS (SELECT FROM pg_constraint WHERE conrelid=to_regclass(link.child) AND confrelid=to_regclass(link.parent) AND contype='f' AND convalidated))
		AND EXISTS (SELECT FROM pg_constraint WHERE conrelid='jobs'::regclass AND conname='jobs_managed_binding_shape' AND convalidated)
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
		AND to_regclass('agent_capability_releases') IS NOT NULL AND to_regclass('agent_capability_release_events') IS NOT NULL
		AND to_regclass('skill_trust_keys') IS NOT NULL AND to_regclass('skill_releases') IS NOT NULL AND to_regclass('skill_release_events') IS NOT NULL
		AND to_regclass('agent_capabilities') IS NOT NULL AND to_regclass('agent_capability_grants') IS NOT NULL
		AND to_regclass('agent_capability_grant_events') IS NOT NULL
		AND to_regclass('agent_tool_executions') IS NOT NULL AND to_regclass('agent_model_invocations') IS NOT NULL
		AND NOT EXISTS (
			SELECT FROM (VALUES ('materials','retain_material'), ('materials','index_context_material'), ('materials','index_context_identity'), ('context_material_chunks','index_context_search_chunk'), ('evidence','retain_evidence'),
				('artifact_versions','retain_artifact_version'), ('graph_node_versions','retain_graph_version'),
				('graph_edges','retain_graph_edge'), ('observation_evidence','retain_evidence_link'),
				('finding_reviews','retain_review'), ('goal_acceptances','retain_acceptance'),
				('artifact_blob_versions','retain_artifact_blob_version'), ('artifact_blob_chunks','retain_artifact_blob_chunk'),
				('finding_evidence_sets','retain_finding_evidence_set'), ('finding_evidence_set_items','retain_finding_evidence_set_item'),
				('agent_profile_versions','retain_agent_profile_version'), ('agent_config_component_versions','retain_agent_config_component_version'),
				('agent_capability_releases','retain_capability_release'), ('agent_capability_release_events','retain_capability_release_event'),
				('skill_release_events','skill_release_events_immutable'), ('skill_releases','skill_release_identity_immutable'), ('skill_trust_keys','skill_trust_identity_immutable'),
				('workflow_definition_versions','retain_workflow_definition_version'), ('workflow_gate_decisions','retain_workflow_gate_decision'),
				('workflow_step_attempts','retain_workflow_step_attempt'), ('workflow_checkpoints','retain_workflow_checkpoint'),
				('context_snapshots','retain_context_snapshot'), ('context_snapshot_items','retain_context_snapshot_item'),
				('members','track_member_epoch'), ('members','invalidate_agent_capability_role')) AS required(tbl,trig)
			WHERE NOT EXISTS (SELECT FROM pg_trigger t WHERE t.tgrelid=to_regclass(required.tbl)
				AND t.tgname=required.trig AND t.tgenabled IN ('O','A')))
		AND EXISTS (SELECT 1 FROM information_schema.columns WHERE table_schema=current_schema() AND table_name='jobs' AND column_name='revision' AND is_nullable='NO')
		AND EXISTS (SELECT 1 FROM information_schema.columns WHERE table_schema=current_schema() AND table_name='jobs' AND column_name='request_key' AND is_nullable='YES')
		AND EXISTS (SELECT 1 FROM information_schema.columns WHERE table_schema=current_schema() AND table_name='jobs' AND column_name='request_actor' AND is_nullable='YES')
		AND EXISTS (SELECT 1 FROM pg_indexes WHERE schemaname=current_schema() AND indexname='jobs_scan_idx')
		AND EXISTS (SELECT 1 FROM pg_indexes WHERE schemaname=current_schema() AND indexname='jobs_request_dedupe')
		AND EXISTS (SELECT 1 FROM information_schema.columns WHERE table_schema=current_schema() AND table_name='r1_fixture_grants' AND column_name='declaration_digest')
		AND EXISTS (SELECT 1 FROM information_schema.columns WHERE table_schema=current_schema() AND table_name='r1_execution_requests' AND column_name='declaration_digest')
		AND EXISTS (SELECT 1 FROM information_schema.tables WHERE table_schema=current_schema() AND table_name='r1_questions')
		AND EXISTS (SELECT 1 FROM information_schema.tables WHERE table_schema=current_schema() AND table_name='r1_question_events')
		AND EXISTS (SELECT FROM information_schema.columns WHERE table_schema=current_schema()
			AND table_name='r1_questions' AND column_name='raised_ref' AND data_type='jsonb' AND is_nullable='YES')
		AND EXISTS (SELECT FROM information_schema.columns WHERE table_schema=current_schema()
			AND table_name='r1_question_events' AND column_name='evidence_ref' AND data_type='jsonb' AND is_nullable='YES')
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
	err = q.QueryRowContext(ctx, `SELECT NOT EXISTS (
		SELECT FROM (VALUES ('workflow_typed_inputs','retain_workflow_typed_input'),
			('workflow_choice_decisions','retain_workflow_choice_decision')) required(tbl,trig)
		WHERE NOT EXISTS (SELECT FROM pg_trigger WHERE tgrelid=to_regclass(required.tbl)
			AND tgname=required.trig AND tgenabled IN ('O','A')))`).Scan(&valid)
	if err == nil && !valid {
		err = errors.New("typed workflow base schema is incomplete")
	}
	if err != nil {
		return err
	}
	return nil
}
