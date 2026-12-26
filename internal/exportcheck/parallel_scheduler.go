package exportcheck

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"log"

	"github.com/cyy081021/AEGIS/internal/agentcap"
	"github.com/cyy081021/AEGIS/internal/agentruntime"
	"github.com/cyy081021/AEGIS/internal/coreb"
	"github.com/cyy081021/AEGIS/internal/platform"
)

// advanceParallelBatch progresses every active worker slot in the current
// deepest concurrent batch in one Reconcile pass. Slots execute in isolated
// Core-B conversations and Execution runs; a single slot failure is isolated
// and never aborts its siblings.
func (s *Service) advanceParallelBatch(ctx context.Context, r *run) error {
	batchID := r.activeBatchID()
	if batchID <= 0 {
		return nil
	}
	ledger, err := s.questionsFor(ctx, r.project, r.id)
	if err != nil {
		return err
	}
	r.ledger = ledger
	if len(r.Actions) > 0 {
		if graphs, gErr := s.projectGraphsFor(ctx, r.project); gErr == nil {
			r.graphs = graphs
		}
	}

	progressed := false
	slots := r.batchSlots(batchID)
	for _, d := range slots {
		if d.State != "active" {
			continue
		}
		// Refresh pointer in case r.Delegations reallocated on a sub-batch spawn.
		d = r.delegationByOrdinal(d.Ordinal)
		if d == nil || d.State != "active" {
			continue
		}
		var stepProg bool
		var stepErr error
		switch d.SlotState {
		case "", SlotPendingModel:
			stepProg, stepErr = s.sendSlotRound(ctx, r, d)
		case SlotAwaitingModel:
			stepProg, stepErr = s.pollSlotDecision(ctx, r, d)
		case SlotPendingWork, SlotAwaitingWork, SlotAwaitingWorkflow, SlotAwaitingExecution:
			stepProg, stepErr = s.advanceSlotExecution(ctx, r, d)
		}
		if stepErr != nil {
			return stepErr
		}
		if stepProg {
			progressed = true
		}
		// If a Depth-1 Lead just spawned a Depth-2 sub-batch, persist immediately
		// so the next tick drives the Depth-2 Micro-Workers concurrently.
		if r.activeBatchID() != batchID {
			return s.transition(ctx, r, "awaiting_model", "")
		}
	}

	if _, allDone := r.batchAllTerminal(batchID); allDone {
		return s.completeActiveBatch(ctx, r, batchID)
	}
	if progressed {
		return s.transition(ctx, r, "awaiting_model", "")
	}
	return nil
}

func (s *Service) completeActiveBatch(ctx context.Context, r *run, batchID int) error {
	slots := r.batchSlots(batchID)
	parentOrdinal := 0
	if len(slots) > 0 {
		parentOrdinal = slots[0].ParentOrdinal
	}
	// Pop top batch from ActiveBatchStack.
	if len(r.ActiveBatchStack) > 0 && r.ActiveBatchStack[len(r.ActiveBatchStack)-1] == batchID {
		r.ActiveBatchStack = r.ActiveBatchStack[:len(r.ActiveBatchStack)-1]
	}

	// Refresh snapshot for parent so all observations from the completed batch
	// are pinned and role-selected before the parent's Reduce turn.
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	nextState := "pending_model"
	if parentOrdinal > 0 {
		parent := r.delegationByOrdinal(parentOrdinal)
		if parent == nil {
			return platform.ErrConflict
		}
		if parent.BatchID > 0 {
			// Parent itself lives in an outer parallel batch: resume its slot.
			snapID, err := s.freezeRunSnapshotForSlotTx(ctx, tx, r, parent)
			if err != nil {
				return err
			}
			parent.SlotSnapshotID = snapID
			parent.SlotState = SlotPendingModel
			nextState = "awaiting_model"
		} else {
			// Parent is a serial Depth-1 Lead: restore its live conversation & snapshot.
			parent.SlotState = ""
			snapID, err := s.freezeRunSnapshotTx(ctx, tx, r)
			if err != nil {
				return err
			}
			r.CurrentSnapshot = snapID
		}
	} else {
		// Parent is Coordinator (Depth 0).
		snapID, err := s.freezeRunSnapshotTx(ctx, tx, r)
		if err != nil {
			return err
		}
		r.CurrentSnapshot = snapID
	}
	return s.saveAndCommit(ctx, tx, r, nextState, "")
}

