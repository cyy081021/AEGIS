package exportcheck

import (
	"context"
	"database/sql"
	"errors"

	"github.com/cyy081021/AEGIS/internal/platform"
	"github.com/cyy081021/AEGIS/internal/workflow"
)

// Stop reconciles only identifiable operations. In particular, finding an
// execution by its key is read-only: a missing record never starts the tool.
func (s *Service) stop(ctx context.Context, r *run) error {
	pending := false
	// A worker may not have created its own conversation yet. The saved parent
	// still belongs to this run and must stop with it, not remain writable.
	if d := r.activeDelegation(); d != nil && d.ParentConversationID != 0 && d.ParentConversationID != r.ConversationID {
		var state string
		var revision int64
		err := s.DB.QueryRowContext(ctx, "SELECT state,revision FROM coreb_conversations WHERE project_id=$1 AND id=$2 AND actor=$3",
			r.project, d.ParentConversationID, r.actor).Scan(&state, &revision)
		if err != nil {
			return err
		}
		if state == "open" {
			err = s.Conversation.Stop(ctx, r.project, d.ParentConversationID, revision, r.key("stop_parent", d.Ordinal))
			if err != nil && !errors.Is(err, platform.ErrForbidden) && !errors.Is(err, sql.ErrNoRows) {
				return err
			}
		}
	}
	if r.ConversationID == 0 {
		first := 1
		if r.activeDelegation() != nil {
			first = len(r.Invocations) + 1
		}
		err := s.DB.QueryRowContext(ctx, "SELECT id FROM coreb_conversations WHERE project_id=$1 AND actor=$2 AND request_key=$3",
			r.project, r.actor, r.key("round", first)).Scan(&r.ConversationID)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return err
		}
	}
	if r.ConversationID != 0 {
		var recovered Round
		err := s.DB.QueryRowContext(ctx, `SELECT id,state FROM coreb_invocations WHERE project_id=$1 AND conversation_id=$2 AND request_key=$3`,
			r.project, r.ConversationID, r.key("round", len(r.Invocations)+1)).Scan(&recovered.ID, &recovered.State)
		if err == nil {
			// Append may have committed before the run checkpoint. Cancellation
			// must retain that invocation as spent, even if it first recorded an
			// apparently unsent reservation.
			if c := r.Correction; c != nil && c.NewInvocation == 0 && c.Request != nil &&
				c.ConversationID == r.ConversationID && c.Request.RequestKey == r.key("round", len(r.Invocations)+1) {
				c.NewInvocation, c.InvocationState, c.Outcome = recovered.ID, recovered.State, "sent"
				c.ResultReason = ""
			}
			recovered.Snapshot = r.CurrentSnapshot
			recovered.ConversationID = r.ConversationID
			if d := r.activeDelegation(); d != nil {
				recovered.Delegation = d.Ordinal
				d.ConversationID = r.ConversationID
			}
			r.Invocations = append(r.Invocations, recovered)
		} else if !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		var revision int64
		var state string
		err = s.DB.QueryRowContext(ctx, "SELECT state,revision FROM coreb_conversations WHERE project_id=$1 AND id=$2 AND actor=$3",
			r.project, r.ConversationID, r.actor).Scan(&state, &revision)
		if err != nil {
			return err
		}
		if state == "open" {
			err = s.Conversation.Stop(ctx, r.project, r.ConversationID, revision, r.key("stop", 1))
			if err != nil && !errors.Is(err, platform.ErrForbidden) && !errors.Is(err, sql.ErrNoRows) {
				return err
			}
		}
		for n := range r.Invocations {
			v := &r.Invocations[n]
			conversationID := v.ConversationID
			if conversationID == 0 {
				conversationID = r.ConversationID
			}
			if err = s.DB.QueryRowContext(ctx, "SELECT state FROM coreb_invocations WHERE project_id=$1 AND id=$2 AND conversation_id=$3",
				r.project, v.ID, conversationID).Scan(&v.State); err != nil {
				return err
			}
			pending = pending || v.State == "running" || v.State == "accepted"
			if c := r.Correction; c != nil && c.NewInvocation == v.ID {
				c.InvocationState = v.State
			}
		}
	}
	// Stop any active concurrent delegation conversations cleanly.
	for _, d := range r.activeDelegations() {
		if d.ConversationID == 0 || d.ConversationID == r.ConversationID {
			continue
		}
		var state string
		var revision int64
		if err := s.DB.QueryRowContext(ctx, "SELECT state,revision FROM coreb_conversations WHERE project_id=$1 AND id=$2 AND actor=$3",
			r.project, d.ConversationID, r.actor).Scan(&state, &revision); err == nil && state == "open" {
			_ = s.Conversation.Stop(ctx, r.project, d.ConversationID, revision, r.key("stop_slot", d.Ordinal))
		}
	}
	if len(r.Actions) > 0 {
		last := &r.Actions[len(r.Actions)-1]
		if err := s.stopWork(ctx, r, last); err != nil {
			return err
		}
		var err error
		var working bool
		working, err = s.stopExecution(ctx, r, last)
		if err != nil {
			return err
		}
		pending = pending || working
	}
	if pending {
		return nil
	}
	for _, d := range r.activeDelegations() {
		finishSlot(d, "stopped", "", "run_stopped", 0, nil)
	}
	r.ActiveBatchStack = nil
	switch r.Reason {
	case "wall_budget":
		return s.transition(ctx, r, "budget_exhausted", r.Reason)
	case "actor_requested_stop":
		return s.transition(ctx, r, "cancelled", r.Reason)
	default:
		return s.transition(ctx, r, "blocked", r.Reason)
	}
}

