package coreb

import (
	"context"
	"database/sql"
	"errors"

	"github.com/cyy081021/AEGIS/internal/platform"
	"github.com/cyy081021/AEGIS/internal/workflow"
)

type WorkflowRecovery struct {
	workflow.FixedInputProjection
	Analysis workflow.AnalysisRecovery `json:"analysis"`
}

// ReadWorkflowFixedInputs returns private registration metadata without reading
// Blob bytes or changing a run, an invocation, or its audit history.
func (s Store) ReadWorkflowFixedInputs(ctx context.Context, p, run int64) (WorkflowRecovery, error) {
	var out WorkflowRecovery
	if run <= 0 {
		return out, platform.ErrInvalid
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return out, err
	}
	defer tx.Rollback()
	view, def, err := workflow.LoadFixedInputProjection(ctx, tx, p, run)
	if err != nil {
		return out, err
	}
	out.FixedInputProjection = view
	stage, attempt, generation, err := workflow.InitialAnalysisStep(ctx, tx, p, view, def)
	if err != nil {
		return out, err
	}
	if stage.Step != "" {
		stage, err = readAnalysisRecovery(ctx, tx, p, view, stage, attempt, generation)
		if err != nil {
			return out, err
		}
	}
	out.Analysis = stage
	return out, tx.Commit()
}

func readAnalysisRecovery(ctx context.Context, tx *sql.Tx, p int64, view workflow.FixedInputProjection, stage workflow.AnalysisRecovery, attempt, generation int64) (workflow.AnalysisRecovery, error) {
	var invocation, boundAttempt, boundGeneration, snapshotID int64
	var state, capability, contextDigest string
	var committed bool
	err := tx.QueryRowContext(ctx, `SELECT l.invocation_id,l.attempt,l.step_generation,l.snapshot_id,i.state,
		m.snapshot->'config'->>'capability',i.context_digest,z.invocation_id IS NOT NULL
		FROM workflow_step_invocations l
		JOIN coreb_invocations i ON (i.project_id,i.id)=(l.project_id,l.invocation_id)
		JOIN coreb_conversations c ON (c.project_id,c.id)=(i.project_id,i.conversation_id)
		JOIN coreb_manifests m ON (m.project_id,m.id)=(c.project_id,c.manifest_id)
		LEFT JOIN workflow_step_results z ON (z.project_id,z.invocation_id,z.conversation_id,z.message_seq)=(i.project_id,i.id,i.conversation_id,i.user_seq+1)
		LEFT JOIN coreb_messages output ON (output.project_id,output.conversation_id,output.seq)=(z.project_id,z.conversation_id,z.message_seq) AND output.role='assistant'
		WHERE l.project_id=$1 AND l.run_id=$2 AND l.step_key=$3 AND c.actor=$4
		  AND (z.invocation_id IS NULL OR output.seq IS NOT NULL)
		ORDER BY l.attempt DESC LIMIT 1`, p, view.RunID, stage.Step, platform.Actor(ctx)).
		Scan(&invocation, &boundAttempt, &boundGeneration, &snapshotID, &state, &capability, &contextDigest, &committed)
	if errors.Is(err, sql.ErrNoRows) {
		return stage, nil
	}
	if err != nil {
		return stage, err
	}
	stage.Stage, stage.Reason = "unavailable", ""
	if err = verifyReplayEpochs(ctx, tx, p, invocation, platform.Actor(ctx), capability); err != nil {
		if errors.Is(err, platform.ErrForbidden) || errors.Is(err, sql.ErrNoRows) {
			stage.Reason = "invocation_access_revoked"
			return stage, nil
		}
		return stage, err
	}
	if attempt != boundAttempt || generation != boundGeneration || view.SnapshotID != snapshotID || view.SnapshotDigest != contextDigest {
		stage.Reason = "attempt_invalidated"
		return stage, nil
	}
	stage.InvocationState = state
	switch state {
	case "accepted", "running":
		stage.Stage = "invocation_pending"
	case "unknown":
		stage.Stage = "invocation_unknown"
	case "succeeded":
		if committed {
			stage.Stage, stage.HasResult = "result_committed", true
		} else {
			stage.Reason = "result_unavailable"
		}
	default:
		stage.Reason = "invocation_terminal"
	}
	return stage, nil
}

func (s Store) workflowSnapshotForActivation(ctx context.Context, p, run int64) (int64, error) {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	view, _, err := workflow.LoadFixedInputProjection(ctx, tx, p, run)
	if err != nil {
		return 0, err
	}
	return view.SnapshotID, tx.Commit()
}
