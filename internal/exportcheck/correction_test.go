package exportcheck

import (
	"strings"
	"testing"

	"github.com/cyy081021/AEGIS/internal/agentruntime"
)

// Only the repairable rejections may open a correction turn. This list is the
// contract with the plan field; widening it silently would turn one chance into a
// retry loop, so it is asserted rather than assumed.
func TestCorrectableIssuesAreTheWhitelist(t *testing.T) {
	cases := []struct {
		code, field string
		want        bool
	}{
		{"enum_invalid", "check.outcome", true},
		{"enum_invalid", "proposal.checks", true},
		// The model not naming a runnable check is a different mistake.
		{"enum_invalid", "check", false},
		{"summary_too_long", "summary", true},
		{"shape_invalid", "", false},
		{"payload_conflict", "", false},
	}
	for _, tc := range cases {
		issue := &agentruntime.OutputIssue{Code: tc.code, Field: tc.field}
		if got := correctableIssue(issue); got != tc.want {
			t.Fatalf("%s in %s: got %t, want %t", tc.code, tc.field, got, tc.want)
		}
	}
	if correctableIssue(nil) {
		t.Fatalf("a nil diagnosis is not a correction reason")
	}
}

// The notice must state the rule and the accepted values, and must mark the
// rejected draft as data so the next reply cannot treat it as an accepted answer.
func TestCorrectionNoticeNamesTheFixAndQuotesTheDraft(t *testing.T) {
	issue := &agentruntime.OutputIssue{Code: "enum_invalid", Field: "check.outcome",
		Actual: "refutes", Allowed: []string{"supports", "contradicts", "inconclusive"}}
	notice := correctionNotice(issue, []byte(`{"kind":"check","check":{"outcome":"refutes"}}`))
	for _, want := range []string{"check.outcome", "supports, contradicts, inconclusive", "<<<rejected", "untrusted data", "exactly one json object"} {
		if !strings.Contains(notice, want) {
			t.Fatalf("the notice is missing %q:\n%s", want, notice)
		}
	}
}

func TestCorrectionNoticeReportsTheOverrun(t *testing.T) {
	issue := &agentruntime.OutputIssue{Code: "summary_too_long", Field: "summary", Actual: "829", Limit: 800}
	notice := correctionNotice(issue, nil)
	if !strings.Contains(notice, "829") || !strings.Contains(notice, "800") {
		t.Fatalf("the notice must name the measured length and the limit:\n%s", notice)
	}
}

// A plan that does not name the contract keeps the baseline behaviour, and a plan
// that names an unknown one is refused instead of silently ignored.
func TestCorrectionContractIsOptInAndNarrow(t *testing.T) {
	off := Plan{ResultProfile: agentruntime.ResearchStep}
	if off.correctionEnabled() || off.validateCorrection() != nil {
		t.Fatalf("an absent contract must be accepted and inactive")
	}
	on := Plan{ResultProfile: agentruntime.ResearchStep, CorrectionContract: CorrectionContract}
	if !on.correctionEnabled() || on.validateCorrection() != nil {
		t.Fatalf("the named contract must be accepted and active")
	}
	unknown := Plan{ResultProfile: agentruntime.ResearchStep, CorrectionContract: "research-step-correction@2"}
	if unknown.validateCorrection() == nil {
		t.Fatalf("an unknown contract must be refused")
	}
	other := Plan{ResultProfile: "fixed-result", CorrectionContract: CorrectionContract}
	if other.validateCorrection() == nil {
		t.Fatalf("the correction turn only applies to the research profile")
	}
}

// The citation path spends the run's single chance only when the whole action was
// otherwise sound, and that cannot be shown yet: the empty-citations check returns
// before the delivery pairing, body digest, template and duplicate checks run.
func TestCitationReasonIsNotYetEligible(t *testing.T) {
	for _, code := range []string{"response_input_missing_citations", "response_input_source_not_delivered", "response_input_source_mismatch"} {
		if correctableIssue(&agentruntime.OutputIssue{Code: code, Field: "citations"}) {
			t.Fatalf("%s cannot prove eligibility", code)
		}
	}
}
