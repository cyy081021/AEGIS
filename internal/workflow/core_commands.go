package workflow

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strconv"
	"strings"

	"github.com/cyy081021/AEGIS/internal/contextmanager"
	"github.com/cyy081021/AEGIS/internal/platform"
)

func (c *Core) StartRun(ctx context.Context, p int64, contract int, definition, version, material int64, key string) (any, error) {
	if contract != 1 {
		return nil, platform.ErrInvalid
	}
	return c.start(ctx, p, contract, definition, version, material, key, nil, 0, nil)
}
func (c *Core) StartBoundRun(ctx context.Context, p, definition, version int64, key string, inputs []ArtifactBinding) (any, error) {
	if e := contextmanager.ValidateArtifactBindings(inputs); e != nil {
		return nil, e
	}
	return c.start(ctx, p, 2, definition, version, 0, key, inputs, 0, nil)
}
func (c *Core) StartTypedRun(ctx context.Context, p, definition, version, snapshotID int64, key string, bindings map[string][]int) (any, error) {
	return c.start(ctx, p, 4, definition, version, 0, key, nil, snapshotID, bindings)
}

func (c *Core) start(ctx context.Context, p int64, contract int, definition, version, material int64, key string, inputs []ArtifactBinding, snapshotID int64, typed map[string][]int) (any, error) {
	if p <= 0 || definition <= 0 || version <= 0 || contract == 1 && material <= 0 || !IsRequestKey(key) {
		return nil, platform.ErrInvalid
	}
	actor := platform.Actor(ctx)
	if actor == SchedulerActor || actor == "" {
		return nil, platform.ErrForbidden
	}
	tx, e := c.DB.BeginTx(ctx, nil)
	if e != nil {
		return nil, e
	}
	defer tx.Rollback()
	if e = platform.Authorize(ctx, tx, p, "editor"); e != nil {
		return nil, e
	}
	gen, e := platform.MemberEpoch(ctx, tx, p, actor, "editor")
	if e != nil {
		return nil, e
	}
	var active bool
	var stepsRaw []byte
	var defKey string
	e = tx.QueryRowContext(ctx, `SELECT d.active,v.steps,d.key FROM workflow_definitions d JOIN workflow_definition_versions v ON (v.project_id,v.definition_id)=(d.project_id,d.id) WHERE d.project_id=$1 AND d.id=$2 AND v.version=$3 AND v.contract_version=$4`, p, definition, version, contract).Scan(&active, &stepsRaw, &defKey)
	if e != nil {
		return nil, e
	}
	if !active {
		return nil, platform.ErrConflict
	}
	var materialArg, shaArg any
	var sha string
	var snapshot contextmanager.FixedSnapshot
	var typedDef TypedDefinition
	var typedOrder []string
	var members map[string][]typedMember
	switch contract {
	case 1:
		sha, e = sumMaterial(ctx, tx, p, material)
		materialArg, shaArg = material, sha
	case 2:
		e = contextmanager.VerifyArtifactBindings(ctx, tx, p, inputs)
	case 3:
		snapshot, e = c.loadContext(ctx, tx, p, snapshotID)
	case 4:
		if e = json.Unmarshal(stepsRaw, &typedDef); e != nil {
			return nil, e
		}
		if typedOrder, e = CompileTyped(typedDef); e != nil {
			return nil, e
		}
		if snapshot, e = c.loadTypedSnapshot(ctx, tx, p, snapshotID); e == nil {
			members, e = bindTypedSlots(typedDef, snapshot, typed)
		}
	}
	if e != nil {
		return nil, e
	}
	fp := workflowFingerprint(p, definition, version, material, sha)
	if inputs != nil {
		fp, e = fingerprint([]any{contract, p, definition, version, inputs})
		if e != nil {
			return nil, e
		}
	}
	if contract == 3 {
		fp, e = fingerprint([]any{contract, p, definition, version, snapshot.ID, snapshot.Digest})
		if e != nil {
			return nil, e
		}
	}
	if contract == 4 {
		fp, e = fingerprint([]any{contract, p, definition, version, snapshot.ID, snapshot.Digest, members})
		if e != nil {
			return nil, e
		}
	}
	var id int64
	var state string
	var revision int64
	e = tx.QueryRowContext(ctx, `INSERT INTO workflow_runs(project_id,definition_id,definition_version,actor,actor_generation,request_key,fingerprint,material_id,material_sha256,state) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,'queued') ON CONFLICT(project_id,actor,request_key) DO NOTHING RETURNING id,state,revision`, p, definition, version, actor, gen, key, fp, materialArg, shaArg).Scan(&id, &state, &revision)
	if errors.Is(e, sql.ErrNoRows) {
		var saved string
		var savedGeneration int64
		e = tx.QueryRowContext(ctx, `SELECT id,fingerprint,actor_generation FROM workflow_runs WHERE project_id=$1 AND actor=$2 AND request_key=$3`, p, actor, key).Scan(&id, &saved, &savedGeneration)
		if e != nil {
			return nil, e
		}
		if savedGeneration != gen {
			return nil, platform.ErrForbidden
		}
		if saved != fp {
			return nil, platform.Reason(platform.ErrConflict, "idempotency_conflict")
		}
		state, revision = "queued", 1
		if e = tx.Commit(); e != nil {
			return nil, e
		}
		return RunReceipt{ContractVersion: contract, ID: id, State: state, Revision: revision, DefinitionVersion: version}, nil
	}
	if e != nil {
		return nil, e
	}
	if contract >= 3 {
		if _, e = tx.ExecContext(ctx, `INSERT INTO workflow_context_runs(project_id,run_id,snapshot_id,snapshot_digest) VALUES($1,$2,$3,$4)`, p, id, snapshot.ID, snapshot.Digest); e != nil {
			return nil, e
		}
	}
	if inputs != nil {
		if _, e = tx.ExecContext(ctx, `INSERT INTO r1_workflow_input_sets(project_id,run_id,input_count) VALUES($1,$2,$3)`, p, id, len(inputs)); e != nil {
			return nil, e
		}
	}
	for i, in := range inputs {
		if _, e = tx.ExecContext(ctx, `INSERT INTO r1_workflow_inputs(project_id,run_id,ordinal,role,artifact_id,artifact_version,sha256,input_count) VALUES($1,$2,$3,$4,$5,$6,$7,$8)`, p, id, i, in.Role, in.ID, in.Version, in.SHA256, len(inputs)); e != nil {
			return nil, e
		}
	}
	if contract == 4 {
		e = insertTypedSteps(ctx, tx, p, id, definition, version, typedDef, typedOrder, members)
	} else {
		var steps []StepSpec
		if e = json.Unmarshal(stepsRaw, &steps); e != nil {
			return nil, e
		}
		for _, s := range steps {
			st := "pending"
			if len(s.Needs) == 0 {
				st = "ready"
			}
			needs, _ := json.Marshal(s.Needs)
			outs, _ := json.Marshal(s.Outputs)
			if _, e = tx.ExecContext(ctx, `INSERT INTO workflow_steps(project_id,run_id,definition_id,definition_version,step_key,kind,needs,outputs,state) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9)`, p, id, definition, version, s.Key, s.Kind, needs, outs, st); e != nil {
				break
			}
		}
	}
	if e != nil {
		return nil, e
	}
	if e = platform.Audit(ctx, tx, p, "run.start", id); e != nil {
		return nil, e
	}
	if e = tx.Commit(); e != nil {
		return nil, e
	}
	return RunReceipt{ContractVersion: contract, ID: id, State: "queued", Revision: 1, DefinitionVersion: version}, nil
}
func workflowFingerprint(p, d, v, m int64, sha string) string {
	return SHA256(strconv.FormatInt(p, 10) + ":" + strconv.FormatInt(d, 10) + ":" + strconv.FormatInt(v, 10) + ":" + strconv.FormatInt(m, 10) + ":" + sha)
}

