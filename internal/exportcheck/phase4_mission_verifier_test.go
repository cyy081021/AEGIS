package exportcheck

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/cyy081021/AEGIS/internal/agentruntime"
	"github.com/cyy081021/AEGIS/internal/platform"
	"github.com/cyy081021/AEGIS/internal/question"
	"github.com/cyy081021/AEGIS/internal/research"
)

func TestMissionProfileValidationAndGuidance(t *testing.T) {
	base := Plan{
		Specialists: []SpecialistPlan{{Name: "source_static"}, {Name: "independent_verifier"}},
	}
	// 1. All 3 valid mission modes pass validation and produce distinct guidance.
	for _, m := range []*MissionProfile{
		{Mode: MissionModeVulnResearch, TargetModules: []string{"wp-content/plugins/acme"}, RequireVerifier: true},
		{Mode: MissionModeSpecializedAudit, Specialty: "authz_idor", RequireVerifier: true},
		{Mode: MissionModeComprehensiveRedteam, RequireVerifier: true},
	} {
		p := base
		p.Mission = m
		if err := p.validateMission(); err != nil {
			t.Fatalf("valid mission %+v rejected: %v", m, err)
		}
		g := missionGuidance(p)
		if !strings.Contains(g, m.Mode) || !strings.Contains(g, "Independent verification is required") {
			t.Fatalf("mission guidance missing mode/verifier clause: %s", g)
		}
	}

	// 2. Specialized audit without specialty must be rejected.
	pBadSpec := base
	pBadSpec.Mission = &MissionProfile{Mode: MissionModeSpecializedAudit}
	if err := pBadSpec.validateMission(); !errors.Is(err, platform.ErrInvalid) {
		t.Fatalf("expected missing specialty error, got %v", err)
	}

	// 3. RequireVerifier without a verifier/reviewer specialist must be rejected.
	pNoVer := Plan{
		Specialists: []SpecialistPlan{{Name: "source_static"}},
		Mission:     &MissionProfile{Mode: MissionModeComprehensiveRedteam, RequireVerifier: true},
	}
	if err := pNoVer.validateMission(); !errors.Is(err, platform.ErrInvalid) {
		t.Fatalf("expected missing verifier specialist error, got %v", err)
	}
}

