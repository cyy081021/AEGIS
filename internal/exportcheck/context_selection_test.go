package exportcheck

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/cyy081021/AEGIS/internal/contextmanager"
	"github.com/cyy081021/AEGIS/internal/question"
	"github.com/cyy081021/AEGIS/internal/research"
	"github.com/cyy081021/AEGIS/internal/workflow"
)

func TestSelectAudienceFoldingTailorsByRoleProtectsRaisedByAndSealsHTTPTargets(t *testing.T) {
	// Build a run with 6 observed material-query reads (a1..a6) + 4 observed http-experiment probes (a7..a10).
	// Action a1's target artifact (ID=101) is pinned as a question's raised_by artifact.
	// Action a3 reads "wp-content/plugins/acme/acme.php" (matches active task focus).
	var actions []Action
	for i := 1; i <= 6; i++ {
		qJSON := `{"op":"read","path":"wp-includes/file-` + string(rune('0'+i)) + `.php"}`
		if i == 3 {
			qJSON = `{"op":"read","path":"wp-content/plugins/acme/acme.php"}`
		}
		actions = append(actions, Action{
			Ordinal:    i,
			Control:    "read_source",
			Capability: MaterialReadTool,
			Inputs: []workflow.ArtifactBinding{
				{Kind: "artifact", Role: "target", ID: int64(100 + i), Version: 1, SHA256: strings.Repeat("a", 64)},
			},
			MaterialQuery: &MaterialQueryProvenance{Query: json.RawMessage(qJSON)},
			Observation:   &research.ExecutionObservation{ObservationID: int64(i), ArtifactID: int64(200 + i), ArtifactVersion: 1, ByteLength: 200, SHA256: strings.Repeat("b", 64)},
		})
	}
	for i := 7; i <= 10; i++ {
		actions = append(actions, Action{
			Ordinal:    i,
			Control:    "wp_matrix",
			Capability: "authz-matrix",
			Inputs: []workflow.ArtifactBinding{
				{Kind: "artifact", Role: "target", ID: int64(100 + i), Version: 1, SHA256: strings.Repeat("c", 64)},
			},
			HTTPExperiment: &HTTPExperimentProvenance{Contract: HTTPExperimentContractName, Request: json.RawMessage(`{"method":"GET","path":"/wp-json/acme/v1/notes/1"}`)},
			Observation:    &research.ExecutionObservation{ObservationID: int64(i), ArtifactID: int64(200 + i), ArtifactVersion: 1, ByteLength: 3000, SHA256: strings.Repeat("d", 64)},
		})
	}

	ledger, err := question.Restore([]question.Question{{
		Key:       "q-acme-1",
		Statement: "Check wp-content/plugins/acme/acme.php route permission guard.",
		State:     question.Open,
		RaisedRef: &question.EvidenceRef{
			Kind: "artifact", ID: 101, Version: 1,
			ProjectID: 1, RunID: 1, SnapshotID: 1, InvocationID: 1,
			SHA256: strings.Repeat("a", 64), ExcerptSHA256: strings.Repeat("a", 64),
			Offset: 0, Length: 64,
		},
		Checks: []question.Check{{Kind: question.CheckMechanism}, {Kind: question.CheckReproduce}},
	}}, nil)
	if err != nil {
		t.Fatal(err)
	}

	noDirectControls := []string{}
	basePlan := Plan{
		DelegationContract:  SpecialistDelegationContract,
		CoordinatorControls: &noDirectControls,
		Tools: []ToolPlan{
			{Control: "read_source", Tool: MaterialReadTool, MaterialQuery: &MaterialQueryContract{Contract: materialQueryContract}},
			{Control: "wp_matrix", Tool: "authz-matrix", HTTPExperiment: &HTTPExperimentContract{Contract: HTTPExperimentContractName}},
		},
		Specialists: []SpecialistPlan{
			{Name: "source_static", Controls: []string{"read_source"}},
			{Name: "dynamic_http", Controls: []string{"wp_matrix"}},
		},
	}

	// 1. Coordinator role: protects a1 (raised_by) and a3 (matches task focus acme.php) and most recent 2 static batches (a5, a6),
	// folds unrelated old static batches (a2, a4), ALWAYS folds http-experiment targets (a7..a10), and folds oldest probe stdout a7 (cap=3).
	coordRun := run{plan: basePlan, checkpoint: checkpoint{Actions: actions}, ledger: ledger}
	fIn, fOut, plan, err := (&Service{}).selectAudienceFolding(context.Background(), nil, coordRun)
	if err != nil {
		t.Fatal(err)
	}
	if plan.Role != contextmanager.RoleCoordinator {
		t.Fatalf("expected RoleCoordinator, got %s", plan.Role)
	}
	if fIn[0] {
		t.Fatal("raised_by artifact a1 was folded under Coordinator")
	}
	if fIn[2] {
		t.Fatal("task-focus artifact a3 (acme.php) was folded under Coordinator")
	}
	if !fIn[1] || !fIn[3] {
		t.Fatalf("expected unrelated older static batches a2/a4 to fold under Coordinator: fIn=%v", fIn)
	}
	for i := 6; i < 10; i++ {
		if !fIn[i] {
			t.Fatalf("http-experiment sealed target a%d was not folded unconditionally", i+1)
		}
	}

	// 2. Dynamic worker role: keeps all 4 dynamic probe stdouts (cap=8) full, keeps focus-linked a3 full,
	// folds unrelated older static batches (a2, a4).
	dynRun := run{
		plan: basePlan,
		checkpoint: checkpoint{
			Actions: actions,
			Delegations: []Delegation{
				{Ordinal: 1, Specialist: "dynamic_http", QuestionKey: "q-acme-1", Scope: "Probe /wp-json/acme/v1/notes/1 from wp-content/plugins/acme/acme.php", State: "active"},
			},
		},
		ledger: ledger,
	}
	fInDyn, fOutDyn, dynPlan, err := (&Service{}).selectAudienceFolding(context.Background(), nil, dynRun)
	if err != nil {
		t.Fatal(err)
	}
	if dynPlan.Role != contextmanager.RoleDynamicWorker {
		t.Fatalf("expected RoleDynamicWorker, got %s", dynPlan.Role)
	}
	if fInDyn[2] {
		t.Fatal("task-focus acme.php batch was folded under dynamic_http")
	}
	if !fInDyn[1] || !fInDyn[3] {
		t.Fatalf("expected unrelated static batches a2/a4 to fold under dynamic_http: %v", fInDyn)
	}
	for i := 6; i < 10; i++ {
		if fOutDyn[i] {
			t.Fatalf("dynamic_http's recent probe stdout a%d was prematurely folded: %v", i+1, fOutDyn)
		}
	}
	_ = fOut
}

