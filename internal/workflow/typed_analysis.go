package workflow

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strconv"

	"github.com/cyy081021/AEGIS/internal/agentcap"
	"github.com/cyy081021/AEGIS/internal/agentruntime"
	"github.com/cyy081021/AEGIS/internal/platform"
)

// TypedAnalysis identifies exactly the Workflow step the originator elects to
// activate. The existing Core-B admission still checks the model, grants and budget.
type TypedAnalysis struct {
	RunID        int64  `json:"run_id"`
	StepKey      string `json:"step_key"`
	RunRevision  int64  `json:"expected_run_revision"`
	StepRevision int64  `json:"expected_step_revision"`
}

type TypedAdmission struct {
	Attempt, Generation int64
	InputDigest         string
}

func AdmitTypedAnalysis(ctx context.Context, tx *sql.Tx, p int64, link TypedAnalysis, snapshotID, actorGeneration int64) (TypedAdmission, error) {
	var admitted TypedAdmission
	var actor, state string
	var rev, gen int64
	if err := tx.QueryRowContext(ctx, `SELECT actor,actor_generation,state,revision FROM workflow_runs
		WHERE project_id=$1 AND id=$2 FOR UPDATE`, p, link.RunID).Scan(&actor, &gen, &state, &rev); err != nil {
		return admitted, err
	}
	if actor != platform.Actor(ctx) || gen != actorGeneration {
		return admitted, platform.ErrForbidden
	}
	if state != "running" || rev != link.RunRevision {
		return admitted, platform.Reason(platform.ErrConflict, "workflow_run_revision")
	}
	plan, err := loadTypedState(ctx, tx, p, link.RunID)
	if err != nil {
		return admitted, err
	}
	step, ok := plan.def.Steps[link.StepKey]
	record := plan.steps[link.StepKey]
	if !ok || !typedHandlers[step.Handler].model || record.state != "ready" || record.revision != link.StepRevision || plan.snapshotID != snapshotID {
		return admitted, platform.Reason(platform.ErrConflict, "workflow_step_precondition")
	}
	if step.When != nil && plan.selected[step.When.Choice] != step.When.Case {
		return admitted, platform.Reason(platform.ErrConflict, "workflow_step_not_selected")
	}
	values, ready, err := plan.inputs(step)
	if err != nil {
		return admitted, err
	}
	if !ready {
		return admitted, platform.Reason(platform.ErrConflict, "workflow_analysis_inputs_pending")
	}

	// The initial archive profile passes every authorized fixed source. Accept
	// only a declared set that exactly covers the snapshot used by Core-B.
	ordinals := map[int]typedMember{}
	for key, binding := range step.Inputs {
		kind := typedHandlers[step.Handler].inputs[key]
		switch kind {
		case typedSourceType:
			var member typedMember
			if err = json.Unmarshal(values[key], &member); err != nil || member.SnapshotID != snapshotID || member.Ordinal <= 0 || ordinals[member.Ordinal].Ordinal != 0 {
				return admitted, platform.Reason(platform.ErrConflict, "analysis_source_mismatch")
			}
			ordinals[member.Ordinal] = member
		case typedApprovalType:
			if binding.From == nil || plan.def.Steps[binding.From.Step].Handler != "human.confirm@1" {
				return admitted, platform.Reason(platform.ErrConflict, "approval_required")
			}
			var approval struct {
				ID int64 `json:"id,string"`
			}
			if err = json.Unmarshal(values[key], &approval); err != nil || approval.ID <= 0 {
				return admitted, platform.Reason(platform.ErrConflict, "approval_required")
			}
			var valid bool
			err = tx.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM workflow_gate_decisions
				WHERE project_id=$1 AND run_id=$2 AND step_key=$3 AND id=$4 AND decision='accept')`, p, link.RunID, binding.From.Step, approval.ID).Scan(&valid)
			if err != nil {
				return admitted, err
			}
			if !valid {
				return admitted, platform.Reason(platform.ErrConflict, "approval_required")
			}
		}
	}
	for _, members := range plan.members {
		for _, member := range members {
			if member.Identity.SignedReference != nil {
				return admitted, platform.Reason(platform.ErrInvalid, workflowSignedReferenceUnsupported)
			}
			_, stored, err := canonical(member)
			if err != nil {
				return admitted, err
			}
			_, proposed, err := canonical(ordinals[member.Ordinal])
			if err != nil {
				return admitted, err
			}
			if stored != proposed {
				return admitted, platform.Reason(platform.ErrConflict, "analysis_source_mismatch")
			}
		}
	}
	digest, err := plan.inputDigest(step, values)
	if err != nil {
		return admitted, err
	}
	record.attempt++
	if err = platform.Audit(ctx, tx, p, "workflow.model.authorized", link.RunID); err != nil {
		return admitted, err
	}
	if err = startTypedAttempt(ctx, tx, p, link.RunID, record.coreStep, actor, gen); err != nil {
		return admitted, err
	}
	if err = platform.Audit(ctx, tx, p, "workflow.step.admitted", link.RunID); err != nil {
		return admitted, err
	}
	if _, err = tx.ExecContext(ctx, `UPDATE workflow_runs SET revision=revision+1,updated_at=clock_timestamp() WHERE project_id=$1 AND id=$2`, p, link.RunID); err != nil {
		return admitted, err
	}
	return TypedAdmission{record.attempt, record.generation, digest}, nil
}

func commitTypedApproval(ctx context.Context, tx *sql.Tx, p, run int64, key, actor string, decision int64) error {
	plan, err := loadTypedState(ctx, tx, p, run)
	if err != nil {
		return err
	}
	step := plan.def.Steps[key]
	values, ready, err := plan.inputs(step)
	if err != nil {
		return err
	}
	if !ready {
		return platform.Reason(platform.ErrConflict, "approval_inputs_changed")
	}
	input, err := plan.inputDigest(step, values)
	if err != nil {
		return err
	}
	output, hash, err := canonical(map[string]any{"approval": map[string]any{"id": strconv.FormatInt(decision, 10), "actor": actor, "decision": "accept"}})
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO workflow_checkpoints
		(project_id,run_id,step_key,attempt,schema_version,input_digest,output_digest,outputs)
		VALUES($1,$2,$3,$4,1,$5,$6,$7)`, p, run, key, plan.steps[key].attempt, input, hash, output)
	return err
}

