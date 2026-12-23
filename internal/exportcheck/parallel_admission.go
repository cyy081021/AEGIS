package exportcheck

import (
	"bytes"
	"encoding/json"
	"io"
	"strings"
	"unicode/utf8"

	"github.com/cyy081021/AEGIS/internal/platform"
)

func decodeParallelDelegationArgs(arguments map[string]json.RawMessage) (ParallelDelegationArgs, error) {
	if len(arguments) != 1 {
		return ParallelDelegationArgs{}, platform.Reason(platform.ErrInvalid, "parallel_delegation_arguments_invalid")
	}
	raw, err := json.Marshal(arguments)
	if err != nil || len(raw) > 16384 {
		return ParallelDelegationArgs{}, platform.Reason(platform.ErrInvalid, "parallel_delegation_arguments_invalid")
	}
	var out ParallelDelegationArgs
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if d.Decode(&out) != nil || d.Decode(new(any)) != io.EOF || len(out.Tasks) == 0 {
		return ParallelDelegationArgs{}, platform.Reason(platform.ErrInvalid, "parallel_delegation_arguments_invalid")
	}
	return out, nil
}

// beginParallelDelegation atomically validates depth, specialist eligibility,
// anti-collision slice keys, and parent/run budget reservations before spawning
// any concurrent worker slots. On any error zero slots are added.
func (r *run) beginParallelDelegation(parentOrdinal int, arguments map[string]json.RawMessage, purpose string, sourceInvocationID int64, parentConvID, parentRev int64, parentSnap int64, parentCap string, parentCapEpoch int64) (int, error) {
	if !r.plan.parallelDelegationEnabled() {
		return 0, platform.Reason(platform.ErrInvalid, "parallel_delegation_not_enabled")
	}
	depth := r.parentDepth(parentOrdinal) + 1
	if depth > MaxDelegationDepth {
		return 0, platform.Reason(platform.ErrInvalid, "delegation_depth_exceeded")
	}
	args, err := decodeParallelDelegationArgs(arguments)
	if err != nil {
		return 0, err
	}
	maxConc := r.maxConcurrentForParent(parentOrdinal)
	if len(args.Tasks) > maxConc {
		return 0, platform.Reason(platform.ErrInvalid, "parallel_delegation_concurrency_exceeded")
	}

	// Compute remaining unreserved call and execution headroom atomically.
	// Reserve 1 call for the parent's Reduce turn after the batch completes.
	resCalls, resExecs := r.activeReservedBudget(parentOrdinal)
	availCalls := r.plan.MaxCalls - len(r.Invocations) - resCalls - 1
	availExecs := r.plan.MaxExecutions - len(r.Actions) - resExecs
	if parentOrdinal > 0 {
		parent := r.delegationByOrdinal(parentOrdinal)
		if parent == nil {
			return 0, platform.Reason(platform.ErrConflict, "delegation_parent_missing")
		}
		sp, ok := r.plan.specialist(parent.Specialist)
		if !ok || !sp.AllowSubDelegation {
			return 0, platform.Reason(platform.ErrInvalid, "delegation_sub_delegation_not_permitted")
		}
		childC, childE := r.childSpentAndReserved(parentOrdinal)
		leadCapC, leadCapE := sp.MaxCalls, sp.MaxExecutions
		if parent.ReservedCalls > 0 && parent.ReservedCalls < leadCapC {
			leadCapC = parent.ReservedCalls
		}
		if parent.ReservedExecutions > 0 && parent.ReservedExecutions < leadCapE {
			leadCapE = parent.ReservedExecutions
		}
		leadRemC := leadCapC - r.assignedCalls(parentOrdinal) - childC - 1
		leadRemE := leadCapE - r.assignedExecutions(parentOrdinal) - childE
		availCalls = min(availCalls, leadRemC)
		availExecs = min(availExecs, leadRemE)
	}
	if availCalls < len(args.Tasks) || availExecs < 0 {
		return 0, platform.Reason(platform.ErrInvalid, "delegation_budget_exceeded")
	}

	activeSlices := r.activeSliceKeys()
	batchSlices := map[string]bool{}
	planned := make([]Delegation, 0, len(args.Tasks))
	totalCalls, totalExecs := 0, 0
	nTasks := len(args.Tasks)

	for idx, task := range args.Tasks {
		spName := strings.TrimSpace(task.Specialist)
		if !r.canParentSpawnSpecialist(parentOrdinal, spName) {
			return 0, platform.Reason(platform.ErrInvalid, "delegation_sub_specialist_not_permitted")
		}
		sp, ok := r.plan.specialist(spName)
		if !ok {
			return 0, platform.Reason(platform.ErrInvalid, "specialist_not_registered")
		}
		key := strings.TrimSpace(task.QuestionKey)
		scope := strings.TrimSpace(task.Explore)
		if key == "" && scope == "" {
			return 0, platform.Reason(platform.ErrInvalid, "delegation_question_required")
		}
		if scope != "" && utf8.RuneCountInString(scope) > exploreScopeLimit {
			return 0, platform.Reason(platform.ErrInvalid, "delegation_explore_scope_invalid")
		}
		if key != "" {
			if r.ledger == nil {
				return 0, platform.Reason(platform.ErrInvalid, "delegation_question_required")
			}
			q, ok := r.ledger.Get(key)
			if !ok || !questionAllowedForSpecialist(q, spName) {
				return 0, platform.Reason(platform.ErrInvalid, "delegation_question_not_open")
			}
		}
		sliceKey := normalizeSliceKey(task)
		if sliceKey == "" || activeSlices[sliceKey] || batchSlices[sliceKey] {
			return 0, platform.Reason(platform.ErrConflict, "delegation_slice_already_claimed")
		}
		batchSlices[sliceKey] = true

		pin, ok := r.SpecialistPins[spName]
		if !ok || pin.ManifestID != sp.ManifestID || pin.ManifestVersion != sp.ManifestVersion || pin.CapabilityEpoch <= 0 {
			return 0, platform.Reason(platform.ErrConflict, "specialist_pin_missing")
		}

		reqCalls := sp.MaxCalls
		if task.MaxCalls > 0 && task.MaxCalls < reqCalls {
			reqCalls = task.MaxCalls
		}
		if fair := max(1, availCalls/nTasks); reqCalls > fair {
			reqCalls = fair
		}
		reqExecs := sp.MaxExecutions
		if task.MaxExecutions > 0 && task.MaxExecutions < reqExecs {
			reqExecs = task.MaxExecutions
		}
		if len(sp.Controls) == 0 {
			reqExecs = 0
		} else if fairE := availExecs / nTasks; reqExecs > fairE {
			reqExecs = fairE
		}
		if reqCalls < 1 || reqExecs < 0 {
			return 0, platform.Reason(platform.ErrInvalid, "delegation_budget_exceeded")
		}
		totalCalls += reqCalls
		totalExecs += reqExecs
		planned = append(planned, Delegation{
			Ordinal:               len(r.Delegations) + idx + 1,
			ParentOrdinal:         parentOrdinal,
			Depth:                 depth,
			SliceKey:              sliceKey,
			Specialist:            spName,
			QuestionKey:           key,
			Scope:                 scope,
			Purpose:               purpose,
			SourceInvocationID:    sourceInvocationID,
			AssignedAtRevision:    r.revision,
			InputSnapshotID:       parentSnap,
			SlotSnapshotID:        parentSnap,
			Pin:                   pin,
			State:                 "active",
			SlotState:             SlotPendingModel,
			ReservedCalls:         reqCalls,
			ReservedExecutions:    reqExecs,
			ParentConversationID:  parentConvID,
			ParentRevision:        parentRev,
			ParentCapability:      parentCap,
			ParentCapabilityEpoch: parentCapEpoch,
		})
	}
	if totalCalls > availCalls || totalExecs > availExecs {
		return 0, platform.Reason(platform.ErrInvalid, "delegation_budget_exceeded")
	}

	r.NextBatchID++
	batchID := r.NextBatchID
	for i := range planned {
		planned[i].BatchID = batchID
	}
	r.Delegations = append(r.Delegations, planned...)
	r.ActiveBatchStack = append(r.ActiveBatchStack, batchID)
	if parent := r.delegationByOrdinal(parentOrdinal); parent != nil {
		parent.SlotState = SlotWaitingChildren
	}
	return batchID, nil
}

