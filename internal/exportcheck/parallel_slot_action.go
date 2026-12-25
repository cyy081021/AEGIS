package exportcheck

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/cyy081021/AEGIS/internal/agentruntime"
	"github.com/cyy081021/AEGIS/internal/execution"
	"github.com/cyy081021/AEGIS/internal/platform"
	"github.com/cyy081021/AEGIS/internal/research"
	"github.com/cyy081021/AEGIS/internal/workflow"
)

func (r *run) actionByOrdinal(ordinal int) *Action {
	for i := range r.Actions {
		if r.Actions[i].Ordinal == ordinal {
			return &r.Actions[i]
		}
	}
	return nil
}

func (s *Service) admitSlotControl(ctx context.Context, r *run, d *Delegation, proposal *Round, step agentruntime.ResearchStepValue) error {
	name := step.Action.Tool
	sp, ok := r.plan.specialist(d.Specialist)
	if !ok || !slices.Contains(sp.Controls, name) {
		if retrySlotOnce(r, d, "specialist_control_not_permitted: control_not_in_available_controls") {
			return nil
		}
		finishSlot(d, "failed", "", "specialist_control_not_permitted", proposal.ID, nil)
		return nil
	}
	if r.assignedExecutions(d.Ordinal) >= d.ReservedExecutions || len(r.Actions) >= r.plan.MaxExecutions {
		finishSlot(d, "budget_exhausted", "", "slot_execution_budget_exhausted", proposal.ID, nil)
		return nil
	}
	var selected *fixedControl
	for _, control := range r.plan.controls() {
		if control.name == name {
			selected = &control
			break
		}
	}
	if selected == nil {
		finishSlot(d, "failed", "", "unregistered_action", proposal.ID, nil)
		return nil
	}
	ordinal := len(r.Actions) + 1
	action := Action{
		Delegation: d.Ordinal, Ordinal: ordinal, InvocationID: proposal.ID, Revision: r.revision,
		Capability: selected.capability, Version: selected.version, Operation: selected.operation,
		Control: name, Rationale: step.Thought, References: step.Citations,
		Inputs: selected.inputs, State: "admitted",
		Environment:  &ActionEnvironment{"linux/amd64", r.fixtureFence(selected.capability).Deployment, toolTimeoutFor(selected.capability).Milliseconds()},
		ExecutionKey: r.key("execution", ordinal), RetryPolicy: "new_run_only_no_unknown_replay", Admission: "accepted",
	}
	var prepErr error
	switch {
	case r.plan.materialQuery(name) != nil:
		action, prepErr = s.prepareMaterialQueryForSlot(ctx, r, d, *proposal, action, step.Action.Arguments)
	case r.plan.httpExperiment(name) != nil:
		action, prepErr = s.prepareHTTPExperimentForSlot(ctx, r, d, *proposal, action, step.Action.Arguments)
	case r.plan.binaryReplay(name) != nil:
		action, prepErr = s.prepareBinaryReplayForSlot(ctx, r, d, *proposal, action, step.Action.Arguments)
	case len(step.Action.Arguments) != 0:
		prepErr = platform.Reason(platform.ErrInvalid, "control_arguments_unsupported")
	}
	if prepErr != nil {
		reason := "slot_control_rejected:" + refusalReason(prepErr)
		if retrySlotOnce(r, d, reason) {
			return nil
		}
		finishSlot(d, "failed", "", reason, proposal.ID, nil)
		return nil
	}
	r.Actions = append(r.Actions, action)
	d.SlotActionOrdinal = ordinal
	d.SlotState = SlotPendingWork
	return nil
}