func (s *Service) stopWork(ctx context.Context, r *run, a *Action) error {
	var state string
	var revision int64
	err := s.DB.QueryRowContext(ctx, `SELECT id,state,revision FROM jobs WHERE project_id=$1 AND request_actor=$2 AND request_key=$3`,
		r.project, r.actor, r.key("work", a.Ordinal)).Scan(&a.WorkUnitID, &state, &revision)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	if err == nil && (state == "queued" || state == "running" || state == "blocked") {
		err = (workflow.Store{DB: s.DB}).Transition(ctx, r.project, a.WorkUnitID, revision, "cancel")
		if err != nil && !errors.Is(err, platform.ErrForbidden) && !errors.Is(err, platform.ErrConflict) {
			return err
		}
	}
	err = s.DB.QueryRowContext(ctx, `SELECT id,state,revision FROM workflow_runs WHERE project_id=$1 AND actor=$2 AND request_key=$3`,
		r.project, r.actor, r.key("workflow", a.Ordinal)).Scan(&a.WorkflowRunID, &state, &revision)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	if err == nil && (state == "queued" || state == "running" || state == "blocked") {
		_, err = s.Workflow.ActOnRun(ctx, r.project, a.WorkflowRunID, "cancel", revision, r.key("cancel_workflow", a.Ordinal), "fixed check stopped")
		if err != nil && !errors.Is(err, platform.ErrForbidden) && !errors.Is(err, platform.ErrConflict) {
			return err
		}
	}
	return nil
}

func (s *Service) stopExecution(ctx context.Context, r *run, a *Action) (bool, error) {
	var state string
	err := s.DB.QueryRowContext(ctx, `SELECT id,state FROM executions WHERE project_id=$1 AND actor=$2 AND request_key=$3`,
		r.project, r.actor, r.key("execution", a.Ordinal)).Scan(&a.ExecutionID, &state)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if a.Observation == nil {
		a.State = state
	}
	if state == "running" {
		err = s.Execution.Cancel(ctx, r.project, a.ExecutionID)
		if err != nil && !errors.Is(err, platform.ErrForbidden) && !errors.Is(err, platform.ErrConflict) {
			return false, err
		}
	}
	return state == "running" || state == "cancel_requested", nil
}
