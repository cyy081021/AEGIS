package exportcheck

import (
	"strings"
	"testing"
)

// Nineteen of twenty-three runs that recorded a finding finished on the next
// round, eighteen of them with calls still available, averaging 4.9 unused.
// Both wordings positioned record_finding as a step before finishing.
func TestRecordFindingIsNotPositionedAsTheLastStep(t *testing.T) {
	got := findingGuidance(run{plan: Plan{
		ResultProfile:   "research-step",
		FindingsContract: FindingAssessmentContractV2,
	}})
	if strings.Contains(got, "before finishing") {
		t.Fatalf("the guidance still positions record_finding as a pre-finish step: %s", got)
	}
	if !strings.Contains(got, "Recording a finding does not end the research") {
		t.Fatalf("the guidance does not say a finding is not terminal: %s", got)
	}
}

func TestFindingReminderDoesNotFrameRecordingAsTheEnd(t *testing.T) {
	// the reminder used at finish time must not read as "record, then stop"
	r := run{plan: Plan{
		ResultProfile:   "research-step",
		FindingsContract: FindingAssessmentContractV2,
	}}
	if got := findingGuidance(r); strings.Contains(got, "before finish") {
		t.Fatalf("guidance frames recording as the last step: %s", got)
	}
}
