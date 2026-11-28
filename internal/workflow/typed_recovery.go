package workflow

import (
	"context"
	"database/sql"
	"encoding/json"

	"github.com/cyy081021/AEGIS/internal/contextmanager"
	"github.com/cyy081021/AEGIS/internal/platform"
)

// FixedInputProjection exposes frozen registration metadata to the run owner.
// It intentionally never opens the source material or Blob.
type FixedInputProjection struct {
	ContractVersion int                          `json:"contract_version"`
	RunID           int64                        `json:"run_id,string"`
	SnapshotID      int64                        `json:"context_snapshot_id,string"`
	SnapshotDigest  string                       `json:"snapshot_digest"`
	State           string                       `json:"run_state"`
	Revision        int64                        `json:"run_revision"`
	Integrity       string                       `json:"original_integrity"`
	Slots           map[string]FixedRecoverySlot `json:"input_slots"`
}

type FixedRecoverySlot struct {
	Type    string                `json:"type_ref"`
	Role    string                `json:"role"`
	Members []FixedRecoveryMember `json:"members"`
}

type FixedRecoveryMember struct {
	Ordinal        int                       `json:"ordinal"`
	Kind           string                    `json:"kind"`
	ID             int64                     `json:"id,string"`
	Version        int64                     `json:"version"`
	Representation string                    `json:"representation"`
	OriginalSHA    string                    `json:"original_sha256"`
	Range          *contextmanager.ByteRange `json:"range,omitempty"`
	ExcerptSHA     string                    `json:"excerpt_sha256,omitempty"`
}

type AnalysisRecovery struct {
	Step            string `json:"step_key,omitempty"`
	StepRevision    int64  `json:"step_revision,omitempty"`
	StepState       string `json:"step_state,omitempty"`
	Stage           string `json:"stage"`
	Reason          string `json:"reason,omitempty"`
	InvocationState string `json:"invocation_state,omitempty"`
	HasResult       bool   `json:"result_committed"`
}

// LoadFixedInputProjection takes the same member lock used by writes and a
// shared run lock to keep stage metadata aligned with the recorded binding.
func LoadFixedInputProjection(ctx context.Context, tx *sql.Tx, p, run int64) (FixedInputProjection, TypedDefinition, error) {
	view := FixedInputProjection{ContractVersion: 4, RunID: run, Integrity: "not_rechecked"}
	var def TypedDefinition
	actor := platform.Actor(ctx)
	member, err := platform.MemberEpoch(ctx, tx, p, actor, "viewer")
	if err != nil {
		return view, def, err
	}
	var raw, bindings []byte
	var definition, version int64
	var savedFP, snapshotDigest, snapshotActor string
	var snapshotGeneration int64
	err = tx.QueryRowContext(ctx, `SELECT r.state,r.revision,r.definition_id,r.definition_version,r.fingerprint,
	    coalesce(b.snapshot_id,0),coalesce(b.snapshot_digest,''),coalesce(f.digest,''),coalesce(f.actor,''),coalesce(f.generation,0),
	    v.steps,t.bindings
	    FROM workflow_runs r
	    JOIN workflow_definition_versions v ON (v.project_id,v.definition_id,v.version)=(r.project_id,r.definition_id,r.definition_version)
	    LEFT JOIN workflow_context_runs b ON (b.project_id,b.run_id)=(r.project_id,r.id)
	    LEFT JOIN workflow_typed_inputs t ON (t.project_id,t.run_id)=(r.project_id,r.id)
	    LEFT JOIN fixed_context_snapshots f ON (f.project_id,f.id)=(b.project_id,b.snapshot_id) AND f.contract_version=2
	    WHERE r.project_id=$1 AND r.id=$2 AND r.actor=$3 AND r.actor_generation=$4 AND v.contract_version=4 FOR SHARE OF r`,
		p, run, actor, member).Scan(&view.State, &view.Revision, &definition, &version, &savedFP, &view.SnapshotID, &view.SnapshotDigest,
		&snapshotDigest, &snapshotActor, &snapshotGeneration, &raw, &bindings)
	if err != nil {
		return view, def, err
	}
	badBinding := platform.Reason(platform.ErrConflict, "workflow_binding_invalid")
	if view.SnapshotID <= 0 || view.SnapshotDigest == "" || view.SnapshotDigest != snapshotDigest || snapshotActor != actor ||
		snapshotGeneration != member || json.Unmarshal(raw, &def) != nil {
		return view, def, badBinding
	}
	var members map[string][]typedMember
	if json.Unmarshal(bindings, &members) != nil || len(members) != len(def.InputSlots) {
		return view, def, badBinding
	}
	digest, err := fingerprint([]any{4, p, definition, version, view.SnapshotID, view.SnapshotDigest, members})
	if err != nil {
		return view, def, err
	}
	if digest != savedFP {
		return view, def, badBinding
	}
	view.Slots = make(map[string]FixedRecoverySlot, len(def.InputSlots))
	for name, slot := range def.InputSlots {
		parts, ok := members[name]
		if !ok || len(parts) < slot.Min || len(parts) > slot.Max {
			return view, def, badBinding
		}
		dto := FixedRecoverySlot{Type: slot.TypeRef, Role: slot.Role, Members: make([]FixedRecoveryMember, 0, len(parts))}
		for _, part := range parts {
			src := part.Identity
			if part.SnapshotID != view.SnapshotID || part.Ordinal <= 0 || src.Role != slot.Role || src.ID <= 0 || src.Version <= 0 {
				return view, def, badBinding
			}
			dto.Members = append(dto.Members, FixedRecoveryMember{
				Ordinal: part.Ordinal, Kind: src.Kind, ID: src.ID, Version: src.Version, Representation: src.Representation,
				OriginalSHA: src.OriginalSHA256, Range: src.Range, ExcerptSHA: src.ExcerptSHA256,
			})
		}
		view.Slots[name] = dto
	}
	return view, def, nil
}