func TestComputeCalibratedSelectionBudgetAdaptsToConfigAndUsage(t *testing.T) {
	// 1. Small 64 KiB worker manifest config tightens Available below default 220 KiB.
	small := computeCalibratedSelectionBudget(budgetCalibrationInput{
		ConfigBudgetBytes:       65536,
		DeploymentMaxInputBytes: 262144,
		InvocationCount:         3,
	})
	if small.Available >= 65536 || small.Available <= 50000 {
		t.Fatalf("expected 90%% safety-margined 64KiB budget, got %+v", small)
	}

	// 2. Provider usage calibration shrinks byte ceiling when context_window is tighter than byte cap.
	tightWindow := computeCalibratedSelectionBudget(budgetCalibrationInput{
		ConfigBudgetBytes:        393216,
		DeploymentMaxInputBytes:  393216,
		ContextWindowTokens:      32768,
		MaxGenerationTokens:      4096,
		LastWireBytes:            120000,
		LastInputTokens:          40000, // observed 3.0 bytes/token -> (32768-4096)*3 = 86016 B * 90% = 77414 B
		LastDeliveredSourceBytes: 30000,
		InvocationCount:          10,
	})
	if tightWindow.Available >= 100000 || tightWindow.Available < 70000 {
		t.Fatalf("expected usage-calibrated budget ~77KB, got %+v", tightWindow)
	}
	// Observed non-source overhead (120000 - 30000 = 90000) gets clamped to 85% of Available.
	wantCap := (tightWindow.Available * 85) / 100
	if tightWindow.FixedOverhead != wantCap {
		t.Fatalf("expected overhead clamped to 85%% of Available (%d), got %d", wantCap, tightWindow.FixedOverhead)
	}
}