func (c *Core) ActOnRun(ctx context.Context, p, id int64, action string, expected int64, key, reason string) (any, error) {
	if !IsRequestKey(key) || expected <= 0 || strings.TrimSpace(reason) == "" || len(reason) > 2000 {
		return nil, platform.ErrInvalid
	}
	if action != "cancel" && action != "resume" && action != "retry" {
		return nil, platform.ErrInvalid
	}
	tx, e := c.DB.BeginTx(ctx, nil)
	if e != nil {
		return nil, e
	}
	defer tx.Rollback()
	if e = platform.Authorize(ctx, tx, p, "editor"); e != nil {
		return nil, e
	}
	actor := platform.Actor(ctx)
	gen, e := platform.MemberEpoch(ctx, tx, p, actor, "editor")
	if e != nil {
		return nil, e
	}
	args, _ := json.Marshal(struct {
		Action        string
		Expected      int64
		Reason, Actor string
		Generation    int64
	}{action, expected, reason, actor, gen})
	fingerprint := SHA256(string(args))
	var state, cause, initiator string
	var savedGen int64
	var rev int64
	e = tx.QueryRowContext(ctx, "SELECT state,revision,coalesce(block_reason,''),actor,actor_generation FROM workflow_runs WHERE project_id=$1 AND id=$2 FOR UPDATE", p, id).Scan(&state, &rev, &cause, &initiator, &savedGen)
	if e != nil {
		return nil, e
	}
	var oldFingerprint string
	var oldResponse []byte
	e = tx.QueryRowContext(ctx, "SELECT fingerprint,response FROM workflow_operations WHERE project_id=$1 AND run_id=$2 AND request_key=$3", p, id, key).Scan(&oldFingerprint, &oldResponse)
	if e == nil {
		if oldFingerprint != fingerprint {
			return nil, platform.ErrConflict
		}
		var response any
		if e = json.Unmarshal(oldResponse, &response); e != nil {
			return nil, e
		}
		if e = tx.Commit(); e != nil {
			return nil, e
		}
		return response, nil
	}
	if !errors.Is(e, sql.ErrNoRows) {
		return nil, e
	}
	if rev != expected {
		return nil, platform.ErrConflict
	}
	if action != "cancel" {
		var v4 bool
		if e = tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM workflow_typed_inputs WHERE project_id=$1 AND run_id=$2)`, p, id).Scan(&v4); e != nil {
			return nil, e
		}
		if v4 {
			return nil, platform.Reason(platform.ErrConflict, "typed_run_restart_requires_new_request")
		}
	}
	next := state
	switch action {
	case "cancel":
		if state == "succeeded" || state == "failed" || state == "cancelled" || state == "cancelling" {
			return nil, platform.ErrConflict
		}
		next = "cancelling"
		_, e = tx.ExecContext(ctx, "UPDATE workflow_steps SET generation=generation+1,revision=revision+1,state='cancelled' WHERE project_id=$1 AND run_id=$2 AND state IN ('pending','ready','running','waiting_review','blocked')", p, id)
		if e == nil {
			_, e = tx.ExecContext(ctx, "UPDATE jobs SET state='cancelled',lease_until=NULL,revision=revision+1,updated_at=clock_timestamp() WHERE project_id=$1 AND managed_run_id=$2 AND state IN ('queued','running')", p, id)
		}
		if e == nil {
			_, e = tx.ExecContext(ctx, "UPDATE workflow_step_attempts SET state='cancelled',finished_at=clock_timestamp() WHERE project_id=$1 AND run_id=$2 AND state='running'", p, id)
		}
	case "resume":
		if cause == "outcome_unknown" || cause == "membership_changed" {
			return nil, platform.Reason(platform.ErrConflict, cause)
		}
		if member, e := platform.MemberEpoch(ctx, tx, p, initiator, "editor"); e != nil || member != savedGen {
			return nil, platform.ErrForbidden
		}
		if state != "blocked" {
			return nil, platform.ErrConflict
		}
		next = "queued"
		_, e = tx.ExecContext(ctx, "UPDATE workflow_steps SET state='ready',generation=generation+1,revision=revision+1,block_reason=NULL WHERE project_id=$1 AND run_id=$2 AND state='blocked'", p, id)
	case "retry":
		if cause != "job_failed" && cause != "retryable_failure" {
			return nil, platform.Reason(platform.ErrConflict, "not_retryable")
		}
		if member, e := platform.MemberEpoch(ctx, tx, p, initiator, "editor"); e != nil || member != savedGen {
			return nil, platform.ErrForbidden
		}
		if state != "failed" {
			return nil, platform.ErrConflict
		}
		next = "queued"
		_, e = tx.ExecContext(ctx, "UPDATE workflow_steps SET state='ready',generation=generation+1,revision=revision+1,block_reason=NULL WHERE project_id=$1 AND run_id=$2 AND state='failed'", p, id)
	}
	if e != nil {
		return nil, e
	}
	if _, e = tx.ExecContext(ctx, "UPDATE workflow_runs SET state=$3,revision=revision+1,block_reason=NULL,updated_at=clock_timestamp() WHERE project_id=$1 AND id=$2", p, id, next); e != nil {
		return nil, e
	}
	if e = platform.Audit(ctx, tx, p, "run."+action, id); e != nil {
		return nil, e
	}
	response := map[string]any{"id": strconv.FormatInt(id, 10), "state": next, "revision": rev + 1}
	responseJSON, _ := json.Marshal(response)
	if _, e = tx.ExecContext(ctx, "INSERT INTO workflow_operations(project_id,run_id,request_key,fingerprint,response) VALUES($1,$2,$3,$4,$5)", p, id, key, fingerprint, responseJSON); e != nil {
		return nil, e
	}
	if e = tx.Commit(); e != nil {
		return nil, e
	}
	return response, nil
}
func (c *Core) DecideGate(ctx context.Context, p, id int64, step, decision string, expected int64, key, rationale string, reviewID int64) (any, error) {
	if step == "" || !IsRequestKey(key) || expected <= 0 || strings.TrimSpace(rationale) == "" || len(rationale) > 2000 || (decision != "accept" && decision != "return") {
		return nil, platform.ErrInvalid
	}
	tx, e := c.DB.BeginTx(ctx, nil)
	if e != nil {
		return nil, e
	}
	defer tx.Rollback()
	if e = platform.Authorize(ctx, tx, p, "owner"); e != nil {
		return nil, e
	}
	actor := platform.Actor(ctx)
	gen, e := platform.MemberEpoch(ctx, tx, p, actor, "owner")
	if e != nil {
		return nil, e
	}
	var state, initiator string
	var savedGen int64
	var rev int64
	e = tx.QueryRowContext(ctx, "SELECT state,revision,actor,actor_generation FROM workflow_runs WHERE project_id=$1 AND id=$2 FOR UPDATE", p, id).Scan(&state, &rev, &initiator, &savedGen)
	if e != nil {
		return nil, e
	}
	var prior int64
	var priorActor, priorDecision, priorRationale string
	var priorGen, priorExpected int64
	var priorReview sql.NullInt64
	e = tx.QueryRowContext(ctx, "SELECT id,actor,actor_generation,decision,rationale,review_id,expected_revision FROM workflow_gate_decisions WHERE project_id=$1 AND run_id=$2 AND step_key=$3 AND request_key=$4", p, id, step, key).Scan(&prior, &priorActor, &priorGen, &priorDecision, &priorRationale, &priorReview, &priorExpected)
	if e == nil {
		if priorActor != actor || priorGen != gen || priorDecision != decision || priorRationale != rationale || priorExpected != expected || priorReview.Int64 != reviewID {
			return nil, platform.ErrConflict
		}
		if e = tx.Commit(); e != nil {
			return nil, e
		}
		return map[string]any{"id": strconv.FormatInt(prior, 10), "actor": actor, "run_revision": priorExpected + 1}, nil
	}
	if !errors.Is(e, sql.ErrNoRows) {
		return nil, e
	}
	if member, e := platform.MemberEpoch(ctx, tx, p, initiator, "editor"); e != nil || member != savedGen {
		return nil, platform.ErrForbidden
	}
	if state != "waiting_review" || rev != expected {
		return nil, platform.ErrConflict
	}
	var stepState, kind string
	e = tx.QueryRowContext(ctx, "SELECT state,kind FROM workflow_steps WHERE project_id=$1 AND run_id=$2 AND step_key=$3 FOR UPDATE", p, id, step).Scan(&stepState, &kind)
	if e != nil {
		return nil, e
	}
	if !isReviewGate(kind) || stepState != "waiting_review" {
		return nil, platform.ErrConflict
	}
	if reviewID != 0 {
		if kind == contextGateKind || kind == "human.confirm@1" {
			return nil, platform.ErrInvalid
		}
		if e = checkGateReview(ctx, tx, p, id, step, reviewID); e != nil {
			return nil, e
		}
	}
	next := "succeeded"
	if decision == "return" {
		next = "blocked"
	}
	var decisionID int64
	e = tx.QueryRowContext(ctx, `INSERT INTO workflow_gate_decisions(project_id,run_id,step_key,request_key,actor,actor_generation,decision,rationale,review_id,expected_revision,resulting_revision) VALUES($1,$2,$3,$4,$5,$6,$7,$8,NULLIF($9::bigint,0),$10::bigint,$10::bigint+1) RETURNING id`, p, id, step, key, actor, gen, decision, rationale, reviewID, rev).Scan(&decisionID)
	if e != nil {
		return nil, e
	}
	if decision == "accept" && kind == "human.confirm@1" {
		if e = commitTypedApproval(ctx, tx, p, id, step, actor, decisionID); e != nil {
			return nil, e
		}
	} else if decision == "accept" {
		output, err := json.Marshal(map[string]any{"gate_decision": map[string]any{"id": strconv.FormatInt(decisionID, 10), "actor": actor, "decision": decision}})
		if err != nil {
			return nil, err
		}
		// Bind this gate to the exact checked predecessor output and decision.
		result, err := tx.ExecContext(ctx, `INSERT INTO workflow_checkpoints(project_id,run_id,step_key,attempt,schema_version,input_digest,output_digest,outputs)
			SELECT s.project_id,s.run_id,s.step_key,s.current_attempt,1,
			  encode(sha256(convert_to(string_agg(c.output_digest,',' ORDER BY c.step_key),'UTF8')),'hex'),$4,$5::jsonb
			FROM workflow_steps s CROSS JOIN LATERAL jsonb_array_elements(s.needs) n
			JOIN workflow_checkpoints c ON c.project_id=$1 AND c.run_id=$2 AND c.step_key=n->>'step' AND c.outputs ? (n->>'port')
			WHERE s.project_id=$1 AND s.run_id=$2 AND s.step_key=$3 GROUP BY s.project_id,s.run_id,s.step_key,s.current_attempt`, p, id, step, SHA256(string(output)), string(output))
		if err != nil {
			return nil, err
		}
		n, err := result.RowsAffected()
		if err != nil {
			return nil, err
		}
		if n != 1 {
			return nil, platform.ErrConflict
		}
	}
	if _, e = tx.ExecContext(ctx, "UPDATE workflow_steps SET state=$4,revision=revision+1 WHERE project_id=$1 AND run_id=$2 AND step_key=$3", p, id, step, next); e != nil {
		return nil, e
	}
	runState := "running"
	if decision == "return" {
		runState = "blocked"
	}
	if _, e = tx.ExecContext(ctx, "UPDATE workflow_runs SET state=$3,revision=revision+1,block_reason=CASE WHEN $3='blocked' THEN 'review_returned' ELSE NULL END,updated_at=clock_timestamp() WHERE project_id=$1 AND id=$2", p, id, runState); e != nil {
		return nil, e
	}
	if e = platform.Audit(ctx, tx, p, "gate."+decision, id); e != nil {
		return nil, e
	}
	if e = tx.Commit(); e != nil {
		return nil, e
	}
	return map[string]any{"id": strconv.FormatInt(decisionID, 10), "actor": actor, "run_revision": rev + 1}, nil
}