func (s *Service) pollSlotDecision(ctx context.Context, r *run, d *Delegation) (bool, error) {
	if d.SlotInvocationID <= 0 || d.ConversationID <= 0 {
		finishSlot(d, "failed", "", "slot_invocation_missing", 0, nil)
		return true, nil
	}
	if _, err := s.Conversation.ExpireAccepted(ctx, r.project, d.ConversationID, d.SlotInvocationID); err != nil {
		return false, err
	}
	var state string
	var raw []byte
	var revision int64
	var isCurrent bool
	err := s.DB.QueryRowContext(ctx, `SELECT i.state,c.revision,coalesce(m.content,''),(c.state='open' AND c.next_seq=i.user_seq+2)
		FROM coreb_invocations i JOIN coreb_conversations c ON (c.project_id,c.id)=(i.project_id,i.conversation_id)
		LEFT JOIN coreb_messages m ON (m.project_id,m.conversation_id,m.seq,m.role)=(i.project_id,i.conversation_id,i.user_seq+1,'assistant')
		WHERE i.project_id=$1 AND i.id=$2 AND i.conversation_id=$3 AND c.actor=$4`,
		r.project, d.SlotInvocationID, d.ConversationID, r.actor).Scan(&state, &revision, &raw, &isCurrent)
	if err != nil {
		return false, err
	}
	switch state {
	case "accepted", "running":
		return false, nil
	case "succeeded":
		if !isCurrent {
			finishSlot(d, "failed", "", "conversation_revision_changed", d.SlotInvocationID, nil)
			return true, nil
		}
		proposal := r.roundByID(d.SlotInvocationID)
		if proposal == nil {
			finishSlot(d, "failed", "", "slot_round_missing", d.SlotInvocationID, nil)
			return true, nil
		}
		proposal.State = state
		d.SlotConversationRevision = revision
		return true, s.applySlotStep(ctx, r, d, proposal, json.RawMessage(raw))
	default:
		// Isolate sibling failure: allow 1 bounded in-slot retry on invalid_output
		// (matching serial worker recovery) before failing the slot and refunding budget.
		if proposal := r.roundByID(d.SlotInvocationID); proposal != nil {
			proposal.State = state
		}
		if state == "invalid_output" {
			d.SlotConversationRevision = revision
			diagNotice, diagSummary := s.diagnoseSlotInvalidOutput(ctx, r, d.SlotInvocationID)
			if retrySlotFormatOnce(r, d, diagNotice) {
				log.Printf("research run %d: parallel slot %d (%s) retrying once after invalid_output (%s)", r.id, d.Ordinal, d.Specialist, diagSummary)
				return true, nil
			}
			log.Printf("research run %d: parallel slot %d (%s) ended with invocation state %q (%s)", r.id, d.Ordinal, d.Specialist, state, diagSummary)
			finishSlot(d, state, "", "invocation_"+state, d.SlotInvocationID, nil)
			return true, nil
		}
		log.Printf("research run %d: parallel slot %d (%s) ended with invocation state %q", r.id, d.Ordinal, d.Specialist, state)
		finishSlot(d, state, "", "invocation_"+state, d.SlotInvocationID, nil)
		return true, nil
	}
}

func (r *run) roundByID(invID int64) *Round {
	for i := range r.Invocations {
		if r.Invocations[i].ID == invID {
			return &r.Invocations[i]
		}
	}
	return nil
}

func (s *Service) slotInvocationAuthority(r *run, d *Delegation) coreb.InvocationAuthority {
	return coreb.InvocationAuthority{
		Project: r.project, Member: r.epoch, Model: r.ModelEpoch,
		CapabilityEpoch: d.Pin.CapabilityEpoch, Actor: r.actor, Capability: d.Pin.Capability,
		ParallelSlots: r.plan.effectiveMaxConcurrent(),
	}
}

func (s *Service) checkSlotGrantTx(ctx context.Context, tx *sql.Tx, r run, d *Delegation) error {
	epoch, err := agentcap.GrantEpoch(ctx, tx, r.project, d.Pin.Capability)
	if err != nil {
		return err
	}
	if epoch != d.Pin.CapabilityEpoch {
		return platform.Reason(platform.ErrForbidden, fmt.Sprintf("slot_%d_capability_changed", d.Ordinal))
	}
	return nil
}

// diagnoseSlotInvalidOutput reads the verified rejected draft (or incomplete
// output classification) for a failed parallel slot invocation so the single
// corrective retry tells the worker exactly which field/rule failed.
func (s *Service) diagnoseSlotInvalidOutput(ctx context.Context, r *run, invID int64) (string, string) {
	const fallback = "invalid_output: return exactly one complete valid research-step@1 JSON object (schema_version=1, kind, thought, and one matching payload: action.{tool,arguments} for act, top-level summary for finish)"
	if s.DB == nil || invID <= 0 {
		return fallback, "no_db_diag"
	}
	diagCtx := ctx
	if platform.Actor(diagCtx) == "" && r != nil && r.actor != "" {
		diagCtx = platform.WithActor(diagCtx, r.actor)
	}
	// Do not mark this tx ReadOnly: platform.Authorize executes SELECT ... FOR SHARE
	// on members, which PostgreSQL rejects with SQLSTATE 25006 in a read-only tx.
	tx, err := s.DB.BeginTx(diagCtx, nil)
	if err != nil {
		return fallback, "tx_err"
	}
	defer tx.Rollback()
	var sourceCount int
	_ = tx.QueryRowContext(diagCtx, `SELECT source_count FROM coreb_invocations WHERE project_id=$1 AND id=$2`, r.project, invID).Scan(&sourceCount)
	raw, ok, rawErr := s.Conversation.RejectedOutput(diagCtx, tx, r.project, invID)
	if rawErr == nil && ok {
		if diag := agentruntime.DiagnoseResearchStep(raw, sourceCount); diag != nil {
			summary := diag.Error()
			return fmt.Sprintf("invalid_output (%s): fix that exact field and return one valid research-step@1 JSON object (action.{tool,arguments} for act; top-level summary for finish)", summary), summary
		}
	}
	_, kind, incOK, incErr := s.Conversation.RejectedIncompleteOutput(diagCtx, tx, r.project, invID)
	if incErr == nil && incOK && kind != "" {
		summary := "incomplete:" + kind
		if kind == "invalid_json" {
			return "invalid_output (invalid_json): return raw JSON only with no Markdown code fences (no ```json), no commentary, and valid JSON escaping", summary
		}
		return fmt.Sprintf("invalid_output (%s): return one complete, non-empty, valid research-step@1 JSON object", summary), summary
	}
	if rawErr != nil || incErr != nil {
		log.Printf("research run %d: diagnoseSlotInvalidOutput inv=%d rawErr=%v incErr=%v", r.id, invID, rawErr, incErr)
	}
	return fallback, "unspecified_invalid_output"
}

// Keep unused import check clean while agentruntime is referenced in parallel_slot_exec.go.
var _ = agentruntime.StepAct
