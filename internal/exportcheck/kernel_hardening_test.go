package exportcheck

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/cyy081021/AEGIS/internal/agentruntime"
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

func TestBlackboardSidecarZeroExtraTurnPermissionsAndSlotFinish(t *testing.T) {
	// Non-v3 run ignores sidecar cleanly without failing.
	legacy := run{plan: Plan{Purpose: "Legacy single-agent"}}
	if applyBlackboardSidecar(&legacy, nil, &agentruntime.ResearchBlackboardNoteBlock{
		ActiveFocus: "should be ignored",
		Note:        "ignored",
	}) {
		t.Fatal("expected sidecar to be ignored when v3 blackboard write is disabled")
	}

	r := run{
		plan: Plan{
			Purpose:                    "Audit multi-tenant API",
			MaxCalls:                   32,
			MaxExecutions:              16,
			DelegationContract:         SpecialistDelegationContract,
			ParallelDelegationContract: ParallelDelegationContract,
			MaxConcurrentDelegations:   2,
			ResearchStateVersion:       ResearchStateVersionV3,
			Specialists: []SpecialistPlan{
				{Name: "source_static", ManifestID: 2, ManifestVersion: 1, MaxCalls: 6, MaxExecutions: 4, AllowSubDelegation: true, SubSpecialists: []string{"static_micro"}, MaxConcurrent: 2},
				{Name: "static_micro", ManifestID: 3, ManifestVersion: 1, MaxCalls: 3, MaxExecutions: 2},
			},
		},
		checkpoint: checkpoint{
			CurrentSnapshot: 200,
			SpecialistPins: map[string]SpecialistPin{
				"source_static": {ManifestID: 2, ManifestVersion: 1, Capability: "cap-lead", CapabilityEpoch: 1},
				"static_micro":  {ManifestID: 3, ManifestVersion: 1, Capability: "cap-micro", CapabilityEpoch: 1},
			},
			Invocations: []Round{{ID: 10}, {ID: 11}},
			Delegations: []Delegation{
				{Ordinal: 1, Depth: 1, Specialist: "source_static", State: "active", ReservedCalls: 6, ConversationID: 100, SlotSnapshotID: 200,
					Pin: SpecialistPin{ManifestID: 2, ManifestVersion: 1, Capability: "cap-lead", CapabilityEpoch: 1}},
			},
		},
	}

	// Coordinator updates both active_focus and shared note in zero extra turns.
	if !applyBlackboardSidecar(&r, nil, &agentruntime.ResearchBlackboardNoteBlock{
		ActiveFocus: "Phase 2: verify admin-ajax secret leak",
		Kind:        "decision",
		SurfaceKey:  "endpoint:POST /wp-admin/admin-ajax.php",
		Note:        "Dispatching parallel static + dynamic verification.",
	}) {
		t.Fatal("expected coordinator sidecar update to succeed")
	}
	if r.BlackboardFocus != "Phase 2: verify admin-ajax secret leak" || len(r.BlackboardNotes) != 1 || r.BlackboardNotes[0].Author != "coordinator" {
		t.Fatalf("unexpected coordinator blackboard state: focus=%q notes=%+v", r.BlackboardFocus, r.BlackboardNotes)
	}

	// Specialist sidecar cannot overwrite global active_focus, but its valid note is still recorded.
	d := &r.Delegations[0]
	if !applyBlackboardSidecar(&r, d, &agentruntime.ResearchBlackboardNoteBlock{
		ActiveFocus: "hijack focus",
		Kind:        "handoff",
		SurfaceKey:  "file:plugin.php",
		Note:        "Missing capability check on line 42.",
	}) {
		t.Fatal("expected specialist sidecar note to persist despite ignored active_focus")
	}
	if r.BlackboardFocus != "Phase 2: verify admin-ajax secret leak" {
		t.Fatalf("specialist must not overwrite global active_focus, got %q", r.BlackboardFocus)
	}
	if len(r.BlackboardNotes) != 2 || r.BlackboardNotes[1].Author != "source_static" || r.BlackboardNotes[1].Kind != "handoff" {
		t.Fatalf("unexpected specialist sidecar note: %+v", r.BlackboardNotes)
	}

	// End-to-end Tier-1 slot delegate_parallel turn with attached blackboard_note
	// persists the handoff note and spawns the micro-worker in a single turn.
	svc := &Service{}
	proposal := &r.Invocations[1]
	rawSubFanout := json.RawMessage(`{"schema_version":1,"kind":"act","thought":"fan out micro worker","action":{"tool":"delegate_parallel","arguments":{"tasks":[{"specialist":"static_micro","slice_key":"export-fn","explore":"Check acme_export capability guard"}]}},"blackboard_note":{"kind":"clue","surface_key":"route:acme_export","note":"wp_ajax_acme_export lacks current_user_can"}}`)
	if err := svc.applySlotStep(context.Background(), &r, d, proposal, rawSubFanout); err != nil {
		t.Fatalf("applySlotStep delegate_parallel with sidecar failed: %v", err)
	}
	if len(r.Delegations) != 2 || r.Delegations[1].Specialist != "static_micro" {
		t.Fatalf("expected sub-delegation spawned in same turn, got delegations=%+v", r.Delegations)
	}
	if len(r.BlackboardNotes) != 3 || r.BlackboardNotes[2].Author != "source_static" || r.BlackboardNotes[2].SurfaceKey != "route:acme_export" {
		t.Fatalf("expected sidecar note persisted alongside delegate_parallel, got %+v", r.BlackboardNotes)
	}

	// Long sidecar note (e.g. 750 runes) is gracefully truncated to 600 runes rather than dropped.
	longNote := strings.Repeat("检", 750)
	if !applyBlackboardSidecar(&r, d, &agentruntime.ResearchBlackboardNoteBlock{Kind: "clue", Note: longNote}) {
		t.Fatal("expected long sidecar note to persist with truncation")
	}
	last := r.BlackboardNotes[len(r.BlackboardNotes)-1].Note
	if len([]rune(last)) != maxBlackboardNoteRunes || !strings.HasSuffix(last, "…") {
		t.Fatalf("expected truncated 600-rune note ending in ellipsis, got %d runes", len([]rune(last)))
	}

	// Flexible verify_finding argument decoding accepts numeric strings and single-string counter_controls_checked.
	vArgs, err := decodeVerifyFindingArgs(map[string]json.RawMessage{
		"finding_id":               json.RawMessage(`"finding:2"`),
		"question_key":             json.RawMessage(`"q-test"`),
		"verdict":                  json.RawMessage(`"confirmed"`),
		"basis":                    json.RawMessage(`"reproduced across tenants"`),
		"counter_controls_checked": json.RawMessage(`"GET /api/v1/admin/tenant-roster -> 403"`),
	})
	if err != nil || vArgs.FindingID != 2 || len(vArgs.CounterControlsChecked) != 1 {
		t.Fatalf("expected flexible verify_finding decoding to succeed, got args=%+v err=%v", vArgs, err)
	}

	// Long append-only history overhead (>50% of available window) must not be
	// under-reported at 50%, otherwise source folding misses the hard 256KB wall.
	b := computeCalibratedSelectionBudget(budgetCalibrationInput{
		ConfigBudgetBytes:        262144,
		DeploymentMaxInputBytes:  262144,
		LastWireBytes:            242000,
		LastDeliveredSourceBytes: 62000,
		InvocationCount:          45,
		ActionCount:              24,
	})
	if b.FixedOverhead < 175000 {
		t.Fatalf("expected observed non-source overhead ~180KB preserved, got %d (available=%d)", b.FixedOverhead, b.Available)
	}
}