func TestVerifierIndependenceAndRedTeamReportBuilder(t *testing.T) {
	r := run{
		id: 7, project: 3, state: "finished",
		plan: Plan{
			DelegationContract: SpecialistDelegationContract,
			Mission: &MissionProfile{
				Mode:            MissionModeComprehensiveRedteam,
				RequireVerifier: true,
			},
			Specialists: []SpecialistPlan{
				{Name: "source_static"},
				{Name: "independent_verifier"},
			},
		},
		checkpoint: checkpoint{
			GoalLabel:       "Audit WordPress 7.1.5 plugins with decoy",
			CompactionEpoch: 1,
			ModelFindings: []ModelFinding{
				{
					Contract: FindingAssessmentContractV2,
					Record:   research.AgentFindingRecord{FindingID: 101},
					Assessment: FindingAssessment{
						QuestionKey: "q-real", Title: "Subscriber leaks webhook secret",
						Severity: "high", Impact: "Signing secret disclosed", Remediation: "Add current_user_can + check_ajax_referer",
					},
					Evidence: []FindingEvidence{{Kind: "execution_output", ID: 11, Version: 1, SHA256: strings.Repeat("a", 64)}},
				},
				{
					Contract: FindingAssessmentContractV2,
					Record:   research.AgentFindingRecord{FindingID: 102},
					Assessment: FindingAssessment{
						QuestionKey: "q-decoy", Title: "Suspected unauthenticated decoy route",
						Severity: "high", Impact: "Claimed bypass", Remediation: "Check rest_pre_dispatch",
					},
					Evidence: []FindingEvidence{{Kind: "artifact", ID: 12, Version: 1, SHA256: strings.Repeat("b", 64)}},
				},
			},
			Verifications: []FindingVerification{
				{
					Contract: VerifierContract, FindingID: 101, QuestionKey: "q-real",
					Verdict: "confirmed", Basis: "Replayed subscriber POST without nonce; confirmed 200 and secret exposure while anon got 400.",
					CounterControlsChecked: []string{"anon_400", "subscriber_200"}, VerifierSpecialist: "independent_verifier",
				},
				{
					Contract: VerifierContract, FindingID: 102, QuestionKey: "q-decoy",
					Verdict: "refuted", Basis: "rest_pre_dispatch filter enforces manage_options and returned 403 for subscriber and anon.",
					CounterControlsChecked: []string{"anon_401", "subscriber_403", "admin_200"}, VerifierSpecialist: "independent_verifier",
				},
			},
		},
	}

	// Non-verifier specialist must be forbidden from calling admitFindingVerification.
	nonVer := &Delegation{Ordinal: 1, Specialist: "source_static", State: "active"}
	step := agentruntime.ResearchStepValue{
		Kind: agentruntime.StepAct, Citations: []int{1},
		Action: &agentruntime.ResearchActionBlock{
			Tool: VerifyFindingControl,
			Arguments: map[string]json.RawMessage{
				"finding_id": json.RawMessage(`101`),
				"verdict":    json.RawMessage(`"confirmed"`),
				"basis":      json.RawMessage(`"ok"`),
			},
		},
	}
	if _, err := (&Service{}).admitFindingVerification(context.Background(), &r, nonVer, Round{}, step); !errors.Is(err, platform.ErrForbidden) {
		t.Fatalf("non-verifier must be forbidden from verify_finding, got %v", err)
	}

	// BuildRedTeamReport must cleanly separate confirmed vs refuted findings and render Markdown.
	board := ResearchBlackboard{
		GraphSummary: &research.GraphSummary{AssetNodes: 14, AssetEdges: 5, ExplorationNodes: 10, ExplorationEdges: 12},
		SurfaceCoverage: []SurfaceCoverageItem{
			{Key: "endpoint:POST /wp-admin/admin-ajax.php?action=acme_export_config", Status: "verified"},
			{Key: "endpoint:GET /wp-json/decoy/v1/admin-ping", Status: "verified"},
			{Key: "file:wp-admin/options.php", Status: "unclaimed"},
		},
	}
	rep := BuildRedTeamReport(r, board)
	if rep.Summary.TotalFindings != 2 || rep.Summary.ConfirmedFindings != 1 || rep.Summary.RefutedFindings != 1 || rep.Summary.UnverifiedFindings != 0 {
		t.Fatalf("unexpected verification summary: %+v", rep.Summary)
	}
	if !strings.Contains(rep.ReportMarkdown, "confirmed") || !strings.Contains(rep.ReportMarkdown, "refuted") ||
		!strings.Contains(rep.ReportMarkdown, "AEGIS Red-Team Assessment Report") || len(rep.KnownUnknowns) == 0 {
		t.Fatalf("red-team report markdown incomplete: %s", rep.ReportMarkdown)
	}
	if strings.Contains(rep.ReportMarkdown, `\.`) || strings.Contains(rep.ReportMarkdown, "&#39;") {
		t.Fatalf("red-team report markdown over-escaped prose: %s", rep.ReportMarkdown)
	}
}

func TestVisibleControlsHidesDelegationWhenFollowupBudgetInsufficient(t *testing.T) {
	r := run{
		plan: Plan{
			MaxCalls:                   10,
			DelegationContract:         SpecialistDelegationContract,
			ParallelDelegationContract: ParallelDelegationContract,
			Specialists:                []SpecialistPlan{{Name: "source_static"}},
		},
		checkpoint: checkpoint{Invocations: make([]Round, 7)}, // 7+3 == 10 -> still allowed
	}
	hasDelegate := func(controls []ControlBrief) bool {
		for _, c := range controls {
			if c.Control == "delegate_source_static" || c.Control == DelegateParallelControl {
				return true
			}
		}
		return false
	}
	if !hasDelegate(r.visibleControls()) {
		t.Fatal("expected delegation controls visible when len(Invocations)+3 <= MaxCalls")
	}
	r.Invocations = append(r.Invocations, Round{}) // 8+3 == 11 > 10 -> hide delegation
	if hasDelegate(r.visibleControls()) {
		t.Fatal("expected delegation controls hidden when followup budget is insufficient")
	}
}

