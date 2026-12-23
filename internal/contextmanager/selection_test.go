package contextmanager

import (
	"fmt"
	"testing"
)

func TestSelectContextRolePreferenceDiffersWithoutDroppingRequired(t *testing.T) {
	// T01: Same candidates, same task, switch only recipient role -> required stays
	// full for both, optional items differ by role preference with explicit reasons.
	cands := []SelectionCandidate{
		{Key: "objective", Kind: "material", Category: "objective", FullCost: 1000, MetadataCost: 100, Sequence: 1, Required: true, RequiredReason: "objective"},
		{Key: "obs:1", Kind: "observation", Category: "observation", FullCost: 100, MetadataCost: 60, Sequence: 2, Required: true, RequiredReason: "observation"},
		{Key: "static-1", Kind: "artifact", Category: "static_source", FullCost: 8000, MetadataCost: 200, Sequence: 3},
		{Key: "static-2", Kind: "artifact", Category: "static_source", FullCost: 8000, MetadataCost: 200, Sequence: 4},
		{Key: "static-3", Kind: "artifact", Category: "static_source", FullCost: 8000, MetadataCost: 200, Sequence: 5},
		{Key: "dyn-1", Kind: "execution_output", Category: "dynamic_output", FullCost: 6000, MetadataCost: 200, Sequence: 6},
		{Key: "dyn-2", Kind: "execution_output", Category: "dynamic_output", FullCost: 6000, MetadataCost: 200, Sequence: 7},
		{Key: "dyn-3", Kind: "execution_output", Category: "dynamic_output", FullCost: 6000, MetadataCost: 200, Sequence: 8},
	}
	budget := SelectionBudget{
		BudgetBasis:      BudgetBasisExactTokens,
		Available:        120000,
		FixedOverhead:    4000,
		HighWatermarkPct: 85,
		LowWatermarkPct:  65,
	}

	staticPlan := SelectContext(SelectionRequest{Role: RoleStaticWorker, Budget: budget, Candidates: cands})
	dynPlan := SelectContext(SelectionRequest{Role: RoleDynamicWorker, Budget: budget, Candidates: cands})

	// Required items preserved identically across roles.
	for _, k := range []string{"objective", "obs:1"} {
		if staticPlan.ByKey[k].Representation != RepFull || dynPlan.ByKey[k].Representation != RepFull {
			t.Fatalf("required item %s dropped on role switch", k)
		}
	}
	// Static worker keeps all 3 static sources full and folds oldest dynamic output (cap=2).
	if staticPlan.ByKey["static-1"].Representation != RepFull || staticPlan.ByKey["dyn-1"].Representation != RepMetadata {
		t.Fatalf("unexpected static worker selection: static-1=%+v dyn-1=%+v", staticPlan.ByKey["static-1"], staticPlan.ByKey["dyn-1"])
	}
	// Dynamic worker keeps all 3 dynamic outputs full and folds oldest static source (cap=2).
	if dynPlan.ByKey["dyn-1"].Representation != RepFull || dynPlan.ByKey["static-1"].Representation != RepMetadata {
		t.Fatalf("unexpected dynamic worker selection: dyn-1=%+v static-1=%+v", dynPlan.ByKey["dyn-1"], dynPlan.ByKey["static-1"])
	}
}

