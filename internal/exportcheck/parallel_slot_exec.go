package exportcheck

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/cyy081021/AEGIS/internal/agentruntime"
	"github.com/cyy081021/AEGIS/internal/coreb"
)

func (r *run) slotRunView(d *Delegation) run {
	view := *r
	view.ConversationID = d.ConversationID
	view.ConversationRevision = d.SlotConversationRevision
	view.CurrentSnapshot = d.SlotSnapshotID
	view.ModelCapability = d.Pin.Capability
	view.CapabilityEpoch = d.Pin.CapabilityEpoch
	view.RefusalNotice = d.SlotRefusalNotice
	view.slotOverride = d.Ordinal
	return view
}

// retrySlotOnce grants a parallel slot at most one bounded in-slot corrective
// turn for recoverable argument/question/verification refusals without failing siblings.
func retrySlotOnce(r *run, d *Delegation, notice string) bool {
	refusalUsed := d.SlotRefusalRetryUsed || (d.SlotRetryUsed && !d.SlotFormatRetryUsed)
	if refusalUsed || r.assignedCalls(d.Ordinal) >= d.ReservedCalls || len(r.Invocations) >= r.plan.MaxCalls {
		return false
	}
	d.SlotRefusalRetryUsed = true
	d.SlotRetryUsed = true
	d.SlotRefusalNotice = notice
	d.SlotState = SlotPendingModel
	return true
}

// retrySlotFormatOnce grants a parallel slot at most one bounded in-slot
// recovery turn for provider format/truncation invalid_output without
// consuming the slot's separate application refusal retry (SlotRefusalRetryUsed),
// while still marking SlotRetryUsed=true for public telemetry compatibility.
func retrySlotFormatOnce(r *run, d *Delegation, notice string) bool {
	if d.SlotFormatRetryUsed || r.assignedCalls(d.Ordinal) >= d.ReservedCalls || len(r.Invocations) >= r.plan.MaxCalls {
		return false
	}
	d.SlotFormatRetryUsed = true
	d.SlotRetryUsed = true
	d.SlotRefusalNotice = notice
	d.SlotState = SlotPendingModel
	return true
}

func (s *Service) freezeRunSnapshotForSlotTx(ctx context.Context, tx *sql.Tx, r *run, d *Delegation) (int64, error) {
	view := r.slotRunView(d)
	return s.freezeRunSnapshotTx(ctx, tx, &view)
}

