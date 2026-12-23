package exportcheck

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/cyy081021/AEGIS/internal/agentruntime"
)

func testParallelPlan() Plan {
	noDirect := []string{}
	return Plan{
		ResultProfile:              agentruntime.ResearchStep,
		DelegationContract:         SpecialistDelegationContract,
		ParallelDelegationContract: ParallelDelegationContract,
		MaxConcurrentDelegations:   4,
		CoordinatorControls:        &noDirect,
		ManifestID:                 1,
		MaxCalls:                   30,
		MaxExecutions:              16,
		Tools: []ToolPlan{
			{Control: "read_source", Tool: MaterialReadTool, MaterialQuery: &MaterialQueryContract{Contract: materialQueryContract}},
			{Control: "wp_http", Tool: "http-probe"},
		},
		Specialists: []SpecialistPlan{
			{
				Name: "static_lead", Description: "Tier-1 static lead",
				ManifestID: 2, ManifestVersion: 1, Controls: []string{"read_source"},
				MaxCalls: 16, MaxExecutions: 10, AllowSubDelegation: true,
				SubSpecialists: []string{"static_micro"}, MaxConcurrent: 4,
			},
			{
				Name: "static_micro", Description: "Tier-2 static micro-worker",
				ManifestID: 3, ManifestVersion: 1, Controls: []string{"read_source"},
				MaxCalls: 4, MaxExecutions: 2,
			},
			{
				Name: "dynamic_lead", Description: "Tier-1 dynamic lead",
				ManifestID: 4, ManifestVersion: 1, Controls: []string{"wp_http"},
				MaxCalls: 8, MaxExecutions: 4,
			},
		},
	}
}

func TestPlanValidateSubDelegationsEnforcesDepthAndControlSubset(t *testing.T) {
	p := testParallelPlan()
	if err := p.validateSpecialists(); err != nil {
		t.Fatalf("valid parallel plan rejected: %v", err)
	}

	// Depth-2 specialist cannot allow sub-delegation (static Depth <= 2 cap).
	badDepth := testParallelPlan()
	badDepth.Specialists[1].AllowSubDelegation = true
	badDepth.Specialists[1].SubSpecialists = []string{"dynamic_lead"}
	if err := badDepth.validateSpecialists(); err == nil || refusalReason(err) != "delegation_depth_exceeded" {
		t.Fatalf("expected delegation_depth_exceeded, got %v", err)
	}

	// Micro-Worker cannot escalate controls beyond its Domain Lead.
	badCtrl := testParallelPlan()
	badCtrl.Specialists[1].Controls = []string{"read_source", "wp_http"}
	if err := badCtrl.validateSpecialists(); err == nil || refusalReason(err) != "specialist_sub_control_escalation" {
		t.Fatalf("expected specialist_sub_control_escalation, got %v", err)
	}
}

