package agentruntime

import (
	"fmt"
	"strings"
	"testing"
	"unicode/utf8"
)

// The prompt that tells the model about the limits must be built from the limits
// the validator enforces. It once named 800 code points for finish.summary while
// the validator allowed 1200, so a run whose closing statement obeyed the prompt
// was still refused. Every field is asserted, not only the one that drifted.
func TestResearchStepLengthGuidanceStatesTheEnforcedLimits(t *testing.T) {
	guidance := ResearchStepLengthGuidance()
	for field, want := range map[string]int{
		"thought":            stepThoughtLimit,
		"finish.summary":     stepSummaryLimit,
		"proposal.statement": proposalStatementLimit,
		"proposal.raised_by": proposalSourceLimit,
		"proposal.rationale": proposalRationaleLimit,
		"check.question_key": checkKeyLimit,
		"check.evidence":     checkEvidenceLimit,
		"check.basis":        checkBasisLimit,
		"action.tool":        stepToolMaxRunes,
		"entire JSON result": stepPayloadBytes,
	} {
		phrase := fmt.Sprintf("%s at most %d", field, want)
		if field == "entire JSON result" {
			phrase = fmt.Sprintf("within %d UTF-8 bytes", want)
		}
		if !strings.Contains(guidance, phrase) {
			t.Fatalf("the prompt does not state the enforced limit for %s (want %q):\n%s", field, phrase, guidance)
		}
	}
	if !strings.Contains(guidance, fmt.Sprintf("at most %d distinct positive", stepCitationLimit)) {
		t.Fatalf("the citation limit is not stated:\n%s", guidance)
	}
}

// A closing statement that fits the stated limit must be accepted by the
// validator. The two recorded lengths that were refused under the old prompt are
// included, because those runs are the reason the limit moved.
func TestStatedSummaryLimitMatchesWhatTheValidatorAccepts(t *testing.T) {
	if ResearchStepSummaryLimit() != stepSummaryLimit {
		t.Fatalf("exported limit %d does not match the enforced %d", ResearchStepSummaryLimit(), stepSummaryLimit)
	}
	for _, n := range []int{665, 816, 828, stepSummaryLimit - 1} {
		raw := []byte(`{"schema_version":1,"kind":"finish","thought":"inspect","summary":"` +
			strings.Repeat("x", n) + `"}`)
		if _, err := ValidateResearchStepRaw(raw); err != nil {
			t.Fatalf("a %d code point summary inside the stated limit was refused: %v", n, err)
		}
	}
	raw := []byte(`{"schema_version":1,"kind":"finish","thought":"inspect","summary":"` +
		strings.Repeat("x", stepSummaryLimit+1) + `"}`)
	_, err := ValidateResearchStepRaw(raw)
	issue, ok := OutputIssueOf(err)
	if !ok || issue.Code != "summary_too_long" || issue.Limit != stepSummaryLimit {
		t.Fatalf("above the stated limit the diagnosis must name it: %v", err)
	}
	if utf8.RuneCountInString(strings.Repeat("x", stepSummaryLimit)) != stepSummaryLimit {
		t.Fatal("the limit is counted in code points")
	}
}
