package exportcheck

import (
	"context"
	"database/sql"
	"strings"
	"testing"

	"github.com/cyy081021/AEGIS/internal/agentruntime"
	"github.com/cyy081021/AEGIS/internal/execution"
	"github.com/cyy081021/AEGIS/internal/platform"
)

// Seven recorded runs ended on a refusal whose only problem was the action
// itself. A refusal that names something the model can fix earns one corrective
// round; nothing about admission is relaxed.
func TestOnlyRepairableRefusalsEarnTheCorrectiveRound(t *testing.T) {
	for _, boundary := range []string{"question_step_rejected", "finding_admission",
		"specialist_admission", "research_revision_admission", "response_input_source_mismatch",
		"coordinator_control_not_permitted", "duplicate_control"} {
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

func TestRefusalFeedbackDoesNotInventAReplacementJudgment(t *testing.T) {
	got := refusalFeedback("finding_admission: finding_question_not_supported")
	for _, want := range []string{"original statement", "reopen_question", "correct_question_check", "Do not flip question_outcome", "existing budget", "not accepted"} {
		if !strings.Contains(got, want) {
			t.Fatalf("missing recovery information %q: %s", want, got)
		}
	}
	if strings.Contains(refusalFeedback("finding_admission: refused"), "reopen_question") {
		t.Fatal("an unclassified refusal must not get a specific diagnosis")
	}
}

func TestRefusalCannotRetryAuthorizationOrUnavailableEvidence(t *testing.T) {
	for _, cause := range []error{platform.ErrForbidden, execution.ErrUnavailable, sql.ErrNoRows} {
		r := run{plan: Plan{MaxCalls: 3}, checkpoint: checkpoint{Invocations: []Round{{ID: 1}}}}
		// No Store: a forbidden retry must return before attempting a checkpoint.
		ok, err := (&Service{}).refusalRetry(context.Background(), &r, "finding_admission",
			platform.Reason(cause, "finding_question_not_supported"))
		if ok || err != nil || r.RefusalUsed || r.RefusalNotice != "" {
			t.Fatalf("hard failure entered recovery: %v / %v / %+v", ok, err, r.checkpoint)
		}
	}
}

func TestRefusalUsesRemainingCallWithoutExtendingBudget(t *testing.T) {
	r := run{plan: Plan{MaxCalls: 12}, checkpoint: checkpoint{Invocations: make([]Round, 11)}}
	if !r.correctionBudgetAvailable() {
		t.Fatal("the last already-authorized main call must remain usable")
	}
	r.Invocations = append(r.Invocations, Round{})
	ok, err := (&Service{}).refusalRetry(context.Background(), &r, "question_step_rejected",
		platform.Reason(platform.ErrConflict, "question_is_closed"))
	if ok || err != nil || r.RefusalUsed {
		t.Fatal("a refusal must not create a thirteenth call")
	}
	r.Invocations = r.Invocations[:10]
	r.RefusalUsed = true
	ok, err = (&Service{}).refusalRetry(context.Background(), &r, "question_step_rejected",
		platform.Reason(platform.ErrConflict, "question_is_closed"))
	if ok || err != nil {
		t.Fatal("a second refusal must not receive another chance")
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

func TestRefusalScopeAllowsPerDelegationAndEnforcesRunCeiling(t *testing.T) {
	r := run{
		plan: Plan{MaxCalls: 20},
		checkpoint: checkpoint{
			RefusalUsed:   true,
			RefusalScopes: []int{0},
			Delegations: []Delegation{
				{Ordinal: 1, Specialist: "source_static", State: "returned"},
				{Ordinal: 2, Specialist: "dynamic_http", State: "active"},
			},
		},
	}
	if !r.refusalUsedInScope() {
		// Scope 2 has not used a refusal yet.
	} else {
		t.Fatal("delegation 2 should still have its own refusal chance after coordinator used scope 0")
	}
	r.RefusalScopes = append(r.RefusalScopes, 2)
	if !r.refusalUsedInScope() {
		t.Fatal("delegation 2 must not receive a second refusal chance")
	}
	r.Delegations = append(r.Delegations, Delegation{Ordinal: 3, Specialist: "docs_logic", State: "active"})
	r.Delegations[1].State = "returned"
	r.RefusalScopes = []int{0, 0, 1, 2, 4, 5, 6, 7}
	if !r.refusalUsedInScope() {
		t.Fatal("run refusal ceiling maxRunRefusals must block additional scopes")
	}
	// Multi-agent coordinator gets 2 refusals (while single-agent keeps 1).
	coordMulti := run{
		plan:       Plan{MaxCalls: 20, DelegationContract: SpecialistDelegationContract},
		checkpoint: checkpoint{RefusalUsed: true, RefusalScopes: []int{0}},
	}
	if coordMulti.refusalUsedInScope() {
		t.Fatal("delegation-enabled coordinator should allow a second refusal")
	}
	coordMulti.RefusalScopes = append(coordMulti.RefusalScopes, 0)
	if !coordMulti.refusalUsedInScope() {
		t.Fatal("delegation-enabled coordinator must cap at 2 refusals")
	}
	fb := refusalFeedback("control_arguments_unsupported: unknown_or_fixed_control")
	if !strings.Contains(fb, "available_controls") || !strings.Contains(fb, "authz-matrix") {
		t.Fatalf("expected control-name recovery guidance, got: %s", fb)
	}
	fbOutcome := refusalFeedback("finding_admission: finding_question_outcome_invalid")
	if !strings.Contains(fbOutcome, "supports") || !strings.Contains(fbOutcome, "contradicts") {
		t.Fatalf("expected finding outcome recovery guidance, got: %s", fbOutcome)
	}
	fbCoord := refusalFeedback("coordinator_control_not_permitted: coordinator_control_not_permitted")
	if !strings.Contains(fbCoord, "delegate_dynamic_http") || !strings.Contains(fbCoord, "specialist") {
		t.Fatalf("expected coordinator delegation recovery guidance, got: %s", fbCoord)
	}
	fbDup := refusalFeedback("duplicate_control: duplicate_control")
	if !strings.Contains(fbDup, "already executed") || !strings.Contains(fbDup, "do not repeat") {
		t.Fatalf("expected duplicate control recovery guidance, got: %s", fbDup)
	}
}
