package exportcheck

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/cyy081021/AEGIS/internal/research"
)

func TestRedTeamReportFourStateSemanticsAndObservability(t *testing.T) {
	// 1. Finished run with 0 findings must NEVER report evidence_status="complete".
	emptyRun := run{
		id: 1, project: 1, state: "finished",
		plan:       Plan{Mission: &MissionProfile{Mode: "specialized_audit", RequireVerifier: true}},
		checkpoint: checkpoint{Reason: "model_finished", GoalLabel: "Audit safe target"},
	}
	emptyRep := BuildRedTeamReport(emptyRun, ResearchBlackboard{})
	if emptyRep.StatusSemantics.EvidenceStatus != "none_recorded" ||
		emptyRep.StatusSemantics.DeliveryStatus != "complete" ||
		emptyRep.StatusSemantics.ModelVerification != "not_applicable" ||
		emptyRep.StatusSemantics.FormalSignoff != "not_applicable" {
		t.Fatalf("unexpected empty finished status semantics: %+v", emptyRep.StatusSemantics)
	}

	// 2. Blocked run AFTER findings were confirmed (e.g. stripped-v06-04) preserves
	//    partial_with_findings delivery + complete SHA-256 evidence + pending_human_review signoff.
	receiptJSON := func(in, hit, out, reasoning int64) json.RawMessage {
		uncached := in - hit
		b, _ := json.Marshal(map[string]any{
			"stage":        "response_received",
			"http_status":  200,
			"usage_status": "reported",
			"usage": map[string]any{
				"input_tokens":           in,
				"cache_hit_input_tokens": hit,
				"uncached_input_tokens":  uncached,
				"output_tokens":          out,
				"reasoning_tokens":       reasoning,
			},
		})
		return b
	}
	blockedRun := run{
		id: 2, project: 1, state: "blocked",
		plan: Plan{Mission: &MissionProfile{Mode: "vuln_research", RequireVerifier: true}},
		checkpoint: checkpoint{
			Reason: "response_input_admission", GoalLabel: "Stripped ELF audit",
			ConversationID: 10, CompactionEpoch: 1,
			Invocations: []Round{
				{ID: 1, ConversationID: 10, Receipt: receiptJSON(10000, 1000, 500, 200)},  // coord cold start (uncached=9000)
				{ID: 2, ConversationID: 10, Receipt: receiptJSON(20000, 15000, 600, 300)}, // coord warm (uncached=5000)
				{ID: 3, ConversationID: 20, Receipt: receiptJSON(30000, 6000, 1200, 900)}, // verifier cold start (uncached=24000)
				{ID: 4, ConversationID: 20, Receipt: nil},                                  // missing receipt -> MUST stay missing, not 0
			},
			ModelFindings: []ModelFinding{{
				Record: research.AgentFindingRecord{FindingID: 1},
				Assessment: FindingAssessment{
					QuestionKey: "q-1", Title: "Stack overflow in sub_1209", Severity: "high",
					Impact: "SIGSEGV crash", Remediation: "Use snprintf",
				},
				Evidence: []FindingEvidence{{Kind: "observation", ID: 9, Version: 1, SHA256: strings.Repeat("a", 64)}},
			}},
			Verifications: []FindingVerification{{
				FindingID: 1, QuestionKey: "q-1", Verdict: "confirmed",
				VerifierSpecialist: "independent_verifier", Basis: "SIGSEGV confirmed under gdb",
			}},
		},
	}
	rep := BuildRedTeamReport(blockedRun, ResearchBlackboard{})
	sem := rep.StatusSemantics
	if sem.RunState != "blocked" || sem.StopReason != "response_input_admission" ||
		sem.EvidenceStatus != "complete" || sem.DeliveryStatus != "partial_with_findings" ||
		sem.ModelVerification != "verified" || sem.FormalSignoff != "pending_human_review" {
		t.Fatalf("unexpected blocked-with-findings status semantics: %+v", sem)
	}
	if !strings.Contains(rep.ReportMarkdown, "delivery=`partial_with_findings`") ||
		!strings.Contains(rep.ReportMarkdown, "formal_signoff=`pending_human_review`") {
		t.Fatalf("markdown missing status_semantics summary:\n%s", rep.ReportMarkdown)
	}

	obs := rep.Observability
	if obs == nil {
		t.Fatalf("expected non-nil observability")
	}
	if obs.ReportedCalls != 3 || obs.MissingUsageCalls != 1 || obs.ColdStartCalls != 2 || obs.CompactionEpoch != 1 {
		t.Fatalf("unexpected observability counts: %+v", obs)
	}
	if obs.TotalInputTokens == nil || *obs.TotalInputTokens != 60000 ||
		obs.CacheHitInputTokens == nil || *obs.CacheHitInputTokens != 22000 ||
		obs.ReasoningTokens == nil || *obs.ReasoningTokens != 1400 {
		t.Fatalf("unexpected token totals: %+v", obs)
	}
	// Cache hit = 22000 / 60000 = 36.67%; cold-start miss share = (9000 + 24000) / (9000 + 5000 + 24000) = 33000/38000 = 86.84%.
	if obs.CacheHitRatePct == nil || *obs.CacheHitRatePct != 36.67 {
		t.Fatalf("expected cache_hit_rate_pct=36.67, got %v", obs.CacheHitRatePct)
	}
	if obs.ColdStartMissSharePct == nil || *obs.ColdStartMissSharePct != 86.84 {
		t.Fatalf("expected cold_start_miss_share_pct=86.84, got %v", obs.ColdStartMissSharePct)
	}
	if !strings.Contains(rep.ReportMarkdown, "cache_hit=36.67%") || !strings.Contains(rep.ReportMarkdown, "missing_usage=1") {
		t.Fatalf("markdown missing provider observability line:\n%s", rep.ReportMarkdown)
	}

	// 3. All-missing receipts must leave token pointers nil (never coerce unknown to 0).
	noUsageRun := run{
		id: 3, project: 1, state: "blocked",
		checkpoint: checkpoint{
			Reason: "invocation_unknown", ConversationID: 30,
			Invocations: []Round{{ID: 1, ConversationID: 30, Receipt: nil}},
		},
	}
	noUsageRep := BuildRedTeamReport(noUsageRun, ResearchBlackboard{})
	if noUsageRep.Observability == nil || noUsageRep.Observability.MissingUsageCalls != 1 ||
		noUsageRep.Observability.TotalInputTokens != nil || noUsageRep.Observability.CacheHitRatePct != nil {
		t.Fatalf("expected nil token metrics when usage missing, got %+v", noUsageRep.Observability)
	}
}