func (s *Service) sendSlotRound(ctx context.Context, r *run, d *Delegation) (bool, error) {
	if r.assignedCalls(d.Ordinal) >= d.ReservedCalls || len(r.Invocations) >= r.plan.MaxCalls {
		finishSlot(d, "budget_exhausted", "", "slot_call_budget_exhausted", 0, nil)
		return true, nil
	}
	// Ensure the slot has a role/focus-tailored frozen snapshot before dispatch.
	if d.SlotSnapshotID == 0 || len(r.Actions) > 0 {
		tx, err := s.DB.BeginTx(ctx, nil)
		if err != nil {
			return false, err
		}
		snapID, err := s.freezeRunSnapshotForSlotTx(ctx, tx, r, d)
		if err != nil {
			_ = tx.Rollback()
			finishSlot(d, "failed", "", "slot_snapshot_rejected", 0, nil)
			return true, nil
		}
		if err := tx.Commit(); err != nil {
			return false, err
		}
		d.SlotSnapshotID = snapID
	}

	view := r.slotRunView(d)
	content, err := roundMessage(view)
	if err != nil {
		finishSlot(d, "failed", "", "slot_round_message_error", 0, nil)
		return true, nil
	}

	n := len(r.Invocations) + 1
	slotCtx := coreb.WithInvocationAuthority(ctx, s.slotInvocationAuthority(r, d))
	slotCtx = withSlotResearchProjection(slotCtx, *r, d.Ordinal, d.SlotSnapshotID, s.Conversation.Blobs)

	var invID int64
	if d.ConversationID == 0 {
		q := coreb.CreateRequest{RequestKey: r.key("round", n), Message: content, ContextSnapshotID: d.SlotSnapshotID}
		q.Manifest.ID, q.Manifest.Version = d.Pin.ManifestID, d.Pin.ManifestVersion
		res, createErr := s.Conversation.Create(slotCtx, r.project, q)
		if errors.Is(createErr, agentruntime.ErrBusy) {
			return false, nil
		}
		if createErr != nil {
			finishSlot(d, "failed", "", "slot_model_admission:"+refusalReason(createErr), 0, nil)
			return true, nil
		}
		invID = res.InvocationID
		d.ConversationID = res.ID
		d.SlotConversationRevision = res.Revision
	} else {
		q := coreb.AppendRequest{
			RequestKey: r.key("round", n), Revision: d.SlotConversationRevision,
			Content: content, ContextSnapshotID: d.SlotSnapshotID,
		}
		res, appendErr := s.Conversation.Append(slotCtx, r.project, d.ConversationID, q)
		if errors.Is(appendErr, agentruntime.ErrBusy) {
			return false, nil
		}
		if appendErr != nil {
			finishSlot(d, "failed", "", "slot_model_admission:"+refusalReason(appendErr), 0, nil)
			return true, nil
		}
		invID = res.InvocationID
		d.SlotConversationRevision = res.Revision
	}

	d.SlotInvocationID = invID
	d.SlotStampRevision = r.revision
	d.SlotRefusalNotice = ""
	d.SlotState = SlotAwaitingModel
	r.Invocations = append(r.Invocations, Round{
		ID: invID, ConversationID: d.ConversationID, Delegation: d.Ordinal,
		Snapshot: d.SlotSnapshotID, State: "accepted",
	})
	return true, nil
}

