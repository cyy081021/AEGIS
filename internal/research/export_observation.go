package research

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"fmt"

	"github.com/cyy081021/AEGIS/internal/platform"
	"github.com/cyy081021/AEGIS/internal/r1fixture"
)

// ExecutionObservation identifies a neutral observation of a fixed R.1
// execution and the exact stdout bytes from which it was recorded.
type ExecutionObservation struct {
	ObservationID    int64  `json:"observation_id"`
	EvidenceID       int64  `json:"evidence_id"`
	OutputEvidenceID int64  `json:"output_evidence_id"`
	ArtifactID       int64  `json:"artifact_id"`
	ArtifactVersion  int64  `json:"artifact_version"`
	ByteLength       int64  `json:"byte_length"`
	ExitCode         int64  `json:"exit_code"`
	SHA256           string `json:"sha256"`
	Label            string `json:"label"`
}

// RecordFixedExecutionObservationTx records exact stdout from a completed,
// scoped fixture execution. The caller owns the transaction and must already hold
// the B03 run lock; all rows written here participate in that transaction.
func RecordFixedExecutionObservationTx(ctx context.Context, tx *sql.Tx, project, execution int64, expectedTool string) (ExecutionObservation, error) {
	var out ExecutionObservation
	if ctx == nil || tx == nil || project <= 0 || execution <= 0 {
		return out, platform.ErrInvalid
	}
	if err := platform.Authorize(ctx, tx, project, "editor"); err != nil {
		return out, err
	}
	actor := platform.Actor(ctx)
	var executionActor, state, tool, role string
	var exitCode sql.NullInt64
	var artifactID, artifactVersion, byteLength int64
	var content, digest []byte
	var evidenceID int64
	err := tx.QueryRowContext(ctx, `
SELECT x.actor,x.state,x.exit_code,r.tool,o.role,o.artifact_id,o.artifact_version,o.byte_length,
       v.content,v.sha256,x.evidence_id
FROM executions x
JOIN r1_execution_requests r ON (r.project_id,r.execution_id)=(x.project_id,x.id)
JOIN workflow_runs wr ON (wr.project_id,wr.id)=(r.project_id,r.run_id)
JOIN workflow_definition_versions wv ON (wv.project_id,wv.definition_id,wv.version)=(wr.project_id,wr.definition_id,wr.definition_version)
JOIN execution_output_members o ON (o.project_id,o.execution_id,o.role,o.ordinal)=(x.project_id,x.id,'stdout',0)
JOIN artifact_versions v ON (v.project_id,v.artifact_id,v.version)=(o.project_id,o.artifact_id,o.artifact_version)
WHERE x.project_id=$1 AND x.id=$2 AND wv.contract_version=2`, project, execution).
		Scan(&executionActor, &state, &exitCode, &tool, &role, &artifactID, &artifactVersion, &byteLength, &content, &digest, &evidenceID)
	if err != nil {
		return out, err
	}
	if executionActor != actor || state != "succeeded" || !exitCode.Valid || exitCode.Int64 != 0 ||
		tool != expectedTool || role != "stdout" || evidenceID <= 0 ||
		byteLength != int64(len(content)) || len(digest) != 32 {
		return out, platform.ErrInvalid
	}
	var exact bool
	if err := tx.QueryRowContext(ctx, `SELECT evidence_id=$5 AND finished_at IS NOT NULL AND (
       ($6<>'b-elf-structure' AND output_artifact_id=$3 AND output_version=$4)
       OR ($6='b-elf-structure' AND EXISTS (
         SELECT FROM execution_output_members parsed WHERE parsed.project_id=$1 AND parsed.execution_id=$2
           AND parsed.role='parsed' AND parsed.ordinal=0 AND parsed.artifact_id=executions.output_artifact_id
           AND parsed.artifact_version=executions.output_version)))
       FROM executions WHERE project_id=$1 AND id=$2`, project, execution, artifactID, artifactVersion, evidenceID, tool).Scan(&exact); err != nil {
		return out, err
	}
	if !exact {
		return out, platform.ErrInvalid
	}
	actualDigest := sha256.Sum256(content)
	if string(actualDigest[:]) != string(digest) {
		return out, platform.ErrInvalid
	}
	out.ArtifactID, out.ArtifactVersion, out.ByteLength, out.ExitCode = artifactID, artifactVersion, byteLength, exitCode.Int64
	out.SHA256 = hex.EncodeToString(digest)
	out.EvidenceID = evidenceID
	prefix, name := "b03-export-execution-", "Exporter"
	if tool == r1fixture.ToolBStructure || tool == r1fixture.ToolBCounter {
		prefix, name = "b04-counter-execution-", "Counter"
	}
	out.Label = fmt.Sprintf("%s process state: %s; process exit code: %d; stdout bytes: %d", name, state, out.ExitCode, byteLength)
	nodeKey := fmt.Sprintf("%s%d", prefix, execution)
	var existingID, existingVersion, existingArtifact, existingArtifactVersion int64
	var existingLabel string
	err = tx.QueryRowContext(ctx, `SELECT n.id,v.version,v.artifact_id,v.artifact_version,v.label
FROM graph_nodes n JOIN graph_node_versions v ON (v.project_id,v.node_id)=(n.project_id,n.id)
WHERE n.project_id=$1 AND n.graph='exploration' AND n.kind='observation' AND n.node_key=$2`, project, nodeKey).
		Scan(&existingID, &existingVersion, &existingArtifact, &existingArtifactVersion, &existingLabel)
	if err != nil && err != sql.ErrNoRows {
		return ExecutionObservation{}, err
	}
	if err == sql.ErrNoRows {
		if err = tx.QueryRowContext(ctx, `INSERT INTO graph_nodes(project_id,graph,kind,node_key)
VALUES($1,'exploration','observation',$2) RETURNING id`, project, nodeKey).Scan(&existingID); err != nil {
			return ExecutionObservation{}, err
		}
		existingVersion, existingArtifact, existingArtifactVersion, existingLabel = 1, artifactID, artifactVersion, out.Label
		if _, err = tx.ExecContext(ctx, `INSERT INTO graph_node_versions(project_id,node_id,version,graph,label,artifact_id,artifact_version)
VALUES($1,$2,1,'exploration',$3,$4,$5)`, project, existingID, out.Label, artifactID, artifactVersion); err != nil {
			return ExecutionObservation{}, err
		}
	}
	if existingVersion != 1 || existingArtifact != artifactID || existingArtifactVersion != artifactVersion || existingLabel != out.Label {
		return ExecutionObservation{}, platform.ErrConflict
	}
	out.ObservationID = existingID
	var linkID int64
	err = tx.QueryRowContext(ctx, `INSERT INTO observation_evidence(project_id,evidence_id,observation_id,observation_version)
VALUES($1,$2,$3,1) ON CONFLICT(project_id,evidence_id,observation_id,observation_version) DO NOTHING RETURNING id`,
		project, evidenceID, existingID).Scan(&linkID)
	if err == sql.ErrNoRows {
		err = tx.QueryRowContext(ctx, `SELECT id FROM observation_evidence WHERE project_id=$1 AND evidence_id=$2 AND observation_id=$3 AND observation_version=1`, project, evidenceID, existingID).Scan(&linkID)
	}
	if err != nil {
		return ExecutionObservation{}, err
	}
	if err = tx.QueryRowContext(ctx, `INSERT INTO research_output_evidence(project_id,execution_id,output_role,output_ordinal,evidence_id,observation_id,observation_version,link_id,byte_start,byte_end,created_by)
VALUES($1,$2,'stdout',0,$3,$4,1,$5,0,$6,$7) ON CONFLICT DO NOTHING RETURNING id`,
		project, execution, evidenceID, existingID, linkID, byteLength, actor).Scan(&out.OutputEvidenceID); err == sql.ErrNoRows {
		err = tx.QueryRowContext(ctx, `SELECT id FROM research_output_evidence
WHERE project_id=$1 AND execution_id=$2 AND output_role='stdout' AND output_ordinal=0 AND link_id=$3 AND byte_start=0 AND byte_end=$4`, project, execution, linkID, byteLength).Scan(&out.OutputEvidenceID)
	}
	if err != nil {
		return ExecutionObservation{}, err
	}
	return out, nil
}