func TestSelectContextTaskSwitchOnDemandRetrievalAndContradictionProtection(t *testing.T) {
	// T02 + T03 + T04: Switching task A -> B -> A swaps relevant originals in/out,
	// explicit request retrieves downgraded item, and active disagreement stays protected.
	cands := []SelectionCandidate{
		{Key: "src-A", Kind: "artifact", Category: "static_source", Version: 1, Digest: "aaa", FullCost: 12000, MetadataCost: 200, Sequence: 1, LinkedTasks: []string{"task-A"}, Tags: []string{"module-a.php"}},
		{Key: "src-B", Kind: "artifact", Category: "static_source", Version: 1, Digest: "bbb", FullCost: 12000, MetadataCost: 200, Sequence: 2, LinkedTasks: []string{"task-B"}, Tags: []string{"module-b.php"}},
		{Key: "src-old", Kind: "artifact", Category: "static_source", Version: 1, Digest: "old", FullCost: 12000, MetadataCost: 200, Sequence: 3},
		{Key: "contra-1", Kind: "observation", Category: "observation", Version: 1, Digest: "ccc", FullCost: 2000, MetadataCost: 100, Sequence: 4},
	}
	budget := SelectionBudget{
		BudgetBasis:       BudgetBasisProfileBytesFallback,
		Available:         30000,
		FixedOverhead:     5000,
		HighWatermarkPct:  85,
		LowWatermarkPct:   65,
		MaxFullByCategory: map[string]int{"static_source": 1},
	}

	planA := SelectContext(SelectionRequest{
		Role:       RoleCoordinator,
		Focus:      TaskFocus{TaskID: "task-A", ActiveDisagreementIDs: []string{"contra-1"}},
		Budget:     budget,
		Candidates: cands,
	})
	if planA.ByKey["src-A"].Representation != RepFull || planA.ByKey["contra-1"].Representation != RepFull {
		t.Fatalf("task A or active disagreement not retained: %+v", planA.ByKey)
	}
	if planA.ByKey["src-B"].Representation != RepMetadata {
		t.Fatalf("expected unrelated src-B to downgrade to metadata during task A: %+v", planA.ByKey["src-B"])
	}

	// Switch to task B: src-B enters, src-A downgrades.
	planB := SelectContext(SelectionRequest{
		Role:       RoleCoordinator,
		Focus:      TaskFocus{TaskID: "task-B", ActiveDisagreementIDs: []string{"contra-1"}},
		Budget:     budget,
		Candidates: cands,
	})
	if planB.ByKey["src-B"].Representation != RepFull || planB.ByKey["src-A"].Representation != RepMetadata {
		t.Fatalf("task switch to B did not swap working set: A=%+v B=%+v", planB.ByKey["src-A"], planB.ByKey["src-B"])
	}

	// Explicit on-demand retrieval brings src-A back to full while staying in task B (if budget fits).
	budgetWider := budget
	budgetWider.Available = 50000
	planRetrieve := SelectContext(SelectionRequest{
		Role:       RoleCoordinator,
		Focus:      TaskFocus{TaskID: "task-B", ExplicitRequestKeys: []string{"src-A"}, ActiveDisagreementIDs: []string{"contra-1"}},
		Budget:     budgetWider,
		Candidates: cands,
	})
	if planRetrieve.ByKey["src-A"].Representation != RepFull || planRetrieve.ByKey["src-A"].Reason != "required:explicit_request" {
		t.Fatalf("explicit on-demand retrieval failed: %+v", planRetrieve.ByKey["src-A"])
	}
}

func TestSelectContextRequiredExceedsBudgetFailsClosedWithoutSilentDrop(t *testing.T) {
	// T06: Required set exceeding budget must report RequiredExceedsBudget and never drop required items.
	cands := []SelectionCandidate{
		{Key: "req-1", Kind: "artifact", Category: "objective", FullCost: 15000, MetadataCost: 100, Required: true, RequiredReason: "objective"},
		{Key: "req-2", Kind: "artifact", Category: "static_source", FullCost: 15000, MetadataCost: 100, Required: true, RequiredReason: "raised_by"},
	}
	plan := SelectContext(SelectionRequest{
		Role:       RoleCoordinator,
		Budget:     SelectionBudget{BudgetBasis: BudgetBasisExactTokens, Available: 20000, FixedOverhead: 2000},
		Candidates: cands,
	})
	if !plan.RequiredExceedsBudget || len(plan.MissingRequired) != 2 {
		t.Fatalf("expected RequiredExceedsBudget with missing list, got: %+v", plan)
	}
	if plan.ByKey["req-1"].Representation != RepFull || plan.ByKey["req-2"].Representation != RepFull {
		t.Fatalf("required items were silently downgraded: %+v", plan.ByKey)
	}
}