func TestSelectEpochFoldingFreezesBelowHighWatermarkAndFiresOnCrossing(t *testing.T) {
	basePlan := Plan{
		DelegationContract: SpecialistDelegationContract,
		Purpose:            "Audit plugin endpoints",
		Tools: []ToolPlan{
			{Control: "read_source", Tool: "material-read", MaterialQuery: &MaterialQueryContract{Contract: materialQueryContract}},
			{Control: "wp_probe", Tool: "http-probe", HTTPExperiment: &HTTPExperimentContract{Contract: "http-experiment@1"}},
		},
	}
	mkActions := func(n int, stdoutBytes int64) []Action {
		out := make([]Action, 0, n)
		for i := 1; i <= n; i++ {
			out = append(out, Action{
				Ordinal:    i,
				Control:    "wp_probe",
				Capability: "http-probe",
				HTTPExperiment: &HTTPExperimentProvenance{
					Contract: "http-experiment@1",
				},
				Observation: &research.ExecutionObservation{
					ObservationID: int64(i),
					ArtifactID:    int64(200 + i),
					ByteLength:    stdoutBytes,
				},
			})
		}
		return out
	}

	rLow := run{
		plan: basePlan,
		checkpoint: checkpoint{
			ConversationID: 10,
			Actions:        mkActions(6, 4000),
		},
	}
	fi, fo, err := (&Service{}).selectEpochFolding(context.Background(), nil, &rLow)
	if err != nil {
		t.Fatal(err)
	}
	if rLow.CompactionEpoch != 0 {
		t.Fatalf("unexpected compaction below high watermark: epoch=%d", rLow.CompactionEpoch)
	}
	for i := 0; i < 6; i++ {
		if !fi[i] {
			t.Fatalf("security invariant violated: http-experiment target %d not sealed", i)
		}
		if fo[i] {
			t.Fatalf("below high watermark, stdout %d should stay unfolded to preserve KV prefix", i)
		}
	}

	rHigh := run{
		plan: basePlan,
		checkpoint: checkpoint{
			ConversationID: 10,
			Actions:        mkActions(40, 4000),
		},
	}
	_, foHigh, err := (&Service{}).selectEpochFolding(context.Background(), nil, &rHigh)
	if err != nil {
		t.Fatal(err)
	}
	if rHigh.CompactionEpoch != 1 {
		t.Fatalf("expected high-watermark crossing to advance compaction_epoch to 1, got %d", rHigh.CompactionEpoch)
	}
	if !foHigh[0] || foHigh[39] {
		t.Fatalf("expected oldest stdout folded and newest kept full after epoch compaction: oldest=%v newest=%v", foHigh[0], foHigh[39])
	}
	// Calling selectEpochFolding again with no further reduction must NOT
	// spuriously re-bump CompactionEpoch (hysteresis + no-op guard).
	prevEpoch := rHigh.CompactionEpoch
	if _, _, err := (&Service{}).selectEpochFolding(context.Background(), nil, &rHigh); err != nil {
		t.Fatal(err)
	}
	if rHigh.CompactionEpoch != prevEpoch {
		t.Fatalf("expected no-op compaction guard to hold epoch=%d, got %d", prevEpoch, rHigh.CompactionEpoch)
	}
}

