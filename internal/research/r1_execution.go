package research

import (
	"context"
	"database/sql"
	"encoding/json"
	"strings"

	"github.com/cyy081021/AEGIS/internal/platform"
)

// OutputEvidence binds an existing observation/evidence link to one exact
// execution output member. Byte offsets are zero-based half-open ranges.
type OutputEvidence struct {
	ID                 int64  `json:"id"`
	ExecutionID        int64  `json:"execution_id"`
	OutputRole         string `json:"output_role"`
	OutputOrdinal      int    `json:"output_ordinal"`
	EvidenceID         int64  `json:"evidence_id"`
	ObservationID      int64  `json:"observation_id"`
	ObservationVersion int64  `json:"observation_version"`
	LinkID             int64  `json:"link_id"`
	ByteStart          *int64 `json:"byte_start"`
	ByteEnd            *int64 `json:"byte_end"`
	CreatedBy          string `json:"created_by"`
}

// ExecutionRetest records the immutable engineering comparison for an
// existing Finding. It does not change the Finding or substitute for Review.
type ExecutionRetestRequest struct {
	AffectedExecutionID     int64  `json:"affected_execution_id"`
	RetestExecutionID       int64  `json:"retest_execution_id"`
	AffectedArtifactID      int64  `json:"affected_artifact_id"`
	AffectedArtifactVersion int64  `json:"affected_artifact_version"`
	RetestedArtifactID      int64  `json:"retested_artifact_id"`
	RetestedArtifactVersion int64  `json:"retested_artifact_version"`
	ProtocolArtifactID      int64  `json:"protocol_artifact_id"`
	ProtocolArtifactVersion int64  `json:"protocol_artifact_version"`
	Condition               string `json:"condition"`
	Verdict                 string `json:"verdict"`
	Rationale               string `json:"rationale"`
}

func (s Store) CreateExecutionRetest(ctx context.Context, project, finding int64, req ExecutionRetestRequest) (int64, error) {
	if project <= 0 || finding <= 0 || req.AffectedExecutionID <= 0 || req.RetestExecutionID <= 0 || req.AffectedExecutionID == req.RetestExecutionID || req.AffectedArtifactID <= 0 || req.AffectedArtifactVersion <= 0 || req.RetestedArtifactID <= 0 || req.RetestedArtifactVersion <= 0 || req.ProtocolArtifactID <= 0 || req.ProtocolArtifactVersion <= 0 || len(strings.TrimSpace(req.Condition)) == 0 || len(req.Condition) > 2000 || len(strings.TrimSpace(req.Rationale)) == 0 || len(req.Rationale) > 4000 || (req.Verdict != "conforms" && req.Verdict != "does_not_conform" && req.Verdict != "undetermined") {
		return 0, platform.ErrInvalid
	}
	return write(ctx, s, project, "editor", "research.execution_retest.create", func(tx *sql.Tx) (int64, error) {
		var oldState, newState string
		var oldFinished, newFinished sql.NullTime
		if err := tx.QueryRowContext(ctx, `SELECT state,finished_at FROM executions WHERE project_id=$1 AND id=$2`, project, req.AffectedExecutionID).Scan(&oldState, &oldFinished); err != nil {
			return 0, err
		}
		if err := tx.QueryRowContext(ctx, `SELECT state,finished_at FROM executions WHERE project_id=$1 AND id=$2`, project, req.RetestExecutionID).Scan(&newState, &newFinished); err != nil {
			return 0, err
		}
		var ready bool
		if err := tx.QueryRowContext(ctx, `SELECT
 $1 IN ('succeeded','failed') AND $2 IN ('succeeded','failed') AND $3::timestamptz IS NOT NULL AND $4::timestamptz IS NOT NULL
 AND EXISTS(SELECT 1 FROM r1_execution_requests WHERE (project_id,execution_id)=(e1.project_id,e1.id))
 AND EXISTS(SELECT 1 FROM r1_execution_requests WHERE (project_id,execution_id)=(e2.project_id,e2.id))
 AND EXISTS(SELECT 1 FROM execution_output_members WHERE project_id=e1.project_id AND execution_id=e1.id AND role IN ('stdout','stderr') AND byte_length>0)
 AND EXISTS(SELECT 1 FROM execution_output_members WHERE project_id=e2.project_id AND execution_id=e2.id AND role IN ('stdout','stderr') AND byte_length>0)
 AND (v1.runtime_os,v1.arch,v1.cpu_count,v1.slots,v1.conditions) IS NOT DISTINCT FROM (v2.runtime_os,v2.arch,v2.cpu_count,v2.slots,v2.conditions)
 FROM executions e1 JOIN executions e2 ON e1.project_id=e2.project_id
 JOIN execution_environments v1 ON v1.id=e1.environment_id JOIN execution_environments v2 ON v2.id=e2.environment_id
 WHERE (e1.project_id,e1.id)=( $5,$6) AND (e2.project_id,e2.id)=($5,$7)`, oldState, newState, oldFinished, newFinished, project, req.AffectedExecutionID, req.RetestExecutionID).Scan(&ready); err != nil {
			return 0, err
		}
		if !ready || (req.Verdict == "conforms" && newState != "succeeded") {
			return 0, platform.ErrConflict
		}
		var id int64
		err := tx.QueryRowContext(ctx, `INSERT INTO research_execution_retests(project_id,finding_id,affected_execution_id,retest_execution_id,affected_artifact_id,affected_artifact_version,retested_artifact_id,retested_artifact_version,protocol_artifact_id,protocol_artifact_version,condition,verdict,rationale,actor)
VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14) RETURNING id`, project, finding, req.AffectedExecutionID, req.RetestExecutionID, req.AffectedArtifactID, req.AffectedArtifactVersion, req.RetestedArtifactID, req.RetestedArtifactVersion, req.ProtocolArtifactID, req.ProtocolArtifactVersion, strings.TrimSpace(req.Condition), req.Verdict, strings.TrimSpace(req.Rationale), platform.Actor(ctx)).Scan(&id)
		return id, err
	})
}

