package exportcheck

import (
	"strings"
	"testing"

	"github.com/cyy081021/AEGIS/internal/question"
	"github.com/cyy081021/AEGIS/internal/research"
)

func blackboardObservation(id, invocation int64) question.EvidenceRef {
	digest := strings.Repeat("a", 64)
	return question.EvidenceRef{Kind: "observation", ID: id, Version: 1, Offset: 0, Length: 1,
		ProjectID: 1, RunID: 2, SnapshotID: 1, InvocationID: invocation, SHA256: digest, ExcerptSHA256: digest}
}

func TestBlackboardShowsWorkersChecksDisagreementAndEvidence(t *testing.T) {
	ledger := question.NewLedger()
	raised := blackboardObservation(20, 10)
	if _, err := ledger.Raise(question.Question{
		Key: "q-team", Statement: "file is absent", Origin: question.OriginAgent,
		RaisedBy: "obs:20", RaisedRef: &raised,
		Checks: []question.Check{{Kind: question.CheckMechanism}, {Kind: question.CheckReproduce}},
	}); err != nil {
		t.Fatal(err)
	}
	static := blackboardObservation(21, 12)
	if _, err := ledger.Record("q-team", question.Check{Kind: question.CheckMechanism,
		Evidence: "obs:21", Ref: &static, Outcome: question.Supports, Basis: "source guard exists"}, static); err != nil {
		t.Fatal(err)
	}
	dynamic := blackboardObservation(22, 13)
	if _, err := ledger.Record("q-team", question.Check{Kind: question.CheckReproduce,
		Evidence: "obs:22", Ref: &dynamic, Outcome: question.Contradicts, Basis: "unauthorized call served the body"}, dynamic); err != nil {
		t.Fatal(err)
	}
	r := run{
		plan: Plan{Specialists: []SpecialistPlan{
			{Name: "source_static", Description: "source worker"},
			{Name: "dynamic_http", Description: "dynamic worker"},
		}},
		checkpoint: checkpoint{
			Delegations: []Delegation{
				{Ordinal: 1, Specialist: "source_static", State: "returned", Summary: "guard present"},
				{Ordinal: 2, Specialist: "dynamic_http", State: "returned", Summary: "access observed"},
			},
			Actions: []Action{
				{Control: "read_source", Delegation: 1, Observation: &research.ExecutionObservation{ObservationID: 21, Label: "source read"}},
				{Control: "probe", Delegation: 2, Observation: &research.ExecutionObservation{ObservationID: 22, Label: "probe result"}},
			},
			Invocations: []Round{{ID: 10}, {ID: 12, Delegation: 1}, {ID: 13, Delegation: 2}},
		},
		ledger: ledger,
	}
	board := buildBlackboard(r)
	if len(board.Workers) != 2 || board.Workers[0].State != "returned" || len(board.Workers[1].Assignments) != 1 {
		t.Fatalf("worker roster or assignments were not projected: %+v", board.Workers)
	}
	if len(board.Questions) != 1 || board.Questions[0].State != "open" {
		t.Fatalf("question was not projected: %+v", board.Questions)
	}
	checks := board.Questions[0].Checks
	if len(checks) != 2 || checks[0].Worker != "source_static" || checks[0].Outcome != "supports" ||
		checks[1].Worker != "dynamic_http" || checks[1].Outcome != "contradicts" {
		t.Fatalf("worker check outcomes or attribution were lost: %+v", checks)
	}
	if len(board.Disagreements) != 1 || board.Disagreements[0].QuestionKey != "q-team" ||
		len(board.Disagreements[0].Checks) != 2 {
		t.Fatalf("conflicting worker checks were not surfaced: %+v", board.Disagreements)
	}
	if len(board.Evidence) != 2 || board.Evidence[0].Worker != "source_static" || board.Evidence[1].Control != "probe" {
		t.Fatalf("worker evidence projection is incomplete: %+v", board.Evidence)
	}
	if len(board.Unresolved) != 1 || board.Unresolved[0].QuestionKey != "q-team" {
		t.Fatalf("open question was not listed as unresolved: %+v", board.Unresolved)
	}
}

