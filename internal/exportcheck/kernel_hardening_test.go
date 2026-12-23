package exportcheck

import (
	"encoding/json"
	"errors"
	"testing"

	"github.com/cyy081021/AEGIS/internal/platform"
	"github.com/cyy081021/AEGIS/internal/question"
	"github.com/cyy081021/AEGIS/internal/research"
	"github.com/cyy081021/AEGIS/internal/workflow"
)

func TestQuestionAllowedForVerifierVsOrdinarySpecialist(t *testing.T) {
	openQ := question.Question{Key: "q-open", State: question.Open}
	ansQ := question.Question{Key: "q-ans", State: question.Answered}
	refQ := question.Question{Key: "q-ref", State: question.Refuted}

	if !questionAllowedForSpecialist(openQ, "source_static") {
		t.Fatal("ordinary specialist must be allowed on open question")
	}
	if questionAllowedForSpecialist(ansQ, "source_static") || questionAllowedForSpecialist(refQ, "dynamic_http") {
		t.Fatal("ordinary specialist must be rejected on settled question")
	}
	if !questionAllowedForSpecialist(ansQ, "independent_verifier") || !questionAllowedForSpecialist(refQ, "independent_verifier") {
		t.Fatal("independent_verifier must be allowed to target settled questions")
	}
}

func TestBlackboardStaleBlockedRecoveryRankingAndSharedNotes(t *testing.T) {
	r := run{
		plan: Plan{
			Purpose:              "Audit WordPress plugins",
			DelegationContract:   SpecialistDelegationContract,
			ResearchStateVersion: ResearchStateVersionV3,
			Specialists:          []SpecialistPlan{{Name: "source_static"}, {Name: "dynamic_http"}},
		},
		checkpoint: checkpoint{
			Invocations: []Round{{ID: 1}, {ID: 2}},
			Delegations: []Delegation{
				{Ordinal: 1, Specialist: "source_static", Scope: "acme-editorial-notes.php", State: "invalid_output"},
				{Ordinal: 2, Specialist: "source_static", Scope: "acme-editorial-notes.php", State: "returned"},
			},
		},
	}

	// Coordinator updates active_focus + adds a decision note.
	if err := admitBlackboardUpdate(&r, nil, map[string]json.RawMessage{
		"active_focus": json.RawMessage(`"Verify case-sensitivity bypass on acme-audit/v1"`),
		"kind":         json.RawMessage(`"decision"`),
		"surface_key":  json.RawMessage(`"endpoint:GET /wp-json/acme-audit/v1/diagnostics"`),
		"note":         json.RawMessage(`"gateway-policy.php uses case-sensitive strpos; test uppercase namespace."`),
	}); err != nil {
		t.Fatalf("coordinator update_blackboard failed: %v", err)
	}
	// Specialist may append a clue, but must be forbidden from overwriting global active_focus.
	d := &r.Delegations[1]
	if err := admitBlackboardUpdate(&r, d, map[string]json.RawMessage{
		"active_focus": json.RawMessage(`"hijack focus"`),
	}); !errors.Is(err, platform.ErrForbidden) {
		t.Fatalf("expected ErrForbidden for worker updating active_focus, got %v", err)
	}
	if err := admitBlackboardUpdate(&r, d, map[string]json.RawMessage{
		"kind": json.RawMessage(`"handoff"`),
		"note": json.RawMessage(`"Confirmed WP_REST_Server matches routes with @i flag."`),
	}); err != nil {
		t.Fatalf("specialist handoff note failed: %v", err)
	}

	graphs := &research.ProjectGraphs{
		Summary: research.GraphSummary{AssetNodes: 5, ExplorationNodes: 4},
		AssetNodes: []research.GraphNode{
			{Key: "route:add_action:admin_head", Kind: "route", Label: "admin_head"},
			{Key: "route:add_action:wp_ajax_nopriv_heartbeat", Kind: "route", Label: "heartbeat"},
			{Key: "doc:readme.html", Kind: "doc", Label: "readme.html"},
			{Key: "file:wp-content/plugins/acme-editorial-notes/acme-editorial-notes.php", Kind: "file", Label: "plugin"},
			{Key: "endpoint:GET /wp-json/acme-audit/v1/diagnostics", Kind: "endpoint", Label: "[dynamic:200]"},
		},
	}
	cov := deriveSurfaceCoverage(r, graphs)
	for _, item := range cov {
		if item.Key == "file:wp-content/plugins/acme-editorial-notes/acme-editorial-notes.php" && item.Status == "blocked" {
			t.Fatalf("stale blocked status should have recovered after subsequent returned delegation: %+v", item)
		}
	}
	ws := buildModelWorkingSetBrief(r, graphs)
	if ws == nil || ws.ActiveFocus != "Verify case-sensitivity bypass on acme-audit/v1" || len(ws.SharedNotes) != 2 {
		t.Fatalf("unexpected model working set: %+v", ws)
	}
	if len(ws.Surface) == 0 || ws.Surface[0].Key != "endpoint:GET /wp-json/acme-audit/v1/diagnostics" {
		t.Fatalf("expected high-signal probed endpoint ranked #1 ahead of WP boilerplate hooks, got %+v", ws.Surface)
	}
}

func TestCommissionSourceTeamPlanWiresMissionParallelAndVerifier(t *testing.T) {
	req := CommissionRequest{
		RequestKey:    "comm-p4-team-1",
		Goal:          "Comprehensive WP redteam",
		TeamMode:      true,
		ParallelMode:  true,
		MaxConcurrent: 4,
		Mission:       &MissionProfile{Mode: MissionModeComprehensiveRedteam, RequireVerifier: true},
	}
	verPin := ManifestPin{ID: 9, Version: 1}
	smPin := ManifestPin{ID: 7, Version: 1}
	dmPin := ManifestPin{ID: 8, Version: 1}
	plan := commissionSourceTeamPlan(
		req, PinRef{ID: 1, Version: 1}, ManifestPin{ID: 2, Version: 1},
		commissionTeamWorkerPins{
			Docs: ManifestPin{ID: 3, Version: 1}, Static: ManifestPin{ID: 4, Version: 1},
			Dynamic: ManifestPin{ID: 5, Version: 1}, Verifier: &verPin,
			StaticMicro: &smPin, DynamicMicro: &dmPin,
		},
		PinRef{ID: 6, Version: 1}, ToolPin{}, workflow.ArtifactBinding{ID: 10, Version: 1},
		ToolPin{}, workflow.ArtifactBinding{ID: 11, Version: 1}, 12, 48, 24, 900,
	)
	if plan.Mission == nil || plan.Mission.Mode != MissionModeComprehensiveRedteam || !plan.Mission.RequireVerifier {
		t.Fatalf("mission not propagated: %+v", plan.Mission)
	}
	if plan.ParallelDelegationContract != ParallelDelegationContract || plan.MaxConcurrentDelegations != 4 {
		t.Fatalf("parallel mode not wired: %+v", plan)
	}
	if len(plan.Specialists) != 6 || !plan.hasVerifierSpecialist() {
		t.Fatalf("expected 6 specialists including verifier & micro workers, got %d", len(plan.Specialists))
	}
}
