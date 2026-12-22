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