func (s *Service) applySlotStep(ctx context.Context, r *run, d *Delegation, proposal *Round, raw json.RawMessage) error {
	step, err := agentruntime.ValidateResearchStepRaw(raw)
	if err != nil {
		if retrySlotOnce(r, d, "research_step_malformed: return one valid research-step@1 JSON object") {
			return nil
		}
		finishSlot(d, "failed", "", "research_step_malformed", proposal.ID, nil)
		return nil
	}
	proposal.State = "decided"
	proposal.Rationale = step.Thought
	if step.BlackboardNote != nil && !(step.Kind == agentruntime.StepAct && step.Action != nil && step.Action.Tool == UpdateBlackboardControl) {
		applyBlackboardSidecar(r, d, step.BlackboardNote)
	}

	switch step.Kind {
	case agentruntime.StepPropose:
		rawProposal, encodeErr := proposalBlockJSON(step.Proposal)
		if encodeErr != nil {
			if retrySlotOnce(r, d, "research_step_malformed: invalid propose payload") {
				return nil
			}
			finishSlot(d, "failed", "", "research_step_malformed", proposal.ID, nil)
			return nil
		}
		admitted, admitErr := s.writeQuestionDecisionForTurn(ctx, r, *proposal, d.ConversationID, true, agentruntime.QuestionProposal, rawProposal)
		if admitErr != nil {
			reason := "question_step_rejected:" + refusalReason(admitErr)
			if retrySlotOnce(r, d, reason) {
				return nil
			}
			finishSlot(d, "failed", "", reason, proposal.ID, nil)
			return nil
		}
		if admitted.Key != "" {
			proposal.Hypothesis = admitted.Statement
		}
	case agentruntime.StepCheck:
		rawCheck, encodeErr := checkBlockJSON(step.Check)
		if encodeErr != nil {
			if retrySlotOnce(r, d, "research_step_malformed: invalid check payload") {
				return nil
			}
			finishSlot(d, "failed", "", "research_step_malformed", proposal.ID, nil)
			return nil
		}
		settled, checkErr := s.writeQuestionDecisionForTurn(ctx, r, *proposal, d.ConversationID, true, agentruntime.QuestionCheck, rawCheck)
		if checkErr != nil {
			reason := "question_step_rejected:" + refusalReason(checkErr)
			if retrySlotOnce(r, d, reason) {
				return nil
			}
			finishSlot(d, "failed", "", reason, proposal.ID, nil)
			return nil
		}
		proposal.Judgment = string(settled.State)
	case agentruntime.StepAct:
		if step.Action == nil {
			finishSlot(d, "failed", "", "research_step_malformed", proposal.ID, nil)
			return nil
		}
		if step.Action.Tool == VerifierContract {
			if retrySlotOnce(r, d, `finding_verification:tool_name_invalid (action.tool MUST be "verify_finding", never the contract name "finding-verification@1")`) {
				return nil
			}
			finishSlot(d, "failed", "", "finding_verification:tool_name_invalid", proposal.ID, nil)
			return nil
		}
		if step.Action.Tool == VerifyFindingControl {
			if _, vErr := s.admitFindingVerifications(ctx, r, d, *proposal, step); vErr != nil {
				reason := "finding_verification:" + refusalReason(vErr)
				hint := reason
				if refusalReason(vErr) == "verify_finding_basis_invalid" {
					hint = fmt.Sprintf("%s (basis must be non-empty and <= %d characters)", reason, maxVerifyFindingBasisRune)
				}
				if retrySlotOnce(r, d, hint) {
					return nil
				}
				finishSlot(d, "failed", "", reason, proposal.ID, nil)
				return nil
			}
			if r.assignedCalls(d.Ordinal) >= d.ReservedCalls {
				finishSlot(d, "budget_exhausted", "", "slot_call_budget_exhausted", proposal.ID, nil)
				return nil
			}
			d.SlotState = SlotPendingModel
			return nil
		}
		if step.Action.Tool == UpdateBlackboardControl {
			if bErr := admitBlackboardUpdate(r, d, step.Action.Arguments); bErr != nil {
				reason := "blackboard_update:" + refusalReason(bErr)
				if retrySlotOnce(r, d, reason) {
					return nil
				}
				finishSlot(d, "failed", "", reason, proposal.ID, nil)
				return nil
			}
			if r.assignedCalls(d.Ordinal) >= d.ReservedCalls {
				finishSlot(d, "budget_exhausted", "", "slot_call_budget_exhausted", proposal.ID, nil)
				return nil
			}
			d.SlotState = SlotPendingModel
			return nil
		}
		if step.Action.Tool == DelegateParallelControl || strings.HasPrefix(step.Action.Tool, "delegate_") {
			if d.Depth >= MaxDelegationDepth {
				finishSlot(d, "failed", "", "delegation_depth_exceeded", proposal.ID, nil)
				return nil
			}
			if step.Action.Tool != DelegateParallelControl {
				finishSlot(d, "failed", "", "delegation_not_available", proposal.ID, nil)
				return nil
			}
			if _, bErr := r.beginParallelDelegation(
				d.Ordinal, step.Action.Arguments, step.Thought, proposal.ID,
				d.ConversationID, d.SlotConversationRevision, d.SlotSnapshotID,
				d.Pin.Capability, d.Pin.CapabilityEpoch,
			); bErr != nil {
				finishSlot(d, "failed", "", refusalReason(bErr), proposal.ID, nil)
			}
			return nil
		}
		return s.admitSlotControl(ctx, r, d, proposal, step)
	case agentruntime.StepFinish:
		proposal.Judgment = "finished"
		sources, srcErr := s.delegationSources(ctx, *r, *proposal, step.Citations)
		if srcErr != nil {
			finishSlot(d, "failed", "", "specialist_result_sources", proposal.ID, nil)
			return nil
		}
		d.Evidence = sources
		finishSlot(d, "returned", step.Summary, "", proposal.ID, step.Citations)
		return nil
	}

	if r.assignedCalls(d.Ordinal) >= d.ReservedCalls {
		finishSlot(d, "budget_exhausted", "", "slot_call_budget_exhausted", proposal.ID, nil)
		return nil
	}
	d.SlotState = SlotPendingModel
	return nil
}
