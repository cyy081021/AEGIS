package coreb

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"

	"github.com/cyy081021/AEGIS/internal/platform"
	"github.com/cyy081021/AEGIS/internal/workflow"
)

func (s Store) CreateWorkflowStep(ctx context.Context, p int64, link workflow.TypedAnalysis, q CreateRequest) (CreateResult, error) {
	if link.RunID <= 0 || !workflow.IsStepKey(link.StepKey) || link.RunRevision <= 0 || link.StepRevision <= 0 ||
		q.ContextSnapshotID < 0 || len(q.Refs) != 0 || q.Selection != nil || q.Feedback != nil {
		return CreateResult{}, platform.ErrInvalid
	}
	snapshot, err := s.workflowSnapshotForActivation(ctx, p, link.RunID)
	if err != nil {
		return CreateResult{}, err
	}
	if q.ContextSnapshotID != 0 && q.ContextSnapshotID != snapshot {
		return CreateResult{}, platform.Reason(platform.ErrConflict, "workflow_snapshot_mismatch")
	}
	// Use the same canonical request identity as an explicit legacy request
	// carrying the authoritative ID. Admission still fences it in its write tx.
	q.ContextSnapshotID = snapshot
	return s.create(ctx, p, q, nil, &link)
}

func (s Store) ReadWorkflowStep(ctx context.Context, p, run int64, step string) (any, error) {
	if run <= 0 || !workflow.IsStepKey(step) {
		return nil, platform.ErrInvalid
	}
	tx, err := s.DB.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelRepeatableRead})
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	actor := platform.Actor(ctx)
	member, err := platform.MemberEpoch(ctx, tx, p, actor, "editor")
	if err != nil {
		return nil, err
	}
	var invocation, conversation, attempt, sequence int64
	var state, capability string
	var archive []byte
	err = tx.QueryRowContext(ctx, `SELECT i.id,c.id,l.attempt,i.state,m.snapshot->'config'->>'capability',coalesce(z.message_seq,0),ac.outputs
		FROM workflow_step_invocations l JOIN workflow_runs r ON (r.project_id,r.id)=(l.project_id,l.run_id)
		JOIN coreb_invocations i ON (i.project_id,i.id)=(l.project_id,l.invocation_id)
		JOIN coreb_conversations c ON (c.project_id,c.id)=(i.project_id,i.conversation_id)
		JOIN coreb_manifests m ON (m.project_id,m.id)=(c.project_id,c.manifest_id)
		LEFT JOIN workflow_step_results z ON (z.project_id,z.invocation_id)=(i.project_id,i.id)
		LEFT JOIN LATERAL (
			SELECT cp.outputs FROM workflow_steps st JOIN workflow_checkpoints cp
				ON (cp.project_id,cp.run_id,cp.step_key,cp.attempt)=(st.project_id,st.run_id,st.step_key,st.current_attempt)
			WHERE st.project_id=l.project_id AND st.run_id=l.run_id AND st.state='succeeded' AND st.kind='analysis.archive@1'
			  AND cp.outputs->'archive'->'result_ref'->>'invocation_id'=l.invocation_id::text ORDER BY st.step_key LIMIT 1
		) ac ON true
		WHERE l.project_id=$1 AND l.run_id=$2 AND l.step_key=$3 AND r.actor=$4 AND r.actor_generation=$5
		ORDER BY l.attempt DESC LIMIT 1`, p, run, step, actor, member).Scan(&invocation, &conversation, &attempt, &state, &capability, &sequence, &archive)
	if err != nil {
		return nil, err
	}
	if err = verifyReplayEpochs(ctx, tx, p, invocation, actor, capability); err != nil {
		if errors.Is(err, platform.ErrForbidden) {
			return nil, sql.ErrNoRows
		}
		return nil, err
	}
	out := map[string]any{"invocation_id": invocation, "conversation_id": conversation, "attempt": attempt, "state": state}
	if sequence > 0 {
		out["assistant_message_seq"] = sequence
	}
	if len(archive) > 0 {
		out["archive_checkpoint_outputs"] = json.RawMessage(archive)
	}
	return out, tx.Commit()
}

// The invocation owner holds the Core-B locks on entry. A shared lock on the
// run makes a cancel/revision transition serialize with the dispatch or
// terminal result transaction. The scheduler never locks a Core-B call row.
func lockWorkflowStepFence(ctx context.Context, tx *sql.Tx, p pending) (bool, bool, error) {
	var run, attempt, generation int64
	var key string
	err := tx.QueryRowContext(ctx, `SELECT run_id,step_key,attempt,step_generation FROM workflow_step_invocations
		WHERE project_id=$1 AND invocation_id=$2`, p.project, p.invocation).Scan(&run, &key, &attempt, &generation)
	if errors.Is(err, sql.ErrNoRows) {
		return false, true, nil
	}
	if err != nil {
		return false, false, err
	}
	var runState, stepState, actor string
	var current, gen int64
	err = tx.QueryRowContext(ctx, `SELECT r.state,s.state,s.current_attempt,s.generation,r.actor
		FROM workflow_runs r JOIN workflow_steps s ON (s.project_id,s.run_id)=(r.project_id,r.id)
		WHERE r.project_id=$1 AND r.id=$2 AND s.step_key=$3 FOR SHARE OF r,s`, p.project, run, key).Scan(&runState, &stepState, &current, &gen, &actor)
	if err != nil {
		return true, false, err
	}
	return true, runState == "running" && stepState == "running" && current == attempt && gen == generation && actor == p.actor, nil
}

func failStaleWorkflowInvocation(ctx context.Context, tx *sql.Tx, p pending, prior, state string) error {
	if _, err := tx.ExecContext(ctx, `UPDATE coreb_invocations SET state=$3,finished_at=clock_timestamp()
		WHERE project_id=$1 AND id=$2 AND state=$4`, p.project, p.invocation, state, prior); err != nil {
		return err
	}
	if err := platform.Audit(ctx, tx, p.project, "coreb.invocation."+state, p.invocation); err != nil {
		return err
	}
	return tx.Commit()
}