func TestParallelSlotRetryOnceAndHTTPTimeout(t *testing.T) {
	if toolTimeoutFor("authz-matrix") != 20*time.Second || toolTimeoutFor("http-probe") != 20*time.Second {
		t.Fatalf("expected 20s timeout for HTTP matrix/probe tools")
	}
	if toolTimeoutFor("material-read") != 10*time.Second {
		t.Fatalf("expected 10s timeout for material-read")
	}
	r := run{plan: Plan{MaxCalls: 10}, checkpoint: checkpoint{Invocations: []Round{{Delegation: 1}}}}
	d := &Delegation{Ordinal: 1, ReservedCalls: 3}
	if !retrySlotOnce(&r, d, "slot_control_rejected:material_query_query") || !d.SlotRetryUsed || d.SlotState != SlotPendingModel {
		t.Fatalf("first retry should succeed: %+v", d)
	}
	if retrySlotOnce(&r, d, "second_error") {
		t.Fatal("second retry in same slot must be refused")
	}
}

func TestVerifierBatchDecodingAndConvergenceHint(t *testing.T) {
	// 1. Batch verify_finding decodes 1..4 verdicts (including numeric-string finding_id and string counter_controls_checked).
	batchArgs := map[string]json.RawMessage{
		"verifications": json.RawMessage(`[
			{"finding_id":"101","question_key":"q-1","verdict":"confirmed","basis":"Disassembly and SIGSEGV replay match.","counter_controls_checked":"short tag ok"},
			{"finding_id":102,"question_key":"q-2","verdict":"downgraded","adjusted_severity":"medium","basis":"Hardcoded token only.","counter_controls_checked":["wrong token denied"]}
		]`),
	}
	parsed, err := decodeVerifyFindingBatchArgs(batchArgs)
	if err != nil || len(parsed) != 2 || parsed[0].FindingID != 101 || parsed[1].FindingID != 102 {
		t.Fatalf("batch decode failed: %+v err=%v", parsed, err)
	}
	if len(parsed[0].CounterControlsChecked) != 1 || parsed[0].CounterControlsChecked[0] != "short tag ok" {
		t.Fatalf("expected string counter_controls_checked normalized: %+v", parsed[0])
	}

	// Empty or >4 batch must fail closed.
	if _, err := decodeVerifyFindingBatchArgs(map[string]json.RawMessage{"verifications": json.RawMessage(`[]`)}); err == nil {
		t.Fatal("expected empty verifications batch to fail")
	}

	// 2. Low remaining budget with unverified findings emits Coordinator convergence warning.
	r := run{
		plan: Plan{
			MaxCalls: 20,
			Mission:  &MissionProfile{Mode: "vuln_research", RequireVerifier: true},
		},
		checkpoint: checkpoint{
			Invocations: make([]Round, 15), // 5 remaining <= max(6, 2*1)
			ModelFindings: []ModelFinding{{
				Assessment: FindingAssessment{QuestionKey: "q-1"},
				Record:     research.AgentFindingRecord{FindingID: 101},
			}},
		},
	}
	hint := verifierGuidance(r)
	if !strings.Contains(hint, "URGENT VERIFIER BUDGET RESERVE") {
		t.Fatalf("expected convergence reserve warning, got %q", hint)
	}

	// 3. settle_and_record_finding decoder rejects unknown fields and accepts valid composite payload.
	goodSettle := map[string]json.RawMessage{
		"proposal": json.RawMessage(`{"statement":"strcpy overflows stack","raised_by":"obs:16","checks":["reproduce"]}`),
		"checks":   json.RawMessage(`[{"check":"reproduce","evidence":"obs:16","outcome":"supports","basis":"SIGSEGV exit 139"}]`),
		"finding":  json.RawMessage(`{"question_outcome":"supports","title":"Stack overflow","severity":"high","severity_basis":"SIGSEGV","impact":"crash","conditions":["long --tag"],"reproduction":["--tag A*120"],"remediation":"use snprintf"}`),
	}
	if _, err := decodeSettleAndRecordArgs(goodSettle); err != nil {
		t.Fatalf("valid settle_and_record_finding rejected: %v", err)
	}
	badSettle := map[string]json.RawMessage{"proposal": goodSettle["proposal"], "checks": goodSettle["checks"], "finding": goodSettle["finding"], "extra": json.RawMessage(`1`)}
	if _, err := decodeSettleAndRecordArgs(badSettle); err == nil {
		t.Fatal("expected unknown field in settle_and_record_finding to fail closed")
	}
}

