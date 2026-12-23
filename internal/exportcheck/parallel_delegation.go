package exportcheck

import (
	"slices"
	"strings"

	"github.com/cyy081021/AEGIS/internal/platform"
)

// Phase 3A/3B: bounded concurrent delegation pool and two-tier Map-Reduce
// (Coordinator -> Domain Lead -> Micro-Workers). Hard depth ceiling is
// MaxDelegationDepth (2); sibling slots execute in isolated Core-B
// conversations and Execution runs under atomic parent budget reservations.

const (
	// Slot lifecycle states tracked on Delegation.SlotState while a parallel
	// batch is active under run.state == "awaiting_model".
	SlotPendingModel      = "pending_model"
	SlotAwaitingModel     = "awaiting_model"
	SlotPendingWork       = "pending_work"
	SlotAwaitingWork      = "awaiting_work"
	SlotAwaitingWorkflow  = "awaiting_workflow"
	SlotAwaitingExecution = "awaiting_execution"
	SlotWaitingChildren   = "waiting_children"
	SlotDone              = "done"
)

// ParallelDelegationArgs is the validated argument envelope for the
// delegate_parallel control.
type ParallelDelegationArgs struct {
	Tasks []ParallelDelegationTask `json:"tasks"`
}

// ParallelDelegationTask describes one concurrent slice inside a
// delegate_parallel fan-out request.
type ParallelDelegationTask struct {
	Specialist    string `json:"specialist"`
	QuestionKey   string `json:"question_key,omitempty"`
	Explore       string `json:"explore,omitempty"`
	SliceKey      string `json:"slice_key,omitempty"`
	MaxCalls      int    `json:"max_calls,omitempty"`
	MaxExecutions int    `json:"max_executions,omitempty"`
}

// ParallelBudgetReservation records the atomically reserved model-call and
// tool-execution ceiling held by one concurrent slot. Unused capacity is
// released when the slot reaches a terminal state.
type ParallelBudgetReservation struct {
	Calls      int `json:"calls"`
	Executions int `json:"executions"`
}

// ParallelBatchSummary captures the deterministic barrier-reduce outcome of a
// finished parallel delegation batch before control returns to its parent.
type ParallelBatchSummary struct {
	BatchID         int `json:"batch_id"`
	ParentOrdinal   int `json:"parent_ordinal"`
	Depth           int `json:"depth"`
	TotalSlots      int `json:"total_slots"`
	Returned        int `json:"returned"`
	Failed          int `json:"failed"`
	BudgetExhausted int `json:"budget_exhausted"`
}

func (p Plan) parallelDelegationEnabled() bool {
	return p.DelegationContract == SpecialistDelegationContract &&
		p.ParallelDelegationContract == ParallelDelegationContract
}

func (p Plan) effectiveMaxConcurrent() int {
	if !p.parallelDelegationEnabled() {
		return 1
	}
	if p.MaxConcurrentDelegations > 0 && p.MaxConcurrentDelegations <= MaxConcurrentDelegations {
		return p.MaxConcurrentDelegations
	}
	return DefaultMaxConcurrent
}

func (p Plan) validateSubDelegations() error {
	byName := make(map[string]SpecialistPlan, len(p.Specialists))
	for _, sp := range p.Specialists {
		byName[sp.Name] = sp
	}
	for _, sp := range p.Specialists {
		if sp.MaxConcurrent < 0 || sp.MaxConcurrent > MaxConcurrentDelegations {
			return platform.Reason(platform.ErrInvalid, "specialist_concurrency_invalid")
		}
		if !sp.AllowSubDelegation {
			if len(sp.SubSpecialists) > 0 || sp.MaxConcurrent > 0 {
				return platform.Reason(platform.ErrInvalid, "specialist_sub_delegation_disabled")
			}
			continue
		}
		if !p.parallelDelegationEnabled() || len(sp.SubSpecialists) == 0 {
			return platform.Reason(platform.ErrInvalid, "specialist_sub_delegation_invalid")
		}
		parentControls := make(map[string]bool, len(sp.Controls))
		for _, c := range sp.Controls {
			parentControls[c] = true
		}
		seen := make(map[string]bool, len(sp.SubSpecialists))
		for _, subName := range sp.SubSpecialists {
			if subName == sp.Name || seen[subName] {
				return platform.Reason(platform.ErrInvalid, "specialist_sub_delegation_invalid")
			}
			sub, ok := byName[subName]
			if !ok {
				return platform.Reason(platform.ErrInvalid, "specialist_sub_delegation_missing")
			}
			// Enforce hard Depth <= 2 statically: a Depth-2 Micro-Worker cannot sub-delegate.
			if sub.AllowSubDelegation {
				return platform.Reason(platform.ErrInvalid, "delegation_depth_exceeded")
			}
			// Micro-Worker controls must be a subset of its Domain Lead's controls.
			for _, ctrl := range sub.Controls {
				if !parentControls[ctrl] {
					return platform.Reason(platform.ErrInvalid, "specialist_sub_control_escalation")
				}
			}
			seen[subName] = true
		}
	}
	return nil
}

