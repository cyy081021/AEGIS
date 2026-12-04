package coreb

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/cyy081021/AEGIS/internal/agentruntime"
	"github.com/cyy081021/AEGIS/internal/modelcapacity"
)

// The Provider component has a separate additive table. It does not reserve a
// fixed_context_schema number used by Context Manager migrations.
func EnsureProviderLedgerTx(ctx context.Context, tx *sql.Tx) error {
	_, err := tx.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS coreb_provider_dispatches (
		project_id bigint NOT NULL,
		invocation_id bigint NOT NULL,
		version smallint NOT NULL DEFAULT 1 CHECK (version=1),
		deployment jsonb NOT NULL CHECK (jsonb_typeof(deployment)='object'),
		request_body bytea NOT NULL,
		request_sha256 text NOT NULL CHECK (request_sha256=encode(sha256(request_body),'hex')),
		receipt jsonb CHECK (jsonb_typeof(receipt)='object'),
		PRIMARY KEY (project_id,invocation_id),
		FOREIGN KEY (project_id,invocation_id) REFERENCES coreb_invocations(project_id,id)
	);
	CREATE OR REPLACE FUNCTION retain_coreb_provider_dispatch() RETURNS trigger LANGUAGE plpgsql AS $$
	BEGIN
		IF TG_OP='DELETE' THEN RAISE EXCEPTION 'provider dispatch evidence is immutable'; END IF;
		IF OLD.receipt IS NOT NULL OR NEW.receipt IS NULL OR
		   (to_jsonb(NEW) - 'receipt') IS DISTINCT FROM (to_jsonb(OLD) - 'receipt') THEN
			RAISE EXCEPTION 'provider dispatch evidence is immutable';
		END IF;
		RETURN NEW;
	END $$;
	CREATE OR REPLACE TRIGGER retain_coreb_provider_dispatch BEFORE UPDATE OR DELETE ON coreb_provider_dispatches
		FOR EACH ROW EXECUTE FUNCTION retain_coreb_provider_dispatch()`)
	if err != nil {
		return err
	}
	// CREATE IF NOT EXISTS cannot upgrade the original inline 64 KiB check.
	// Replace it transactionally without rewriting any archived requests.
	_, err = tx.ExecContext(ctx, fmt.Sprintf(`ALTER TABLE coreb_provider_dispatches
		DROP CONSTRAINT IF EXISTS coreb_provider_dispatches_request_body_check,
		DROP CONSTRAINT IF EXISTS coreb_provider_request_bytes,
		ADD CONSTRAINT coreb_provider_request_bytes CHECK (octet_length(request_body) BETWEEN 1 AND %d)`, agentruntime.MaxCloudRequestBytes))
	return err
}

func CheckProviderLedger(ctx context.Context, db *sql.DB) error {
	var ready bool
	err := db.QueryRowContext(ctx, `SELECT EXISTS (SELECT FROM pg_trigger
		WHERE tgrelid=to_regclass('coreb_provider_dispatches') AND tgname='retain_coreb_provider_dispatch'
		AND tgenabled IN ('O','A'))
		AND NOT EXISTS (SELECT FROM (VALUES ('deployment','jsonb'::regtype),('request_body','bytea'::regtype),
			('request_sha256','text'::regtype),('receipt','jsonb'::regtype)) c(name, kind)
			WHERE NOT EXISTS (SELECT FROM pg_attribute WHERE attrelid=to_regclass('coreb_provider_dispatches')
				AND attname=c.name AND atttypid=c.kind AND NOT attisdropped))
		AND NOT EXISTS (SELECT FROM pg_constraint WHERE conrelid=to_regclass('coreb_provider_dispatches')
			AND conname='coreb_provider_dispatches_request_body_check')
		AND EXISTS (SELECT FROM pg_constraint WHERE conrelid=to_regclass('coreb_provider_dispatches')
			AND conname='coreb_provider_request_bytes' AND contype='c' AND convalidated
			AND pg_get_constraintdef(oid)=$1)`, fmt.Sprintf("CHECK (((octet_length(request_body) >= 1) AND (octet_length(request_body) <= %d)))", agentruntime.MaxCloudRequestBytes)).Scan(&ready)
	if err != nil || !ready {
		return errors.New("incomplete provider dispatch ledger (run migrate)")
	}
	return nil
}

type capacityGate interface {
	Digest() string
	Check(context.Context, []byte) (modelcapacity.Report, error)
}

func (s Store) capacityFor(provider string) capacityGate {
	if d, ok := agentruntime.CloudInfo(s.Providers[provider]); ok && agentruntime.CloudReady(s.Providers[provider]) {
		return d
	}
	if provider == "local" && s.Capacity != nil {
		return s.Capacity
	}
	return nil
}

func recordCloudDispatch(ctx context.Context, tx *sql.Tx, p pending, d agentruntime.CloudDeployment, wire []byte) error {
	deployment, err := json.Marshal(d)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO coreb_provider_dispatches(project_id,invocation_id,deployment,request_body,request_sha256)
		VALUES($1,$2,$3::jsonb,$4,$5)`, p.project, p.invocation, string(deployment), wire, requestHash(wire))
	return err
}

func recordCloudResponse(ctx context.Context, tx *sql.Tx, p pending, receipt *agentruntime.CloudReceipt) error {
	if receipt == nil {
		return nil
	}
	body, err := json.Marshal(receipt)
	if err != nil {
		return err
	}
	n, err := tx.ExecContext(ctx, `UPDATE coreb_provider_dispatches SET receipt=$3::jsonb
		WHERE project_id=$1 AND invocation_id=$2 AND receipt IS NULL`, p.project, p.invocation, string(body))
	if err != nil {
		return err
	}
	count, err := n.RowsAffected()
	if err == nil && count != 1 {
		return errors.New("provider response missing dispatch checkpoint")
	}
	return err
}
