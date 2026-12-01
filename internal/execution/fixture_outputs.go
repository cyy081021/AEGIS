package execution

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"

	"github.com/cyy081021/AEGIS/internal/artifact"
	"github.com/cyy081021/AEGIS/internal/platform"
	"github.com/cyy081021/AEGIS/internal/r1fixture"
)

func saveFixtureOutputs(ctx context.Context, tx *sql.Tx, a attempt, r r1fixture.Result) (int64, int64, error) {
	outputs := []struct {
		role string
		data []byte
	}{{"stdout", r.Stdout}, {"stderr", r.Stderr}}
	if r.Observation != nil {
		outputs = append(outputs, struct {
			role string
			data []byte
		}{"parsed", r.Observation})
	}
	var primary int64
	for _, o := range outputs {
		data := o.data
		if data == nil {
			data = []byte{}
		}
		meta, e := artifact.RecordOutputTx(ctx, tx, a.project, a.material, o.role, data)
		if e != nil {
			return 0, 0, e
		}
		_, e = tx.ExecContext(ctx, `INSERT INTO execution_output_members(project_id,execution_id,role,ordinal,artifact_id,artifact_version,byte_length) VALUES($1,$2,$3,0,$4,1,$5)`, a.project, a.id, o.role, meta.ID, len(data))
		if e != nil {
			return 0, 0, e
		}
		if e = recordFixtureParents(ctx, tx, a, o.role); e != nil {
			return 0, 0, e
		}
		if o.role == "stdout" || (o.role == "parsed" && a.outputMode == r1fixture.ModeInspect) {
			primary = meta.ID
		}
	}
	var evidence int64
	err := tx.QueryRowContext(ctx, `INSERT INTO evidence(project_id,material_id,note) VALUES($1,$2,$3) RETURNING id`, a.project, a.material, fmt.Sprintf("Fixture capture from execution %d, artifact %d v1. Engineering record.", a.id, primary)).Scan(&evidence)
	if err != nil {
		return 0, 0, err
	}
	manifest, err := json.Marshal(map[string]any{"stdout_truncated": r.StdoutTruncated, "stderr_truncated": r.StderrTruncated, "exit_code": r.ExitCode, "workflow_run_id": a.fixture.Run, "attestation_kind": "engineering_capture", "declaration_sha256": a.declarationDigest})
	if err != nil {
		return 0, 0, err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO execution_fixture_attestations(project_id,execution_id,fixture_sha256,adapter,adapter_version,manifest,attested_by) VALUES($1,$2,$3,$4,$5,$6,$7)`, a.project, a.id, r.ProgramSHA256, a.fixture.Tool, a.adapterVersion, string(manifest), a.actor)
	return primary, evidence, err
}

// Every parent is recorded as a concrete member in this execution. Decoding a
// process result reads stdout. The ELF record also binds its examined image and protocol.
func recordFixtureParents(ctx context.Context, tx *sql.Tx, a attempt, role string) error {
	recipe := a.fixture.Tool + "/capture@1"
	if a.outputMode == r1fixture.ModeInspect {
		recipe = a.fixture.Tool + "/inspect@2"
	}
	if role == "parsed" {
		decodeRecipe := a.fixture.Tool + "/decode@1"
		if a.outputMode == r1fixture.ModeInspect {
			decodeRecipe = recipe
		}
		_, err := tx.ExecContext(ctx, `INSERT INTO r1_output_derivations(project_id,execution_id,output_role,output_ordinal,recipe,raw_role,raw_ordinal)
			VALUES($1,$2,'parsed',0,$3,'stdout',0)`, a.project, a.id, decodeRecipe)
		if err != nil || a.outputMode != r1fixture.ModeInspect {
			return err
		}
	}
	_, err := tx.ExecContext(ctx, `INSERT INTO r1_output_derivations(project_id,execution_id,output_role,output_ordinal,recipe,input_role,input_ordinal)
		SELECT project_id,execution_id,$3,0,$4,role,ordinal FROM execution_input_members WHERE project_id=$1 AND execution_id=$2`,
		a.project, a.id, role, recipe)
	return err
}

// ReadFixture exposes recorded relationships only. An old checksum run has no R.1 request.
func (m *Manager) ReadFixture(ctx context.Context, p, id int64) (json.RawMessage, error) {
	tx, e := m.db.BeginTx(ctx, nil)
	if e != nil {
		return nil, e
	}
	defer tx.Rollback()
	if e = platform.Authorize(ctx, tx, p, "viewer"); e != nil {
		return nil, e
	}
	var out json.RawMessage
	e = tx.QueryRowContext(ctx, `SELECT jsonb_build_object('execution_id',x.execution_id,'run_id',x.run_id,'tool',x.tool,'deployment_sha256',x.deployment_digest,'state',e.state,'reason',e.reason,'exit_code',e.exit_code,'evidence_id',e.evidence_id,'input_members',
 (SELECT coalesce(jsonb_agg(to_jsonb(i)||jsonb_build_object('sha256',encode(v.sha256,'hex'),'byte_length',b.byte_length) ORDER BY i.ordinal),'[]')
  FROM execution_input_members i JOIN artifact_versions v ON (v.project_id,v.artifact_id,v.version)=(i.project_id,i.artifact_id,i.artifact_version)
  LEFT JOIN (r1_workflow_inputs w JOIN r1_workflow_input_sizes b USING (project_id,run_id,ordinal))
    ON (w.project_id,w.run_id,w.ordinal,w.role,w.artifact_id,w.artifact_version)=(x.project_id,x.run_id,i.ordinal,i.role,i.artifact_id,i.artifact_version)
  WHERE i.project_id=x.project_id AND i.execution_id=x.execution_id),'output_members',
 (SELECT coalesce(jsonb_agg(to_jsonb(o)||jsonb_build_object('sha256',encode(v.sha256,'hex')) ORDER BY o.role,o.ordinal),'[]') FROM execution_output_members o JOIN artifact_versions v ON (v.project_id,v.artifact_id,v.version)=(o.project_id,o.artifact_id,o.artifact_version) WHERE o.project_id=x.project_id AND o.execution_id=x.execution_id), 'derivations',(SELECT coalesce(jsonb_agg(jsonb_strip_nulls(to_jsonb(d)-'project_id'-'execution_id'-'id') ORDER BY d.output_role,d.input_ordinal,d.raw_ordinal),'[]') FROM r1_output_derivations d WHERE d.project_id=x.project_id AND d.execution_id=x.execution_id),
 'environment_id',e.environment_id,'engineering_receipt',(SELECT manifest || jsonb_build_object('adapter',adapter,'adapter_version',adapter_version,'fixture_sha256',fixture_sha256,'recorded_by',attested_by) FROM execution_fixture_attestations WHERE project_id=x.project_id AND execution_id=x.execution_id LIMIT 1))
 FROM r1_execution_requests x JOIN executions e ON (e.project_id,e.id)=(x.project_id,x.execution_id) WHERE x.project_id=$1 AND x.execution_id=$2`, p, id).Scan(&out)
	if e != nil {
		return nil, e
	}
	return out, tx.Commit()
}