func (r *run) hasActiveParallelBatch() bool {
	return len(r.ActiveBatchStack) > 0
}

func (r *run) activeBatchID() int {
	if len(r.ActiveBatchStack) == 0 {
		return 0
	}
	return r.ActiveBatchStack[len(r.ActiveBatchStack)-1]
}

func (r *run) delegationByOrdinal(ordinal int) *Delegation {
	for i := range r.Delegations {
		if r.Delegations[i].Ordinal == ordinal {
			return &r.Delegations[i]
		}
	}
	return nil
}

func (r *run) batchSlots(batchID int) []*Delegation {
	if batchID <= 0 {
		return nil
	}
	var out []*Delegation
	for i := range r.Delegations {
		if r.Delegations[i].BatchID == batchID {
			out = append(out, &r.Delegations[i])
		}
	}
	return out
}

func (r *run) activeDelegations() []*Delegation {
	var out []*Delegation
	for i := range r.Delegations {
		if r.Delegations[i].State == "active" {
			out = append(out, &r.Delegations[i])
		}
	}
	return out
}

func (r *run) parentDepth(parentOrdinal int) int {
	if parentOrdinal <= 0 {
		return 0
	}
	if parent := r.delegationByOrdinal(parentOrdinal); parent != nil {
		if parent.Depth > 0 {
			return parent.Depth
		}
		return 1
	}
	return 1
}

func (r *run) maxConcurrentForParent(parentOrdinal int) int {
	limit := r.plan.effectiveMaxConcurrent()
	if parentOrdinal <= 0 {
		return limit
	}
	if parent := r.delegationByOrdinal(parentOrdinal); parent != nil {
		if sp, ok := r.plan.specialist(parent.Specialist); ok && sp.MaxConcurrent > 0 && sp.MaxConcurrent < limit {
			return sp.MaxConcurrent
		}
	}
	return limit
}

func normalizeSliceKey(task ParallelDelegationTask) string {
	raw := strings.TrimSpace(task.SliceKey)
	if raw == "" {
		raw = strings.TrimSpace(task.QuestionKey)
	}
	if raw == "" {
		raw = strings.TrimSpace(task.Explore)
		if len(raw) > 96 {
			raw = raw[:96]
		}
	}
	return strings.ToLower(strings.Join(strings.Fields(raw), " "))
}

func (r *run) activeSliceKeys() map[string]bool {
	out := map[string]bool{}
	for i := range r.Delegations {
		d := &r.Delegations[i]
		if d.State == "active" && d.SliceKey != "" {
			out[d.SliceKey] = true
		}
	}
	return out
}

func (r *run) activeReservedBudget(excludeOrdinal int) (calls, executions int) {
	for i := range r.Delegations {
		d := &r.Delegations[i]
		if d.State != "active" || d.Ordinal == excludeOrdinal {
			continue
		}
		calls += d.ReservedCalls
		executions += d.ReservedExecutions
	}
	return calls, executions
}

func (r *run) childSpentAndReserved(parentOrdinal int) (calls, executions int) {
	for i := range r.Delegations {
		d := &r.Delegations[i]
		if d.ParentOrdinal != parentOrdinal {
			continue
		}
		spentC := r.assignedCalls(d.Ordinal)
		spentE := r.assignedExecutions(d.Ordinal)
		if d.State == "active" {
			calls += max(spentC, d.ReservedCalls)
			executions += max(spentE, d.ReservedExecutions)
		} else {
			calls += spentC
			executions += spentE
		}
	}
	return calls, executions
}

func (r *run) canParentSpawnSpecialist(parentOrdinal int, specialistName string) bool {
	if parentOrdinal <= 0 {
		_, ok := r.plan.specialist(specialistName)
		return ok
	}
	parent := r.delegationByOrdinal(parentOrdinal)
	if parent == nil {
		return false
	}
	sp, ok := r.plan.specialist(parent.Specialist)
	return ok && sp.AllowSubDelegation && slices.Contains(sp.SubSpecialists, specialistName)
}