func TestBlackboardWorkingSetSurfaceCoverageAndModelRecall(t *testing.T) {
	ledger := question.NewLedger()
	raised := blackboardObservation(1, 1)
	if _, err := ledger.Raise(question.Question{
		Key: "q-ajax", Statement: "wp_ajax_acme_export_config lacks capability checks", Origin: question.OriginAgent,
		RaisedBy: "obs:1", RaisedRef: &raised,
		Checks: []question.Check{{Kind: question.CheckMechanism}, {Kind: question.CheckReproduce}},
	}); err != nil {
		t.Fatal(err)
	}
	sup := blackboardObservation(2, 2)
	if _, err := ledger.Record("q-ajax", question.Check{Kind: question.CheckMechanism, Evidence: "obs:2", Ref: &sup, Outcome: question.Supports, Basis: "missing guard"}, sup); err != nil {
		t.Fatal(err)
	}
	if _, err := ledger.Record("q-ajax", question.Check{Kind: question.CheckReproduce, Evidence: "obs:2", Ref: &sup, Outcome: question.Supports, Basis: "subscriber 200"}, sup); err != nil {
		t.Fatal(err)
	}
	if qAjax, ok := ledger.Get("q-ajax"); !ok {
		t.Fatal("q-ajax missing from ledger")
	} else if err := closeIfSettled(ledger, qAjax); err != nil {
		t.Fatal(err)
	}
	if _, err := ledger.Raise(question.Question{
		Key: "q-rest", Statement: "acme-notes/v1 /notes/1 exposes private note", Origin: question.OriginAgent,
		RaisedBy: "obs:1", RaisedRef: &raised,
		Checks: []question.Check{{Kind: question.CheckReproduce}},
	}); err != nil {
		t.Fatal(err)
	}

	graphs := &research.ProjectGraphs{
		AssetNodes: []research.GraphNode{
			{ID: 1, Graph: research.GraphAsset, Kind: "component", Key: "route:wp_ajax_acme_export_config", Label: "route wp_ajax_acme_export_config (acme.php:122)"},
			{ID: 2, Graph: research.GraphAsset, Kind: "component", Key: "endpoint:POST /wp-admin/admin-ajax.php?action=acme_export_config", Label: "POST /wp-admin/admin-ajax.php?action=acme_export_config [dynamic: anon=400, subscriber=200]"},
			{ID: 3, Graph: research.GraphAsset, Kind: "component", Key: "route:acme-notes/v1", Label: "route acme-notes/v1 (acme.php:71)"},
			{ID: 4, Graph: research.GraphAsset, Kind: "component", Key: "route:acme-unused/v1", Label: "route acme-unused/v1 (acme.php:200)"},
			{ID: 5, Graph: research.GraphAsset, Kind: "component", Key: "endpoint:GET /wp-json/wp/v2/settings", Label: "GET /wp-json/wp/v2/settings [dynamic: anon=401]"},
		},
		Summary: research.GraphSummary{AssetNodes: 5, AssetEdges: 2, ExplorationNodes: 6, ExplorationEdges: 5},
	}

	r := run{
		plan: Plan{
			DelegationContract: SpecialistDelegationContract,
			Specialists: []SpecialistPlan{
				{Name: "source_static", Description: "static"},
				{Name: "dynamic_http", Description: "dynamic"},
			},
		},
		checkpoint: checkpoint{
			GoalLabel: "Audit Acme plugin routes",
			Delegations: []Delegation{
				{Ordinal: 1, Specialist: "dynamic_http", QuestionKey: "q-rest", Scope: "Probe acme-notes/v1", State: "active"},
			},
			ModelFindings: []ModelFinding{
				{Assessment: FindingAssessment{QuestionKey: "q-ajax"}, Record: research.AgentFindingRecord{FindingID: 7}},
			},
		},
		ledger: ledger,
		graphs: graphs,
	}

	board := buildBlackboardWithGraphs(r, graphs)
	if board.WorkingSet == nil || board.WorkingSet.ActiveClaim == nil || board.WorkingSet.ActiveClaim.Specialist != "dynamic_http" {
		t.Fatalf("expected active claim for dynamic_http, got %+v", board.WorkingSet)
	}
	if board.WorkingSet.RecordedFindings != 1 || len(board.WorkingSet.OpenQuestions) != 1 {
		t.Fatalf("unexpected working set summary: %+v", board.WorkingSet)
	}
	if board.GraphSummary == nil || board.GraphSummary.AssetNodes != 5 || board.GraphSummary.ExplorationEdges != 5 {
		t.Fatalf("unexpected graph summary: %+v", board.GraphSummary)
	}

	byKey := map[string]SurfaceCoverageItem{}
	for _, s := range board.SurfaceCoverage {
		byKey[s.Key] = s
	}
	if s := byKey["route:wp_ajax_acme_export_config"]; s.Status != "verified" || !s.StaticSeen || !s.DynamicTested || s.FindingID != 7 {
		t.Fatalf("expected static ajax route to join dynamic probe + finding: %+v", s)
	}
	if s := byKey["route:acme-notes/v1"]; s.Status != "in_progress" || s.ClaimedBy != "dynamic_http" || s.QuestionKey != "q-rest" {
		t.Fatalf("expected active delegated route to be in_progress: %+v", s)
	}
	if s := byKey["route:acme-unused/v1"]; s.Status != "unclaimed" || !s.StaticSeen || s.DynamicTested {
		t.Fatalf("expected untouched route to stay unclaimed: %+v", s)
	}
	// Dynamic probe without a settled question/finding must be "probed", NEVER "verified".
	if s := byKey["endpoint:GET /wp-json/wp/v2/settings"]; s.Status != "probed" || !s.DynamicTested || s.QuestionKey != "" {
		t.Fatalf("expected dynamic-only probe without judgment to be probed, got %+v", s)
	}

	brief := buildModelWorkingSetBrief(r, graphs)
	if brief == nil || brief.AssetCount != 5 || brief.VerifiedCount != 2 || brief.ProbedCount != 1 || brief.UncoveredCount != 3 || len(brief.Surface) != 5 {
		t.Fatalf("unexpected model working set brief: %+v", brief)
	}
	// Active in_progress route should rank first in model recall.
	if brief.Surface[0].Key != "route:acme-notes/v1" {
		t.Fatalf("expected active in_progress route first in model recall, got %+v", brief.Surface)
	}
}