func TestSelectEpochFoldingInheritsParentPrefixForFreshWorker(t *testing.T) {
	basePlan := Plan{
		DelegationContract: SpecialistDelegationContract,
		Purpose:            "Audit VaultGrid endpoints",
		Tools: []ToolPlan{
			{Control: "read_source", Tool: MaterialReadTool, MaterialQuery: &MaterialQueryContract{Contract: materialQueryContract}},
			{Control: "api_matrix", Tool: "authz-matrix", HTTPExperiment: &HTTPExperimentContract{Contract: HTTPExperimentContractName}},
		},
	}
	actions := make([]Action, 0, 4)
	for i := 1; i <= 4; i++ {
		actions = append(actions, Action{
			Ordinal:    i,
			Control:    "api_matrix",
			Capability: "authz-matrix",
			HTTPExperiment: &HTTPExperimentProvenance{
				Contract: HTTPExperimentContractName,
			},
			Observation: &research.ExecutionObservation{
				ObservationID: int64(i),
				ArtifactID:    int64(300 + i),
				ByteLength:    2000,
			},
		})
	}
	r := run{
		plan: basePlan,
		checkpoint: checkpoint{
			ConversationID:      1,
			Actions:             actions,
			FoldedInputActions:  map[int]bool{0: true, 1: true, 2: true, 3: true},
			FoldedStdoutActions: map[int]bool{0: true},
			Delegations: []Delegation{
				{Ordinal: 1, Specialist: "independent_verifier", State: "active", ConversationID: 0},
			},
		},
	}
	fi, fo, err := (&Service{}).selectEpochFolding(context.Background(), nil, &r)
	if err != nil {
		t.Fatal(err)
	}
	if !fo[0] || fo[1] || fo[2] || fo[3] {
		t.Fatalf("expected fresh worker to inherit parent stdout folding {0:true}, got %v", fo)
	}
	for i := 0; i < 4; i++ {
		if !fi[i] {
			t.Fatalf("expected http-experiment input %d sealed", i)
		}
	}
	if !r.Delegations[0].FoldedStdoutActions[0] {
		t.Fatalf("expected inherited folding persisted onto active delegation, got %+v", r.Delegations[0].FoldedStdoutActions)
	}
	if r.CompactionEpoch != 0 {
		t.Fatalf("expected parent CompactionEpoch unchanged, got %d", r.CompactionEpoch)
	}
}

func TestSelectAudienceFoldingCountsMaterialQueryStdoutBytes(t *testing.T) {
	// Single-agent baseline run with 8 material_query reads whose wrapper stdout
	// is 26 KiB each: counting Observation.ByteLength ensures older reads fold
	// before crossing the calibrated byte budget (preventing profile_byte_limit).
	actions := make([]Action, 0, 8)
	for i := 1; i <= 8; i++ {
		actions = append(actions, Action{
			Ordinal:    i,
			Control:    "read_source",
			Capability: MaterialReadTool,
			Inputs: []workflow.ArtifactBinding{
				{Kind: "artifact", Role: "target", ID: int64(500 + i), Version: 1, SHA256: strings.Repeat("a", 64)},
			},
			MaterialQuery: &MaterialQueryProvenance{Query: json.RawMessage(`{"op":"read","path":"pkg/file.go"}`)},
			Observation: &research.ExecutionObservation{
				ObservationID: int64(i),
				ArtifactID:    int64(600 + i),
				ByteLength:    26000,
				SHA256:        strings.Repeat("b", 64),
			},
		})
	}
	r := run{
		plan: Plan{
			DelegationContract: SpecialistDelegationContract,
			Purpose:            "Single-agent static audit",
			Tools:              []ToolPlan{{Control: "read_source", Tool: MaterialReadTool, MaterialQuery: &MaterialQueryContract{Contract: materialQueryContract}}},
		},
		checkpoint: checkpoint{Actions: actions},
	}
	fIn, fOut, plan, err := (&Service{}).selectAudienceFolding(context.Background(), nil, r)
	if err != nil {
		t.Fatal(err)
	}
	var newestCost int
	if it, ok := plan.ByKey["input:7"]; ok {
		newestCost = it.Cost
	}
	if newestCost < 34000 {
		t.Fatalf("expected input:7 Cost to include 26KB stdout (>=34000), got %d", newestCost)
	}
	if !fIn[0] || !fOut[0] {
		t.Fatalf("expected oldest large material_query action to fold under default budget: fIn=%v fOut=%v", fIn, fOut)
	}
}