func finishSlot(d *Delegation, state, summary, errReason string, invocationID int64, citations []int) {
	if d == nil {
		return
	}
	d.State = state
	d.SlotState = SlotDone
	d.Summary = summary
	d.ErrorReason = errReason
	if invocationID > 0 {
		d.ResultInvocationID = invocationID
	}
	d.ResultSnapshotID = d.SlotSnapshotID
	d.Citations = append([]int(nil), citations...)
	// Refund unused reserved budget immediately so siblings/parent can use it.
	d.ReservedCalls = 0
	d.ReservedExecutions = 0
}

func (r *run) batchAllTerminal(batchID int) (ParallelBatchSummary, bool) {
	slots := r.batchSlots(batchID)
	sum := ParallelBatchSummary{BatchID: batchID, TotalSlots: len(slots)}
	if len(slots) == 0 {
		return sum, true
	}
	sum.ParentOrdinal = slots[0].ParentOrdinal
	sum.Depth = slots[0].Depth
	allDone := true
	for _, d := range slots {
		if d.State == "active" {
			allDone = false
			continue
		}
		switch d.State {
		case "returned":
			sum.Returned++
		case "budget_exhausted":
			sum.BudgetExhausted++
		default:
			sum.Failed++
		}
	}
	return sum, allDone
}