func TestBeginParallelDelegationAtomicReservationDepthSliceAndFaultIsolation(t *testing.T) {
	p := testParallelPlan()
	r := run{
		plan: p,
		checkpoint: checkpoint{
			CurrentSnapshot: 1,
			SpecialistPins: map[string]SpecialistPin{
				"static_lead":  {ManifestID: 2, ManifestVersion: 1, Capability: "cap-lead", CapabilityEpoch: 1},
				"static_micro": {ManifestID: 3, ManifestVersion: 1, Capability: "cap-micro", CapabilityEpoch: 1},
				"dynamic_lead": {ManifestID: 4, ManifestVersion: 1, Capability: "cap-dyn", CapabilityEpoch: 1},
			},
			Invocations: []Round{{ID: 1, Snapshot: 1}},
		},
	}

	// 1. Duplicate slice_key inside same batch is rejected atomically (zero slots added).
	dupArgs := map[string]json.RawMessage{
		"tasks": json.RawMessage(`[
			{"specialist":"static_lead","slice_key":"plugins/acme","explore":"Audit acme"},
			{"specialist":"dynamic_lead","slice_key":"plugins/acme","explore":"Probe acme"}
		]`),
	}
	if _, err := r.beginParallelDelegation(0, dupArgs, "fanout", 1, 10, 1, 1, "cap-coord", 1); err == nil || refusalReason(err) != "delegation_slice_already_claimed" {
		t.Fatalf("expected delegation_slice_already_claimed, got %v", err)
	}
	if len(r.Delegations) != 0 {
		t.Fatalf("rejected batch must not add partial slots: %d", len(r.Delegations))
	}

	// 2. Spawn Depth-1 Lead serially, then fan out 4 concurrent Depth-2 Micro-Workers.
	r.Delegations = append(r.Delegations, Delegation{
		Ordinal: 1, Depth: 1, Specialist: "static_lead", SliceKey: "lead-root", State: "active",
		Pin: r.SpecialistPins["static_lead"],
	})
	fanArgs := map[string]json.RawMessage{
		"tasks": json.RawMessage(`[
			{"specialist":"static_micro","slice_key":"ctrl/a.php","explore":"Audit a.php"},
			{"specialist":"static_micro","slice_key":"ctrl/b.php","explore":"Audit b.php"},
			{"specialist":"static_micro","slice_key":"ctrl/c.php","explore":"Audit c.php"},
			{"specialist":"static_micro","slice_key":"ctrl/d.php","explore":"Audit d.php"}
		]`),
	}
	batchID, err := r.beginParallelDelegation(1, fanArgs, "lead map", 2, 20, 1, 1, "cap-lead", 1)
	if err != nil || batchID != 1 {
		t.Fatalf("expected Depth-2 batch spawn to succeed: batch=%d err=%v", batchID, err)
	}
	slots := r.batchSlots(batchID)
	if len(slots) != 4 {
		t.Fatalf("expected 4 Depth-2 slots, got %d", len(slots))
	}
	resC, resE := r.activeReservedBudget(1)
	if resC > 14 || resE > 10 {
		t.Fatalf("reserved budget exceeded Lead ceiling: calls=%d execs=%d", resC, resE)
	}

	// 3. Depth-2 Micro-Worker attempting Depth-3 fan-out must fail closed.
	d3Args := map[string]json.RawMessage{
		"tasks": json.RawMessage(`[{"specialist":"static_micro","slice_key":"ctrl/e.php","explore":"Depth 3"}]`),
	}
	if _, err := r.beginParallelDelegation(slots[0].Ordinal, d3Args, "depth3", 3, 30, 1, 1, "cap-micro", 1); err == nil || refusalReason(err) != "delegation_depth_exceeded" {
		t.Fatalf("expected delegation_depth_exceeded at Depth 3, got %v", err)
	}

	// 4. Blackboard must surface all active concurrent claims.
	board := buildBlackboard(r)
	if board.WorkingSet == nil || len(board.WorkingSet.ActiveClaims) != 5 {
		t.Fatalf("expected 5 active claims (1 lead + 4 micro), got %+v", board.WorkingSet)
	}

	// 5. Partial failure isolation: slot 2 fails, slots 0/1/3 return cleanly and refund budget.
	finishSlot(slots[2], "invalid_output", "", "invocation_invalid_output", 12, nil)
	if slots[2].ReservedCalls != 0 || slots[2].ReservedExecutions != 0 {
		t.Fatal("failed slot must refund reserved budget")
	}
	if _, done := r.batchAllTerminal(batchID); done {
		t.Fatal("batch must stay active while siblings are still running")
	}
	for _, idx := range []int{0, 1, 3} {
		finishSlot(slots[idx], "returned", "audited "+slots[idx].SliceKey, "", int64(10+idx), nil)
	}
	summary, done := r.batchAllTerminal(batchID)
	if !done || summary.Returned != 3 || summary.Failed != 1 || summary.TotalSlots != 4 {
		t.Fatalf("unexpected barrier reduce summary: done=%v %+v", done, summary)
	}
	if afterC, afterE := r.activeReservedBudget(1); afterC != 0 || afterE != 0 {
		t.Fatalf("all terminal slots must release reserved budget: calls=%d execs=%d", afterC, afterE)
	}
	_ = strings.TrimSpace("")
}