func (s Store) ListExecutionRetests(ctx context.Context, project, finding, after int64, limit int) (Page, error) {
	if project <= 0 || finding <= 0 || after < 0 || limit < 1 || limit > 100 {
		return Page{}, platform.ErrInvalid
	}
	return inProject(ctx, s, project, "viewer", func(tx *sql.Tx) (Page, error) {
		rows, err := tx.QueryContext(ctx, `SELECT id,to_jsonb(research_execution_retests) FROM research_execution_retests WHERE project_id=$1 AND finding_id=$2 AND id>$3 ORDER BY id LIMIT $4`, project, finding, after, limit+1)
		if err != nil {
			return Page{}, err
		}
		defer rows.Close()
		page := Page{Items: []json.RawMessage{}}
		var last int64
		for rows.Next() {
			var id int64
			var obj json.RawMessage
			if err = rows.Scan(&id, &obj); err != nil {
				return Page{}, err
			}
			if len(page.Items) == limit {
				page.Next = &last
				break
			}
			last = id
			page.Items = append(page.Items, obj)
		}
		return page, rows.Err()
	})
}

func validOutputRange(start, end *int64) bool {
	if (start == nil) != (end == nil) {
		return false
	}
	return start == nil || (*start >= 0 && *end >= *start)
}

// BindOutputEvidence records a human-selected link to existing evidence.
// It does not infer byte ranges or create evidence from an execution result.
func (s Store) BindOutputEvidence(ctx context.Context, project, execution int64, role string, ordinal int, evidence, observation, version, link int64, start, end *int64) (int64, error) {
	if project <= 0 || execution <= 0 || evidence <= 0 || observation <= 0 || version <= 0 || link <= 0 || ordinal < 0 || role == "" || len(role) > 80 || !validOutputRange(start, end) {
		return 0, platform.ErrInvalid
	}
	return write(ctx, s, project, "editor", "research.output_evidence.bind", func(tx *sql.Tx) (int64, error) {
		var id int64
		err := tx.QueryRowContext(ctx, `INSERT INTO research_output_evidence(project_id,execution_id,output_role,output_ordinal,evidence_id,observation_id,observation_version,link_id,byte_start,byte_end,created_by)
VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11) ON CONFLICT DO NOTHING RETURNING id`, project, execution, role, ordinal, evidence, observation, version, link, start, end, platform.Actor(ctx)).Scan(&id)
		if err == nil {
			return id, nil
		}
		if err != sql.ErrNoRows {
			return 0, err
		}
		err = tx.QueryRowContext(ctx, `SELECT id FROM research_output_evidence WHERE project_id=$1 AND execution_id=$2 AND output_role=$3 AND output_ordinal=$4 AND link_id=$5 AND byte_start IS NOT DISTINCT FROM $6 AND byte_end IS NOT DISTINCT FROM $7`, project, execution, role, ordinal, link, start, end).Scan(&id)
		return id, err
	})
}

func (s Store) OutputEvidenceList(ctx context.Context, project, execution int64, after int64, limit int) (Page, error) {
	if after < 0 || limit < 1 || limit > 100 {
		return Page{}, platform.ErrInvalid
	}
	return inProject(ctx, s, project, "viewer", func(tx *sql.Tx) (Page, error) {
		rows, err := tx.QueryContext(ctx, `SELECT id,to_jsonb(research_output_evidence) FROM research_output_evidence
WHERE project_id=$1 AND execution_id=$2 AND id>$3 ORDER BY id LIMIT $4`, project, execution, after, limit+1)
		if err != nil {
			return Page{}, err
		}
		defer rows.Close()
		page := Page{Items: []json.RawMessage{}}
		var last int64
		for rows.Next() {
			var id int64
			var obj json.RawMessage
			if err = rows.Scan(&id, &obj); err != nil {
				return Page{}, err
			}
			if len(page.Items) == limit {
				page.Next = &last
				break
			}
			last = id
			page.Items = append(page.Items, obj)
		}
		return page, rows.Err()
	})
}
