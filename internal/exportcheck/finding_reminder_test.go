package exportcheck

import (
	"strings"
	"testing"

	"github.com/cyy081021/AEGIS/internal/agentruntime"
	"github.com/cyy081021/AEGIS/internal/question"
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
// docs-live-009 went straight from one observation to record_finding while the
// question was still open, was refused as finding_question_not_supported, and
// ended there. The reminder has to say which of the three states applies.
func TestRoundMessageSaysWhenRecordingIsNotAvailableYet(t *testing.T) {
	plan := findingReminderPlan()
	open := stateViewLedger(t) // q-bound is refuted with a bound check, q-label-only is open
	if recordableFindingOutcome(open.All()[0]) == "" {
		t.Fatal("fixture question is not recordable")
	}

	blocked := run{plan: plan, checkpoint: checkpoint{ConversationID: 4}}
	blocked.ledger = open
	message, err := roundMessage(blocked)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(message, "record_finding is not available yet") {
		t.Fatalf("a settled question was reported as not recordable:\n%s", message)
	}

	empty, err := question.Restore([]question.Question{{
		Key: "q-open", Statement: "Still open.", Origin: question.OriginAgent,
		RaisedBy: "obs:1", State: question.Open,
	}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	blocked.ledger = empty
	message, err = roundMessage(blocked)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(message, "record_finding is not available yet") ||
		!strings.Contains(message, "finding_question_not_supported") {
		t.Fatalf("an unsettled question is not announced as unrecordable:\n%s", message)
	}
}

func TestRoundMessageSaysWhenNoFindingIsRecordedYet(t *testing.T) {
	fresh := run{plan: findingReminderPlan(), checkpoint: checkpoint{ConversationID: 5}}
	fresh.ledger = stateViewLedger(t)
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
