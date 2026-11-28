package coreb

import (
	"context"
	"database/sql"

	"github.com/cyy081021/AEGIS/internal/platform"
)

// WorkflowDraft pins an explicitly requested first archive draft to a completed
// workflow. Its Evidence reference records a user association only.
type WorkflowDraft struct {
	RunID      int64 `json:"run_id"`
	Revision   int64 `json:"expected_revision"`
	EvidenceID int64 `json:"evidence_id,omitempty"`
}

func (s Store) CreateWorkflowDraft(ctx context.Context, p int64, link WorkflowDraft, q CreateRequest) (CreateResult, error) {
	if link.RunID <= 0 || link.Revision <= 0 || link.EvidenceID < 0 ||
		q.ContextSnapshotID <= 0 || len(q.Refs) != 0 || q.Selection != nil || q.Feedback != nil {
		return CreateResult{}, platform.ErrInvalid
	}
	return s.create(ctx, p, q, &link, nil)
}

func lockWorkflowDraft(ctx context.Context, tx *sql.Tx, p int64, link WorkflowDraft, snapshotID int64) error {
	var actor, state string
	var generation, revision, snapshot int64
	err := tx.QueryRowContext(ctx, `SELECT r.actor,r.actor_generation,r.state,r.revision,b.snapshot_id
		FROM workflow_runs r JOIN workflow_context_runs b ON (b.project_id,b.run_id)=(r.project_id,r.id)
		WHERE r.project_id=$1 AND r.id=$2 AND NOT EXISTS(SELECT 1 FROM workflow_typed_inputs t
			WHERE (t.project_id,t.run_id)=(r.project_id,r.id)) FOR UPDATE OF r`, p, link.RunID).Scan(&actor, &generation, &state, &revision, &snapshot)
	if err != nil {
		return err
	}
	current, err := platform.MemberEpoch(ctx, tx, p, platform.Actor(ctx), "editor")
	if err != nil {
		return err
	}
	if actor != platform.Actor(ctx) || current != generation {
		return platform.ErrForbidden
	}
	if state != "succeeded" || revision != link.Revision || snapshot != snapshotID {
		return platform.Reason(platform.ErrConflict, "workflow_draft_precondition")
	}
	if link.EvidenceID > 0 {
		var id int64
		if err = tx.QueryRowContext(ctx, "SELECT id FROM evidence WHERE project_id=$1 AND id=$2", p, link.EvidenceID).Scan(&id); err != nil {
			return err
		}
	}
	return nil
}

func (s Store) ReadWorkflowDraft(ctx context.Context, p, runID int64) (any, error) {
	if runID <= 0 {
		return nil, platform.ErrInvalid
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	actor := platform.Actor(ctx)
	generation, err := platform.MemberEpoch(ctx, tx, p, actor, "viewer")
	if err != nil {
		return nil, err
	}
	var snapshot, revision int64
	var state string
	var invocation, conversation, evidence sql.NullInt64
	var installedState sql.NullString
	err = tx.QueryRowContext(ctx, `SELECT b.snapshot_id,r.state,r.revision,a.invocation_id,i.conversation_id,i.state,a.evidence_id
		FROM workflow_context_runs b
		JOIN workflow_runs r ON (r.project_id,r.id)=(b.project_id,b.run_id)
		LEFT JOIN workflow_invocation_links a ON (a.project_id,a.run_id)=(b.project_id,b.run_id)
		LEFT JOIN coreb_invocations i ON (i.project_id,i.id)=(a.project_id,a.invocation_id)
		WHERE b.project_id=$1 AND b.run_id=$2 AND r.actor=$3 AND r.actor_generation=$4
		AND NOT EXISTS(SELECT 1 FROM workflow_typed_inputs t WHERE (t.project_id,t.run_id)=(r.project_id,r.id))`,
		p, runID, actor, generation).Scan(&snapshot, &state, &revision, &invocation, &conversation, &installedState, &evidence)
	if err != nil {
		return nil, err
	}
	out := map[string]any{"contract_version": 1, "run_state": state, "run_revision": revision, "context_snapshot_id": snapshot, "invocation": nil}
	if invocation.Valid {
		entry := map[string]any{"id": invocation.Int64, "conversation_id": conversation.Int64, "state": installedState.String}
		if evidence.Valid {
			entry["evidence_id"] = evidence.Int64
		}
		out["invocation"] = entry
	}
	return out, tx.Commit()
}
