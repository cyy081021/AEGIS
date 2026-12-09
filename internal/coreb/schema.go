package coreb

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
)

const lastCompatibleBase = 18

// EnsureSchema installs prefixed Core-B tables in the base schema. It deliberately
// does not advance aegis_version, so independently developed extensions coexist.
func EnsureSchema(ctx context.Context, db *sql.DB) error {
	var version int
	if err := db.QueryRowContext(ctx, "SELECT version FROM aegis_version").Scan(&version); err != nil {
		return err
	}
	if version < 8 || version > lastCompatibleBase {
		return fmt.Errorf("Core-B requires base schema 8 through %d, got %d", lastCompatibleBase, version)
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err = EnsureSchemaTx(ctx, tx); err != nil {
		return err
	}
	return tx.Commit()
}

// EnsureSchemaTx installs Core-B inside the caller's migration transaction.
func EnsureSchemaTx(ctx context.Context, tx *sql.Tx) error {
	var err error
	if _, err := tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock(hashtextextended('aegis:coreb:migration',0))`); err != nil {
		return err
	}
	var installed bool
	if err = tx.QueryRowContext(ctx, `SELECT to_regclass('coreb_schema_marker') IS NOT NULL`).Scan(&installed); err != nil {
		return err
	}
	if installed {
		if err = CheckSchemaTx(ctx, tx); err != nil {
			return fmt.Errorf("existing Core-B schema is incomplete: %w", err)
		}
		return nil
	} else {
		var partial bool
		if err = tx.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM pg_class WHERE relnamespace=current_schema()::regnamespace AND relname LIKE 'coreb_%' AND relkind IN ('r','p','v','m','S','f'))`).Scan(&partial); err != nil {
			return err
		}
		if partial {
			return errors.New("Core-B schema objects exist without coreb_schema_marker")
		}
	}
	stmts := []string{
		`CREATE TABLE IF NOT EXISTS coreb_schema_marker (singleton boolean PRIMARY KEY DEFAULT true CHECK(singleton), version integer NOT NULL CHECK(version=1))`,
		`INSERT INTO coreb_schema_marker(singleton,version) VALUES(true,1) ON CONFLICT(singleton) DO NOTHING`,
		`CREATE TABLE IF NOT EXISTS coreb_manifests (id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY, project_id bigint NOT NULL REFERENCES projects(id) ON DELETE CASCADE, profile text NOT NULL, profile_version bigint NOT NULL CHECK(profile_version>0), snapshot jsonb NOT NULL, digest text NOT NULL CHECK(digest ~ '^[0-9a-f]{64}$'), created_by text NOT NULL, created_at timestamptz NOT NULL DEFAULT clock_timestamp(), UNIQUE(project_id,id), UNIQUE(project_id,id,profile_version), UNIQUE(project_id,profile,profile_version))`,
		`CREATE TABLE IF NOT EXISTS coreb_manifest_requests (project_id bigint NOT NULL, actor text NOT NULL, request_key text NOT NULL CHECK(length(request_key) BETWEEN 1 AND 100), fingerprint text NOT NULL CHECK(fingerprint ~ '^[0-9a-f]{64}$'), manifest_id bigint NOT NULL, PRIMARY KEY(project_id,actor,request_key), FOREIGN KEY(project_id,manifest_id) REFERENCES coreb_manifests(project_id,id))`,
		`CREATE TABLE IF NOT EXISTS coreb_conversations (id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY, project_id bigint NOT NULL REFERENCES projects(id) ON DELETE CASCADE, actor text NOT NULL, actor_generation bigint NOT NULL DEFAULT 1 CHECK(actor_generation>0), request_key text NOT NULL CHECK(length(request_key) BETWEEN 1 AND 100), fingerprint text NOT NULL CHECK(fingerprint ~ '^[0-9a-f]{64}$'), manifest_id bigint NOT NULL, manifest_version bigint NOT NULL CHECK(manifest_version>0), state text NOT NULL CHECK(state IN ('open','closed')), revision bigint NOT NULL DEFAULT 1 CHECK(revision>0), next_seq bigint NOT NULL DEFAULT 1 CHECK(next_seq>0), created_at timestamptz NOT NULL DEFAULT clock_timestamp(), updated_at timestamptz NOT NULL DEFAULT clock_timestamp(), UNIQUE(project_id,id), UNIQUE(project_id,actor,request_key), FOREIGN KEY(project_id,manifest_id,manifest_version) REFERENCES coreb_manifests(project_id,id,profile_version))`,
		`CREATE TABLE IF NOT EXISTS coreb_messages (project_id bigint NOT NULL, conversation_id bigint NOT NULL, seq bigint NOT NULL CHECK(seq>0), role text NOT NULL CHECK(role IN ('user','assistant')), content text NOT NULL CHECK(length(content) BETWEEN 1 AND 200000), created_at timestamptz NOT NULL DEFAULT clock_timestamp(), PRIMARY KEY(project_id,conversation_id,seq), FOREIGN KEY(project_id,conversation_id) REFERENCES coreb_conversations(project_id,id) ON DELETE CASCADE)`,
		`CREATE TABLE IF NOT EXISTS coreb_invocations (id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY, project_id bigint NOT NULL, conversation_id bigint NOT NULL, request_key text NOT NULL CHECK(length(request_key) BETWEEN 1 AND 100), fingerprint text NOT NULL CHECK(fingerprint ~ '^[0-9a-f]{64}$'), user_seq bigint NOT NULL, source_count integer NOT NULL CHECK(source_count BETWEEN 1 AND 256), state text NOT NULL CHECK(state IN ('accepted','running','succeeded','refused','invalid_output','provider_error','timed_out','cancelled','revoked','unknown')), context_digest text NOT NULL CHECK(context_digest ~ '^[0-9a-f]{64}$'), provider text NOT NULL, model text NOT NULL, prompt text NOT NULL, user_data text NOT NULL, effective_messages text NOT NULL, input_sha256 text NOT NULL CHECK(input_sha256 ~ '^[0-9a-f]{64}$'), actor_generation bigint NOT NULL CHECK(actor_generation>0), model_generation bigint NOT NULL CHECK(model_generation>0), grant_generation bigint NOT NULL CHECK(grant_generation>0), created_at timestamptz NOT NULL DEFAULT clock_timestamp(), finished_at timestamptz, UNIQUE(project_id,id), UNIQUE(project_id,conversation_id,request_key), FOREIGN KEY(project_id,conversation_id,user_seq) REFERENCES coreb_messages(project_id,conversation_id,seq))`,
		`CREATE INDEX IF NOT EXISTS coreb_messages_page ON coreb_messages(project_id,conversation_id,seq)`,
		`CREATE INDEX IF NOT EXISTS coreb_invocations_page ON coreb_invocations(project_id,conversation_id,id)`,
		`CREATE UNIQUE INDEX IF NOT EXISTS coreb_one_pending_turn ON coreb_invocations(project_id,conversation_id) WHERE state IN ('accepted','running')`,
		`ALTER TABLE coreb_invocations ADD COLUMN IF NOT EXISTS source_refs jsonb NOT NULL DEFAULT '[]'::jsonb`,
		`ALTER TABLE coreb_conversations ADD COLUMN IF NOT EXISTS stop_request_key text`,
		`ALTER TABLE coreb_conversations ADD COLUMN IF NOT EXISTS stop_fingerprint text`,
		`ALTER TABLE coreb_invocations ADD COLUMN IF NOT EXISTS source_count integer NOT NULL DEFAULT 1 CHECK(source_count BETWEEN 1 AND 256)`,
		`ALTER TABLE coreb_invocations ADD COLUMN IF NOT EXISTS user_data text NOT NULL DEFAULT ''`,
		`ALTER TABLE coreb_invocations ADD COLUMN IF NOT EXISTS effective_messages text NOT NULL DEFAULT '[]'`,
		`ALTER TABLE coreb_invocations ADD COLUMN IF NOT EXISTS input_sha256 text NOT NULL DEFAULT '0000000000000000000000000000000000000000000000000000000000000000'`,
		`ALTER TABLE coreb_invocations ADD COLUMN IF NOT EXISTS actor_generation bigint NOT NULL DEFAULT 1`,
		`ALTER TABLE coreb_invocations ADD COLUMN IF NOT EXISTS model_generation bigint NOT NULL DEFAULT 1`,
		`ALTER TABLE coreb_conversations ADD COLUMN IF NOT EXISTS actor_generation bigint NOT NULL DEFAULT 1`,
		`DO $$ BEGIN IF NOT EXISTS(SELECT 1 FROM pg_trigger WHERE tgname='retain_coreb_manifest' AND tgrelid='coreb_manifests'::regclass AND NOT tgisinternal) THEN CREATE TRIGGER retain_coreb_manifest BEFORE UPDATE OR DELETE ON coreb_manifests FOR EACH ROW EXECUTE FUNCTION aegis_retain_context_snapshot(); END IF; END $$`,
		`DO $$ BEGIN IF NOT EXISTS(SELECT 1 FROM pg_trigger WHERE tgname='retain_coreb_message' AND tgrelid='coreb_messages'::regclass AND NOT tgisinternal) THEN CREATE TRIGGER retain_coreb_message BEFORE UPDATE OR DELETE ON coreb_messages FOR EACH ROW EXECUTE FUNCTION aegis_retain_context_snapshot(); END IF; END $$`,
	}
	for _, q := range stmts {
		if _, err = tx.ExecContext(ctx, q); err != nil {
			return err
		}
	}
	var current int
	if err = tx.QueryRowContext(ctx, "SELECT version FROM coreb_schema_marker WHERE singleton").Scan(&current); err != nil {
		return err
	}
	if current != 1 {
		return errors.New("unsupported Core-B schema version")
	}
	return nil
}

