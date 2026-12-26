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

func TestApplySettleChecksCorroborationAndStrictPolarity(t *testing.T) {
	mkRef := func(id int64) question.EvidenceRef {
		return question.EvidenceRef{
			Kind: "observation", ID: id, Version: 1,
			ProjectID: 1, RunID: 1, InvocationID: 1, SnapshotID: 1,
			SHA256: strings.Repeat("b", 64), ExcerptSHA256: strings.Repeat("b", 64), Length: 32,
		}
	}
	ref16 := mkRef(16)
	ref27 := mkRef(27)
	sources := []questionCitation{
		{index: 12, ref: ref16},
		{index: 15, ref: ref27},
	}
	mkWork := func(checks []question.CheckKind) (run, string) {
		ledger := question.NewLedger()
		if _, err := question.Admit(ledger, question.Proposal{
			Key: "q-health", Statement: "GET /api/v1/health-metrics bypasses auth",
			RaisedBy: "obs:16", RaisedRef: &ref16, Checks: checks,
		}, []question.EvidenceRef{ref16}); err != nil {
			t.Fatalf("question.Admit: %v", err)
		}
		return run{ledger: ledger, questionSources: sources}, "q-health"
	}

	// 1. Answered + corroborating supports check succeeds.
	work, key := mkWork([]question.CheckKind{question.CheckReproduce})
	checks := []json.RawMessage{
		json.RawMessage(`{"check":"reproduce","evidence":"obs:27","outcome":"supports","basis":"anon gets 200"}`),
		json.RawMessage(`{"check":"mechanism","evidence":"obs:16","outcome":"supports","basis":"HasPrefix bypasses auth"}`),
	}
	updated, err := applySettleChecks(work, key, checks)
	if err != nil {
		t.Fatalf("expected corroborating supports check to succeed, got %v", err)
	}
	if q, ok := updated.Get(key); !ok || q.State != question.Answered {
		t.Fatalf("expected Answered state, got %+v", q)
	}

	// 2. Answered + conflicting contradicts check still fails closed with question_is_closed.
	work, key = mkWork([]question.CheckKind{question.CheckReproduce})
	badChecks := []json.RawMessage{
		json.RawMessage(`{"check":"reproduce","evidence":"obs:27","outcome":"supports","basis":"anon gets 200"}`),
		json.RawMessage(`{"check":"mechanism","evidence":"obs:16","outcome":"contradicts","basis":"conflict"}`),
	}
	if _, err := applySettleChecks(work, key, badChecks); err == nil || refusalReason(err) != "question_is_closed" {
		t.Fatalf("expected question_is_closed for conflicting polarity on Answered, got %v", err)
	}

	// 3. Refuted + corroborating contradicts check succeeds; undelivered obs fails.
	work, key = mkWork([]question.CheckKind{question.CheckReproduce, question.CheckMechanism})
	refuteChecks := []json.RawMessage{
		json.RawMessage(`{"check":"reproduce","evidence":"obs:27","outcome":"contradicts","basis":"anon gets 200"}`),
		json.RawMessage(`{"check":"mechanism","evidence":"obs:16","outcome":"contradicts","basis":"HasPrefix bypass"}`),
	}
	updated, err = applySettleChecks(work, key, refuteChecks)
	if err != nil {
		t.Fatalf("expected corroborating contradicts check to succeed, got %v", err)
	}
	if q, ok := updated.Get(key); !ok || q.State != question.Refuted {
		t.Fatalf("expected Refuted state, got %+v", q)
	}
	work, key = mkWork([]question.CheckKind{question.CheckReproduce})
	undelivered := []json.RawMessage{
		json.RawMessage(`{"check":"reproduce","evidence":"obs:27","outcome":"supports","basis":"anon gets 200"}`),
		json.RawMessage(`{"check":"mechanism","evidence":"obs:999","outcome":"supports","basis":"forged"}`),
	}
	if _, err := applySettleChecks(work, key, undelivered); err == nil {
		t.Fatal("expected undelivered observation in corroborating check to fail closed")
	}

	// 4. Invalid schema correction detail reports field/code even when Actual is empty.
	detail := invalidSchemaCorrectionDetail(&agentruntime.OutputIssue{Code: "unknown_field", Field: "citations"})
	if !strings.Contains(detail, "unknown_field") || !strings.Contains(detail, "citations") || !strings.Contains(detail, "顶层") {
		t.Fatalf("unexpected invalid schema correction detail: %q", detail)
	}
	fb := refusalFeedback("question_step_rejected: question_unknown")
	if !strings.Contains(fb, "exact full question_key") {
		t.Fatalf("expected exact full question_key guidance, got %q", fb)
	}
}