func TestSelectContextLongHorizon60And120SegmentsStayFlatAndBounded(t *testing.T) {
	// Phase 2B 8.2 growth test: compare baseline (unbounded) vs Phase 2B selection
	// across 60 and 120 unique segments with a fixed active working set.
	const budgetBytes = 200000 // ~200 KB profile_bytes_fallback cap
	const fixedOverhead = 25000

	measure := func(segments int) (baselineTotal int, p2bPlan SelectionPlan) {
		cands := make([]SelectionCandidate, 0, segments+2)
		cands = append(cands,
			SelectionCandidate{Key: "objective", Kind: "material", Category: "objective", FullCost: 2000, MetadataCost: 120, Sequence: 0, Required: true, RequiredReason: "objective"},
			SelectionCandidate{Key: "active-raised", Kind: "artifact", Category: "static_source", FullCost: 6000, MetadataCost: 180, Sequence: 1, Required: true, RequiredReason: "raised_by", LinkedTasks: []string{"q-active"}},
		)
		baselineTotal = fixedOverhead + 2000 + 6000
		for i := 1; i <= segments; i++ {
			cat := "static_source"
			if i%3 == 0 {
				cat = "dynamic_output"
			}
			full := 8000
			baselineTotal += full
			cands = append(cands, SelectionCandidate{
				Key:          fmt.Sprintf("seg-%03d", i),
				Kind:         "artifact",
				Category:     cat,
				FullCost:     full,
				SummaryCost:  900,
				MetadataCost: 180,
				Sequence:     i + 1,
				AllowOmit:    i < segments-10, // older archived segments can leave directory once cap hit
			})
		}
		p2bPlan = SelectContext(SelectionRequest{
			Role:  RoleCoordinator,
			Focus: TaskFocus{TaskID: "q-active"},
			Budget: SelectionBudget{
				BudgetBasis:      BudgetBasisProfileBytesFallback,
				Available:        budgetBytes,
				FixedOverhead:    fixedOverhead,
				HighWatermarkPct: 85,
				LowWatermarkPct:  65,
				MaxDirectoryCost: 12000,
			},
			Candidates: cands,
		})
		return baselineTotal, p2bPlan
	}

	base60, plan60 := measure(60)
	base120, plan120 := measure(120)

	if plan60.RequiredExceedsBudget || plan60.TotalCost > budgetBytes {
		t.Fatalf("60-segment plan exceeded budget: total=%d budget=%d", plan60.TotalCost, budgetBytes)
	}
	if plan120.RequiredExceedsBudget || plan120.TotalCost > budgetBytes {
		t.Fatalf("120-segment plan exceeded budget: total=%d budget=%d", plan120.TotalCost, budgetBytes)
	}
	// Baseline grows linearly (~513 KB -> ~993 KB); Phase 2B stays flat across 60 -> 120 segments!
	if base120 <= base60 {
		t.Fatalf("expected baseline to grow: 60=%d 120=%d", base60, base120)
	}
	delta := plan120.TotalCost - plan60.TotalCost
	if delta < 0 {
		delta = -delta
	}
	if delta > 2000 {
		t.Fatalf("Phase 2B total cost kept climbing from 60 to 120 segments: 60=%d 120=%d (delta=%d)", plan60.TotalCost, plan120.TotalCost, delta)
	}
	if plan120.ByKey["objective"].Representation != RepFull || plan120.ByKey["active-raised"].Representation != RepFull {
		t.Fatalf("required items lost at 120 segments")
	}
	if plan120.DirectoryCost > 12000 {
		t.Fatalf("T10 directory budget cap violated at 120 segments: %d > 12000", plan120.DirectoryCost)
	}
}

func TestSelectContextNeverInflatesCostOnDowngrade(t *testing.T) {
	cands := []SelectionCandidate{
		// Tiny 120-byte output where metadata envelope (340B) is LARGER than full content!
		{Key: "tiny-out-1", Kind: "execution_output", Category: "dynamic_output", FullCost: 120, MetadataCost: 340, Sequence: 1},
		{Key: "empty-out-2", Kind: "execution_output", Category: "dynamic_output", FullCost: 0, MetadataCost: 340, Sequence: 2},
		// Larger 4000-byte output where metadata (340B) genuinely saves space.
		{Key: "large-out-3", Kind: "execution_output", Category: "dynamic_output", FullCost: 4000, MetadataCost: 340, Sequence: 3},
		{Key: "large-out-4", Kind: "execution_output", Category: "dynamic_output", FullCost: 4000, MetadataCost: 340, Sequence: 4},
		{Key: "large-out-5", Kind: "execution_output", Category: "dynamic_output", FullCost: 4000, MetadataCost: 340, Sequence: 5},
		{Key: "large-out-6", Kind: "execution_output", Category: "dynamic_output", FullCost: 4000, MetadataCost: 340, Sequence: 6},
	}
	plan := SelectContext(SelectionRequest{
		Role: RoleCoordinator,
		Budget: SelectionBudget{
			BudgetBasis:      BudgetBasisProfileBytesFallback,
			Available:        9000,
			FixedOverhead:    1000,
			HighWatermarkPct: 85,
			LowWatermarkPct:  65,
		},
		Candidates: cands,
	})
	if plan.ByKey["tiny-out-1"].Representation != RepFull || plan.ByKey["tiny-out-1"].Cost != 120 {
		t.Fatalf("P0-5 regression: tiny 120B output inflated to metadata: %+v", plan.ByKey["tiny-out-1"])
	}
	if plan.ByKey["empty-out-2"].Representation != RepFull || plan.ByKey["empty-out-2"].Cost != 0 {
		t.Fatalf("P0-5 regression: 0B empty output inflated to metadata: %+v", plan.ByKey["empty-out-2"])
	}
	if plan.ByKey["large-out-3"].Representation != RepMetadata || plan.ByKey["large-out-3"].Cost != 340 {
		t.Fatalf("expected large aged output to fold to metadata cleanly: %+v", plan.ByKey["large-out-3"])
	}
}