// CheckSchema is read-only and is used by serve after the normal base check.
func CheckSchema(ctx context.Context, db *sql.DB) error {
	return checkCoreBSchema(ctx, db)
}

type corebSchemaQueryer interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

func checkCoreBSchema(ctx context.Context, q corebSchemaQueryer) error {
	var version int
	if err := q.QueryRowContext(ctx, `SELECT version FROM aegis_version`).Scan(&version); err != nil {
		return err
	}
	if version < 8 || version > lastCompatibleBase {
		return fmt.Errorf("Core-B requires base schema 8 through %d, got %d", lastCompatibleBase, version)
	}
	var ok bool
	err := q.QueryRowContext(ctx, `SELECT (SELECT count(*)=1 AND min(version)=1 FROM coreb_schema_marker)
	 AND to_regclass('coreb_manifests') IS NOT NULL AND to_regclass('coreb_manifest_requests') IS NOT NULL
	 AND to_regclass('coreb_conversations') IS NOT NULL AND to_regclass('coreb_messages') IS NOT NULL
	 AND to_regclass('coreb_invocations') IS NOT NULL
	 AND EXISTS(SELECT 1 FROM pg_trigger WHERE tgname='retain_coreb_manifest' AND tgrelid='coreb_manifests'::regclass AND tgenabled IN ('O','A'))
	 AND EXISTS(SELECT 1 FROM pg_trigger WHERE tgname='retain_coreb_message' AND tgrelid='coreb_messages'::regclass AND tgenabled IN ('O','A'))
	 AND NOT EXISTS (SELECT FROM (VALUES ('coreb_invocations','source_refs'),('coreb_invocations','effective_messages'),('coreb_invocations','input_sha256'),('coreb_invocations','actor_generation'),('coreb_conversations','actor_generation')) AS required(tbl,col)
	   WHERE NOT EXISTS (SELECT FROM information_schema.columns c WHERE c.table_schema=current_schema() AND c.table_name=required.tbl AND c.column_name=required.col AND c.is_nullable='NO'))
	 AND EXISTS (SELECT 1 FROM pg_indexes WHERE schemaname=current_schema() AND indexname='coreb_one_pending_turn' AND indexdef LIKE 'CREATE UNIQUE INDEX%')`).Scan(&ok)
	if err != nil {
		return err
	}
	if !ok {
		return errors.New("Core-B schema version 1 is incomplete")
	}
	return nil
}
