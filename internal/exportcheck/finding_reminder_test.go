package exportcheck

import (
	"strings"
	"testing"

	"github.com/cyy081021/AEGIS/internal/agentruntime"
)

func findingReminderPlan() Plan {
	return Plan{
		ResultProfile:             agentruntime.ResearchStep,
		FindingsContract:          FindingAssessmentContractV2,
		DelegationContract:        SpecialistDelegationContract,
		ControlInputsContract:     FixedControlInputsContract,
		ResearchStateVersion:      ResearchStateVersionV3,
		QuestionSourcesContract:   FixedSourceQuestionsContract,
		CorrectionContract:        CorrectionContract,
		RevisionContract:          ResearchRevisionContract,
		Specialists:               []SpecialistPlan{{Name: "api_identity", MaxCalls: 4, MaxExecutions: 2}},
	}
}

// shared-reports-live-021 ended with a summary that claimed a recorded finding
// while the ledger held none: the question was answered and the run believed the
// two were the same thing. The empty recorded_findings list is omitted from the
// wire, so the reminder has to state the difference.
func TestRoundMessageSaysWhenNoFindingIsRecordedYet(t *testing.T) {
	fresh := run{plan: findingReminderPlan(), checkpoint: checkpoint{ConversationID: 5}}
	message, err := roundMessage(fresh)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(message, "No finding is recorded yet") ||
		!strings.Contains(message, "an answered question is not a recorded finding") {
		t.Fatalf("an empty finding list is not announced:\n%s", message)
	}

	recorded := fresh
	recorded.ModelFindings = []ModelFinding{{Contract: FindingAssessmentContractV2, InvocationID: 7}}
	message, err = roundMessage(recorded)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(message, "No finding is recorded yet") {
		t.Fatalf("a recorded finding still reads as empty:\n%s", message)
	}
	if !strings.Contains(message, "Save supported security findings") {
		t.Fatalf("the reminder for recorded findings changed:\n%s", message)
	}
}