func TestPhase13LedgerFrictionAndSlotVerifierFixes(t *testing.T) {
	// 1. Proposal statement up to 2000 runes (matching ResearchStepLengthGuidance) is admitted by question.Admit.
	ref := question.EvidenceRef{
		Kind: "observation", ID: 1, Version: 1,
		ProjectID: 1, RunID: 1, InvocationID: 1, SnapshotID: 1,
		SHA256: strings.Repeat("c", 64), ExcerptSHA256: strings.Repeat("c", 64), Length: 16,
	}
	ledger := question.NewLedger()
	stmt1200 := strings.Repeat("甲", 1200)
	if _, err := question.Admit(ledger, question.Proposal{
		Key: "q-long-valid", Statement: stmt1200, RaisedBy: "obs:1", RaisedRef: &ref,
		Checks: []question.CheckKind{question.CheckMechanism},
	}, []question.EvidenceRef{ref}); err != nil {
		t.Fatalf("expected 1200-rune statement (<=2000) to be admitted, got %v", err)
	}
	if _, err := question.Admit(ledger, question.Proposal{
		Key: "q-too-long", Statement: strings.Repeat("乙", 2001), RaisedBy: "obs:1", RaisedRef: &ref,
		Checks: []question.CheckKind{question.CheckMechanism},
	}, []question.EvidenceRef{ref}); err == nil {
		t.Fatal("expected 2001-rune statement to fail closed")
	}

	// 2. Redundant nested "citations" in record_finding / settle_and_record_finding arguments is ignored
	// while other unknown fields still fail closed.
	withRedundantCitations := map[string]json.RawMessage{
		"question_key":     json.RawMessage(`"q-1"`),
		"question_outcome": json.RawMessage(`"supports"`),
		"title":            json.RawMessage(`"Heap OOB read"`),
		"severity":         json.RawMessage(`"high"`),
		"severity_basis":   json.RawMessage(`"unbounded index"`),
		"impact":           json.RawMessage(`"heap leak"`),
		"conditions":       json.RawMessage(`["crafted input"]`),
		"reproduction":     json.RawMessage(`["pass short block"]`),
		"remediation":      json.RawMessage(`"check bounds"`),
		"citations":        json.RawMessage(`[1, 2]`),
	}
	if _, err := decodeFindingAssessmentForContract(withRedundantCitations, FindingAssessmentContractV2); err != nil {
		t.Fatalf("expected redundant citations in finding arguments to be ignored cleanly, got %v", err)
	}
	withRealUnknown := map[string]json.RawMessage{}
	for k, v := range withRedundantCitations {
		withRealUnknown[k] = v
	}
	withRealUnknown["hallucinated_key"] = json.RawMessage(`true`)
	if _, err := decodeFindingAssessmentForContract(withRealUnknown, FindingAssessmentContractV2); err == nil {
		t.Fatal("expected real unknown field in finding arguments to fail closed")
	}
	settleWithCit := map[string]json.RawMessage{
		"proposal":  json.RawMessage(`{"statement":"s","raised_by":"obs:1","checks":["mechanism"]}`),
		"checks":    json.RawMessage(`[{"check":"mechanism","evidence":"obs:1","outcome":"supports","basis":"b"}]`),
		"finding":   json.RawMessage(`{"question_outcome":"supports","title":"t","severity":"high","severity_basis":"sb","impact":"i","conditions":["c"],"reproduction":["r"],"remediation":"m","citations":[1]}`),
		"citations": json.RawMessage(`[1]`),
	}
	if _, err := decodeSettleAndRecordArgs(settleWithCit); err != nil {
		t.Fatalf("expected redundant citations in settle_and_record_finding to be ignored, got %v", err)
	}

	// 3. Parallel slot format retry (SlotFormatRetryUsed) marks telemetry SlotRetryUsed=true
	// without consuming the separate application refusal retry (SlotRefusalRetryUsed).
	r := run{plan: Plan{MaxCalls: 10}, checkpoint: checkpoint{Invocations: []Round{{Delegation: 1}}}}
	d := &Delegation{Ordinal: 1, ReservedCalls: 4}
	if !retrySlotFormatOnce(&r, d, "incomplete:truncated") || !d.SlotFormatRetryUsed || !d.SlotRetryUsed || d.SlotRefusalRetryUsed {
		t.Fatalf("expected format retry to set SlotRetryUsed=true & SlotRefusalRetryUsed=false: %+v", d)
	}
	if retrySlotFormatOnce(&r, d, "incomplete:truncated_again") {
		t.Fatal("second format retry in same slot must be refused")
	}
	if !retrySlotOnce(&r, d, "finding_verification:verify_finding_citations_required") || !d.SlotRefusalRetryUsed {
		t.Fatalf("expected application refusal retry still available after 1 format retry: %+v", d)
	}
	if retrySlotOnce(&r, d, "finding_verification:verify_finding_citations_required") {
		t.Fatal("second application refusal retry in same slot must be refused")
	}

	// 4. Compact parallel-slot refusal notices match full refusalFeedback guidance.
	for notice, want := range map[string]string{
		"finding_verification:verify_finding_citations_required":        "top-level \"citations\"",
		"question_step_rejected:proposal_statement_too_long":            "2000 Unicode characters",
		"slot_control_rejected:material_query_arguments":                "NEVER pass end_line",
		"response_input_admission:material_query_path_not_in_snapshot":  "exact case-sensitive archive path",
	} {
		got := refusalFeedback(notice)
		if !strings.Contains(got, want) {
			t.Fatalf("refusalFeedback(%q) missing %q: %q", notice, want, got)
		}
	}

	// 5. Coordinator verifierGuidance advises single batch delegation and early budget reserve.
	rBatch := run{
		plan: Plan{MaxCalls: 30, Mission: &MissionProfile{Mode: MissionModeComprehensiveRedteam, RequireVerifier: true}},
		checkpoint: checkpoint{
			Invocations:   make([]Round, 10),
			ModelFindings: []ModelFinding{{Assessment: FindingAssessment{QuestionKey: "q1"}, Record: research.AgentFindingRecord{FindingID: 1}}},
		},
	}
	if g := verifierGuidance(rBatch); !strings.Contains(g, "VERIFIER BATCH GUIDANCE") {
		t.Fatalf("expected VERIFIER BATCH GUIDANCE, got %q", g)
	}
	rEarlyReserve := run{
		plan:       Plan{MaxCalls: 16, Mission: &MissionProfile{Mode: MissionModeSpecializedAudit, RequireVerifier: true}},
		checkpoint: checkpoint{Invocations: make([]Round, 10)},
	}
	if g := verifierGuidance(rEarlyReserve); !strings.Contains(g, "VERIFIER BUDGET RESERVE NOTICE") {
		t.Fatalf("expected early VERIFIER BUDGET RESERVE NOTICE, got %q", g)
	}
}
