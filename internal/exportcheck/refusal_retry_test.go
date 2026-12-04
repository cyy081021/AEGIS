package exportcheck

import (
	"strings"
	"testing"

	"github.com/cyy081021/AEGIS/internal/agentruntime"
	"github.com/cyy081021/AEGIS/internal/platform"
)

// Seven recorded runs ended on a refusal whose only problem was the action
// itself. A refusal that names something the model can fix earns one corrective
// round; nothing about admission is relaxed.
func TestOnlyRepairableRefusalsEarnTheCorrectiveRound(t *testing.T) {
	for _, boundary := range []string{"question_step_rejected", "finding_admission",
		"specialist_admission", "research_revision_admission", "response_input_source_mismatch"} {
		if !retryableRefusal[boundary] {
			t.Fatalf("%s should be repairable", boundary)
		}
	}
	for _, boundary := range []string{"execution_admission", "work_unit_admission",
		"objective_source", "observation_context_rejected", "model_admission"} {
		if retryableRefusal[boundary] {
			t.Fatalf("%s must not be retried", boundary)
		}
	}
}

func TestRefusalReasonKeepsOnlyTheSafeCode(t *testing.T) {
	err := platform.Reason(platform.ErrConflict, "question_is_closed")
	if got := refusalReason(err); got != "question_is_closed" {
		t.Fatalf("reason = %q", got)
	}
	if got := refusalReason(platform.ErrInvalid); got != "refused" {
		t.Fatalf("an uncoded error leaked: %q", got)
	}
}

// The corrective round has to say what was refused, and the run must not be
// able to spend a second one.
func TestRoundMessageCarriesTheRefusalAndTheSingleChance(t *testing.T) {
	plan := findingReminderPlan()
	plan.ResultProfile = agentruntime.ResearchStep
	r := run{plan: plan, checkpoint: checkpoint{ConversationID: 8,
		RefusalNotice: "question_step_rejected: question_is_closed"}}
	r.ledger = stateViewLedger(t)
	message, err := roundMessage(r)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"previous action was refused", "question_is_closed", "one corrective turn"} {
		if !strings.Contains(message, want) {
			t.Fatalf("the notice is missing %q:\n%s", want, message)
		}
	}

	r.RefusalNotice = ""
	message, err = roundMessage(r)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(message, "previous action was refused") {
		t.Fatalf("an accepted round still reports a refusal:\n%s", message)
	}
}