type typedResultRef struct {
	InvocationID   int64                    `json:"invocation_id,string"`
	Schema         agentruntime.ContractPin `json:"schema"`
	ConversationID int64                    `json:"conversation_id,string"`
	MessageSeq     int64                    `json:"message_seq"`
	ContentSHA     string                   `json:"content_sha256"`
	InputSHA       string                   `json:"actual_input_sha256"`
	ContextSHA     string                   `json:"context_sha256"`
	SnapshotID     int64                    `json:"snapshot_id,string"`
	Step           string                   `json:"step"`
	Attempt        int64                    `json:"attempt"`
}

type analysisLink struct {
	ref                                     typedResultRef
	state, content, capability, inputDigest string
	memberGen, modelGen, capGen, generation int64
}

func readAnalysisLink(ctx context.Context, tx *sql.Tx, p, run int64, step string, attempt int64) (analysisLink, error) {
	var row analysisLink
	row.ref.Step, row.ref.Attempt = step, attempt
	err := tx.QueryRowContext(ctx, `SELECT a.invocation_id,a.snapshot_id,a.schema_key,a.schema_version,a.schema_sha256,a.step_generation,a.input_digest,
		i.state,i.actor_generation,i.model_generation,i.grant_generation,i.input_sha256,b.snapshot_digest,
		m.snapshot->'config'->>'capability',c.id,coalesce(z.message_seq,0),coalesce(z.content_sha256,''),coalesce(msg.content,'')
		FROM workflow_step_invocations a JOIN coreb_invocations i ON (i.project_id,i.id)=(a.project_id,a.invocation_id)
		JOIN coreb_conversations c ON (c.project_id,c.id)=(i.project_id,i.conversation_id)
		JOIN coreb_manifests m ON (m.project_id,m.id)=(c.project_id,c.manifest_id)
		JOIN workflow_context_runs b ON (b.project_id,b.run_id,b.snapshot_id)=(a.project_id,a.run_id,a.snapshot_id)
		LEFT JOIN workflow_step_results z ON (z.project_id,z.invocation_id,z.conversation_id,z.message_seq)=(i.project_id,i.id,i.conversation_id,i.user_seq+1)
		LEFT JOIN coreb_messages msg ON (msg.project_id,msg.conversation_id,msg.seq)=(z.project_id,z.conversation_id,z.message_seq) AND msg.role='assistant'
		WHERE a.project_id=$1 AND a.run_id=$2 AND a.step_key=$3 AND a.attempt=$4 AND i.context_digest=b.snapshot_digest`, p, run, step, attempt).
		Scan(&row.ref.InvocationID, &row.ref.SnapshotID, &row.ref.Schema.Key, &row.ref.Schema.Version, &row.ref.Schema.SHA256, &row.generation, &row.inputDigest,
			&row.state, &row.memberGen, &row.modelGen, &row.capGen, &row.ref.InputSHA, &row.ref.ContextSHA,
			&row.capability, &row.ref.ConversationID, &row.ref.MessageSeq, &row.ref.ContentSHA, &row.content)
	return row, err
}