// InitialAnalysisStep returns the activation and gate state of the first
// supported profile. Invocation records may override the activation stage.
func InitialAnalysisStep(ctx context.Context, tx *sql.Tx, p int64, view FixedInputProjection, def TypedDefinition) (AnalysisRecovery, int64, int64, error) {
	status := AnalysisRecovery{Stage: "unavailable"}
	var gate string
	for key, step := range def.Steps {
		if !typedHandlers[step.Handler].model {
			continue
		}
		if status.Step != "" {
			return AnalysisRecovery{Stage: "unavailable", Reason: "multiple_analysis_steps"}, 0, 0, nil
		}
		status.Step = key
		if b := step.Inputs["approval"]; b.From != nil {
			gate = b.From.Step
		}
	}
	if status.Step == "" {
		status.Reason = "no_analysis_step"
		return status, 0, 0, nil
	}
	var attempt, generation int64
	var approved bool
	err := tx.QueryRowContext(ctx, `SELECT s.state,s.revision,s.current_attempt,s.generation, EXISTS(
		SELECT 1 FROM workflow_steps g
		JOIN workflow_step_attempts a ON (a.project_id,a.run_id,a.step_key,a.attempt,a.step_generation)=(g.project_id,g.run_id,g.step_key,g.current_attempt,g.generation) AND a.state='succeeded'
		JOIN workflow_checkpoints c ON (c.project_id,c.run_id,c.step_key,c.attempt)=(a.project_id,a.run_id,a.step_key,a.attempt)
		JOIN workflow_gate_decisions d ON (d.project_id,d.run_id,d.step_key)=(g.project_id,g.run_id,g.step_key)
		    AND d.id::text=c.outputs->'approval'->>'id' AND d.decision='accept'
		WHERE (g.project_id,g.run_id,g.step_key)=(s.project_id,s.run_id,$4) AND g.state='succeeded')
		FROM workflow_steps s WHERE s.project_id=$1 AND s.run_id=$2 AND s.step_key=$3`, p, view.RunID, status.Step, gate).
		Scan(&status.StepState, &status.StepRevision, &attempt, &generation, &approved)
	if err != nil {
		return status, 0, 0, err
	}
	switch {
	case attempt != 0:
		status.Reason = "attempt_unbound"
	case view.State != "running" && view.State != "waiting_review" && view.State != "queued":
		status.Reason = "run_not_active"
	case status.StepState != "pending" && status.StepState != "ready":
		status.Reason = "step_not_active"
	case approved:
		status.Stage = "awaiting_activation"
	default:
		status.Stage = "awaiting_confirmation"
	}
	return status, attempt, generation, nil
}