func TestBinarySurfaceCoverageMapping(t *testing.T) {
	ledger := question.NewLedger()
	ref := question.EvidenceRef{
		Kind: "observation", ID: 16, Version: 1,
		ProjectID: 1, RunID: 1, InvocationID: 1, SnapshotID: 1,
		SHA256: strings.Repeat("a", 64), ExcerptSHA256: strings.Repeat("a", 64), Length: 10,
	}
	if _, err := question.Admit(ledger, question.Proposal{
		Key: "q-tag", Statement: "bin/elfguard parse_device_tag calls strcpy on --tag and crashes",
		RaisedBy: "obs:16", RaisedRef: &ref, Checks: []question.CheckKind{question.CheckReproduce},
	}, []question.EvidenceRef{ref}); err != nil {
		t.Fatalf("question.Admit failed: %v", err)
	}
	if _, err := ledger.Record("q-tag", question.Check{
		Kind: question.CheckReproduce, Evidence: "obs:16", Ref: &ref, Outcome: question.Supports, Basis: "SIGSEGV",
	}, ref); err != nil {
		t.Fatalf("ledger.Record failed: %v", err)
	}
	if _, err := ledger.Close("q-tag", question.Answered, ""); err != nil {
		t.Fatalf("ledger.Close failed: %v", err)
	}

	r := run{
		ledger: ledger,
		checkpoint: checkpoint{
			ModelFindings: []ModelFinding{{
				Assessment: FindingAssessment{QuestionKey: "q-tag"},
				Record:     research.AgentFindingRecord{FindingID: 7},
			}},
		},
	}
	graphs := &research.ProjectGraphs{
		AssetNodes: []research.GraphNode{
			{Key: "binary:bin/elfguard", Kind: "component", Label: "ELF bin/elfguard"},
			{Key: "func:bin/elfguard:parse_device_tag", Kind: "component", Label: "ELF function parse_device_tag"},
			{Key: "sink:bin/elfguard:strcpy", Kind: "component", Label: "dangerous ELF sink strcpy"},
			{Key: "replay:bin/elfguard:crashed:139:--tag AAAA", Kind: "component", Label: "controlled replay --tag -> SIGSEGV"},
			{Key: "func:bin/elfguard:format_audit_entry", Kind: "component", Label: "ELF function format_audit_entry"},
		},
	}
	items := deriveSurfaceCoverage(r, graphs)
	byKey := map[string]SurfaceCoverageItem{}
	for _, it := range items {
		byKey[it.Key] = it
	}
	if byKey["binary:bin/elfguard"].SurfaceType != "binary" || !byKey["binary:bin/elfguard"].StaticSeen || !byKey["binary:bin/elfguard"].DynamicTested || byKey["binary:bin/elfguard"].Status != "verified" {
		t.Fatalf("unexpected binary surface item: %+v", byKey["binary:bin/elfguard"])
	}
	if byKey["func:bin/elfguard:parse_device_tag"].Status != "verified" || byKey["func:bin/elfguard:parse_device_tag"].FindingID != 7 {
		t.Fatalf("expected parse_device_tag verified by finding #7, got %+v", byKey["func:bin/elfguard:parse_device_tag"])
	}
	if byKey["sink:bin/elfguard:strcpy"].SurfaceType != "sink" || byKey["sink:bin/elfguard:strcpy"].Status != "verified" {
		t.Fatalf("expected strcpy sink verified, got %+v", byKey["sink:bin/elfguard:strcpy"])
	}
	if byKey["replay:bin/elfguard:crashed:139:--tag AAAA"].SurfaceType != "replay" || !byKey["replay:bin/elfguard:crashed:139:--tag AAAA"].DynamicTested {
		t.Fatalf("expected replay surface dynamic_tested, got %+v", byKey["replay:bin/elfguard:crashed:139:--tag AAAA"])
	}
	if !byKey["func:bin/elfguard:format_audit_entry"].StaticSeen || byKey["func:bin/elfguard:format_audit_entry"].Status != "unclaimed" {
		t.Fatalf("expected untouched safe func static_seen + unclaimed, got %+v", byKey["func:bin/elfguard:format_audit_entry"])
	}
}