func verifyAnalysisResult(ctx context.Context, tx *sql.Tx, p int64, r coreRun, row analysisLink) error {
	if row.state != "succeeded" || row.memberGen != r.generation || row.ref.MessageSeq <= 0 || row.content == "" ||
		SHA256(row.content) != row.ref.ContentSHA {
		return platform.Reason(platform.ErrConflict, "analysis_result_unavailable")
	}
	pin, _, ok := agentruntime.ResultContract(row.ref.Schema.Key)
	if !ok || pin != row.ref.Schema {
		return platform.Reason(platform.ErrConflict, "analysis_result_schema_changed")
	}
	actor := platform.WithActor(ctx, r.actor)
	model, err := agentcap.GrantEpoch(actor, tx, p, agentcap.ModelInvokeKey)
	if err != nil {
		return err
	}
	capability, err := agentcap.GrantEpoch(actor, tx, p, row.capability)
	if err != nil {
		return err
	}
	if model != row.modelGen || capability != row.capGen {
		return platform.Reason(platform.ErrForbidden, "analysis_authority_changed")
	}
	return nil
}

func (c *Core) reconcileTypedAnalysis(ctx context.Context, tx *sql.Tx, p, run int64, r coreRun, s coreStep, step TypedStep, plan typedState) (bool, error) {
	row, err := readAnalysisLink(ctx, tx, p, run, s.key, s.attempt)
	if errors.Is(err, sql.ErrNoRows) {
		return failTyped(ctx, tx, p, run, s, "outcome_unknown", "outcome_unknown")
	}
	if err != nil {
		return false, err
	}
	if row.generation != s.generation {
		return failTyped(ctx, tx, p, run, s, "blocked", "analysis_result_attempt_changed")
	}
	switch row.state {
	case "accepted", "running":
		return false, nil
	case "succeeded":
		values, ready, err := plan.inputs(step)
		if err != nil || !ready {
			return failTyped(ctx, tx, p, run, s, "blocked", "analysis_inputs_changed")
		}
		hash, err := plan.inputDigest(step, values)
		if err != nil {
			return false, err
		}
		if hash != row.inputDigest {
			return failTyped(ctx, tx, p, run, s, "blocked", "analysis_inputs_changed")
		}
		if err = verifyAnalysisResult(ctx, tx, p, r, row); err != nil {
			if errors.Is(err, platform.ErrForbidden) || errors.Is(err, platform.ErrConflict) {
				return failTyped(ctx, tx, p, run, s, "blocked", typedReason(err, "analysis_result_unavailable"))
			}
			return false, err
		}
		return c.commitTypedCheckpoint(ctx, tx, p, run, r, s, map[string]any{"result": row.ref}, hash)
	case "unknown":
		return failTyped(ctx, tx, p, run, s, "outcome_unknown", "outcome_unknown")
	case "revoked", "input_rejected", "refused", "cancelled":
		return failTyped(ctx, tx, p, run, s, "blocked", row.state)
	default:
		return failTyped(ctx, tx, p, run, s, "failed", row.state)
	}
}

func archiveTypedResult(ctx context.Context, tx *sql.Tx, p, run int64, r coreRun, step TypedStep, values map[string]json.RawMessage) (map[string]any, error) {
	var ref typedResultRef
	binding := step.Inputs["result"]
	if err := json.Unmarshal(values["result"], &ref); err != nil || binding.From == nil || binding.From.Step != ref.Step {
		return nil, platform.Reason(platform.ErrConflict, "analysis_result_identity")
	}
	var active bool
	if err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM workflow_steps s JOIN workflow_step_invocations a ON
		(a.project_id,a.run_id,a.step_key,a.attempt,a.step_generation)=(s.project_id,s.run_id,s.step_key,s.current_attempt,s.generation)
		WHERE s.project_id=$1 AND s.run_id=$2 AND s.step_key=$3 AND s.current_attempt=$4 AND s.state='succeeded' AND a.invocation_id=$5)`,
		p, run, ref.Step, ref.Attempt, ref.InvocationID).Scan(&active); err != nil {
		return nil, err
	}
	if !active {
		return nil, platform.Reason(platform.ErrConflict, "analysis_result_attempt_changed")
	}
	row, err := readAnalysisLink(ctx, tx, p, run, ref.Step, ref.Attempt)
	if err != nil {
		return nil, err
	}
	if row.ref != ref || ref.Schema.Key != "archive-draft" || ref.Schema.Version != 1 {
		return nil, platform.Reason(platform.ErrConflict, "analysis_result_identity")
	}
	if err = verifyAnalysisResult(ctx, tx, p, r, row); err != nil {
		return nil, err
	}
	var draft agentruntime.Draft
	if err = json.Unmarshal([]byte(row.content), &draft); err != nil {
		return nil, platform.ErrConflict
	}
	return map[string]any{"archive": map[string]any{"result_ref": ref, "summary": draft.Summary, "citations": draft.Citations}}, nil
}
