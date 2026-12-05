package exportcheck

import (
	"strings"
	"testing"
)

// docs-cover-v2-002 found that an archived document was readable by a guest,
// wrote in its own reasoning that this was a different issue from the open
// question about internal_note, and still attached the finding to that
// question. The guidance said how to read the original proposition but never
// that the finding has to describe the issue the named question is about.
func TestRecordFindingGuidanceSaysANewIssueNeedsItsOwnQuestion(t *testing.T) {
	r := run{plan: Plan{
		ResultProfile:   "research-step",
		FindingsContract: FindingAssessmentContractV2,
	}}
	got := findingGuidance(r)
	if got == "" {
		t.Fatal("no guidance for a run with findings enabled")
	}
	for _, want := range []string{
		"must describe the issue the named question is about",
		"propose a question for it and check it first",
		"finding_question_not_supported",
	} {
		if !strings.Contains(got, want) {
			t.Fatalf("the guidance does not state %q", want)
		}
	}
}

func TestRecordFindingGuidanceIsAbsentWhenFindingsAreOff(t *testing.T) {
	if got := findingGuidance(run{plan: Plan{ResultProfile: "research-step"}}); got != "" {
		t.Fatalf("expected no guidance, got %q", got)
	}
}