func (s *Service) advanceSlotExecution(ctx context.Context, r *run, d *Delegation) (bool, error) {
	a := r.actionByOrdinal(d.SlotActionOrdinal)
	if a == nil {
		finishSlot(d, "failed", "", "slot_action_missing", d.SlotInvocationID, nil)
		return true, nil
	}
	switch d.SlotState {
	case SlotPendingWork:
		src, err := s.objective(ctx, *r)
		if err != nil {
			finishSlot(d, "failed", "", "slot_objective_source", d.SlotInvocationID, nil)
			return true, nil
		}
		id, err := (workflow.Store{DB: s.DB}).EnqueueKey(ctx, r.project, src.ID, r.key("work", a.Ordinal))
		if err != nil {
			finishSlot(d, "failed", "", "slot_work_admission", d.SlotInvocationID, nil)
			return true, nil
		}
		a.WorkUnitID, a.State = id, "work_enqueued"
		d.SlotState = SlotAwaitingWork
		return true, nil

	case SlotAwaitingWork:
		work, err := (workflow.Store{DB: s.DB}).Get(ctx, r.project, a.WorkUnitID)
		if err != nil {
			return false, err
		}
		if work.State == "queued" || work.State == "running" {
			return false, nil
		}
		if work.State != "succeeded" {
			a.State = work.State
			finishSlot(d, "failed", "", "work_unit_"+work.State, d.SlotInvocationID, nil)
			return true, nil
		}
		res, err := s.Workflow.StartBoundRun(ctx, r.project, r.plan.DefinitionID, r.plan.DefinitionVersion, r.key("workflow", a.Ordinal), a.Inputs)
		if err != nil {
			finishSlot(d, "failed", "", "slot_workflow_admission", d.SlotInvocationID, nil)
			return true, nil
		}
		receipt, ok := res.(workflow.RunReceipt)
		if !ok {
			finishSlot(d, "failed", "", "slot_workflow_receipt", d.SlotInvocationID, nil)
			return true, nil
		}
		a.WorkflowRunID, a.State = receipt.ID, "binding_inputs"
		d.SlotState = SlotAwaitingWorkflow
		return true, nil

	case SlotAwaitingWorkflow:
		var state string
		if err := s.DB.QueryRowContext(ctx,
			"SELECT state FROM workflow_runs WHERE project_id=$1 AND id=$2 AND actor=$3",
			r.project, a.WorkflowRunID, r.actor).Scan(&state); err != nil {
			return false, err
		}
		if state == "queued" || state == "running" {
			return false, nil
		}
		if state != "succeeded" {
			a.State = state
			finishSlot(d, "failed", "", "workflow_"+state, d.SlotInvocationID, nil)
			return true, nil
		}
		timeout := toolTimeoutFor(a.Capability)
		if time.Until(r.deadline) < timeout {
			finishSlot(d, "budget_exhausted", "", "tool_deadline", d.SlotInvocationID, nil)
			return true, nil
		}
		fence := r.fixtureFence(a.Capability)
		id, err := s.Execution.StartFixture(ctx, r.project, execution.FixtureRequest{
			Run: platform.DecimalID(a.WorkflowRunID), Tool: a.Capability, Key: r.key("execution", a.Ordinal),
			Timeout: int(timeout.Milliseconds()), Expected: &fence,
			Scope: &execution.FixtureScope{Check: r.id, Revision: r.revision, Goal: r.plan.GoalID, GoalVersion: r.plan.GoalVersion,
				Conversation: d.ConversationID, ConversationRevision: d.SlotConversationRevision, ModelEpoch: r.ModelEpoch,
				CapabilityEpoch: d.Pin.CapabilityEpoch, ModelCapability: d.Pin.Capability},
		})
		if errors.Is(err, execution.ErrBusy) {
			return false, nil
		}
		if err != nil {
			finishSlot(d, "failed", "", "slot_execution_admission", d.SlotInvocationID, nil)
			return true, nil
		}
		a.ExecutionID, a.State = id, "executing"
		d.SlotState = SlotAwaitingExecution
		return true, nil

	case SlotAwaitingExecution:
		var state string
		if err := s.DB.QueryRowContext(ctx, "SELECT state FROM executions WHERE project_id=$1 AND id=$2 AND actor=$3",
			r.project, a.ExecutionID, r.actor).Scan(&state); err != nil {
			return false, err
		}
		if state == "running" || state == "cancel_requested" {
			return false, nil
		}
		if state != "succeeded" {
			a.State, a.Failure = state, "execution_"+state
			finishSlot(d, "failed", "", "execution_"+state, d.SlotInvocationID, nil)
			return true, nil
		}
		return true, s.observeSlot(ctx, r, d, a)
	}
	return false, nil
}

func (s *Service) observeSlot(ctx context.Context, r *run, d *Delegation, a *Action) error {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := s.checkFixtureFences(ctx, tx, *r); err != nil {
		finishSlot(d, "failed", "", "execution_grant_changed", d.SlotInvocationID, nil)
		return nil
	}
	obs, err := research.RecordFixedExecutionObservationTx(ctx, tx, r.project, a.ExecutionID, a.Capability)
	if err != nil {
		finishSlot(d, "failed", "", "execution_observation_rejected", d.SlotInvocationID, nil)
		return nil
	}
	if err = platform.Audit(ctx, tx, r.project, "export_check.observation", obs.ObservationID); err != nil {
		return err
	}
	a.State, a.Observation = "observed", &obs
	if err = syncObservationGraphTx(ctx, tx, *r, *a); err != nil {
		return err
	}
	snapID, err := s.freezeRunSnapshotForSlotTx(ctx, tx, r, d)
	if err != nil {
		finishSlot(d, "failed", "", "observation_context_rejected", d.SlotInvocationID, nil)
		return nil
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	d.SlotSnapshotID = snapID
	d.SlotActionOrdinal = 0
	if r.assignedCalls(d.Ordinal) >= d.ReservedCalls {
		finishSlot(d, "budget_exhausted", "", "slot_call_budget_exhausted", d.SlotInvocationID, nil)
		return nil
	}
	d.SlotState = SlotPendingModel
	return nil
}
