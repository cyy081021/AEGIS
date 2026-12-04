package exportcheck

import (
	"strings"
	"testing"

	"github.com/cyy081021/AEGIS/internal/agentruntime"
)

func delegationStatePlan() Plan {
	return Plan{
		ResultProfile:         agentruntime.ResearchStep,
		DelegationContract:    SpecialistDelegationContract,
		ControlInputsContract: FixedControlInputsContract,
		Specialists: []SpecialistPlan{{
			Name: "api_identity", Description: "API and identity specialist.",
			MaxCalls: 4, MaxExecutions: 2, Controls: []string{"catalog"},
		}},
	}
}

// Two recorded runs ended because a delegation was requested while one was
// already active: the specialist list disappears from the state, but the control
// name survives in the plan delivered on the first turn. The state has to name
// the closed door rather than let its absence imply the control is free.
func TestDelegationStateTellsTheCoordinatorTheDoorIsClosed(t *testing.T) {
	plan := delegationStatePlan()

	open, err := roundMessage(run{plan: plan, checkpoint: checkpoint{ConversationID: 3}})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(open, `"delegation_state":"available"`) {
		t.Fatalf("an idle delegation is not announced as available:\n%s", open)
	}
	if strings.Contains(open, "A delegation is active") {
		t.Fatalf("an idle run warns about an active delegation:\n%s", open)
	}

	busy := run{plan: plan, checkpoint: checkpoint{ConversationID: 3}}
	busy.Delegations = []Delegation{{Ordinal: 1, Specialist: "api_identity", State: "active"}}
	message, err := roundMessage(busy)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(message, `"delegation_state":"active"`) {
		t.Fatalf("the active delegation is not named in state:\n%s", message)
	}
	if !strings.Contains(message, "the specialist controls are closed") ||
		!strings.Contains(message, "ends the run") {
		t.Fatalf("the follow-up reminder does not warn about the refusal:\n%s", message)
	}
}

// The first turn delivers the long instructions; the rule belongs there too,
// because that is where the coordinator learns the control exists at all.
func TestFirstTurnExplainsThatAnActiveDelegationClosesTheControl(t *testing.T) {
	message, err := roundMessage(run{plan: delegationStatePlan()})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(message, "Check delegation_state before naming a specialist") {
		t.Fatalf("the first turn does not explain the closed control:\n%s", message)
	}
	if !strings.Contains(message, `"delegation_state":"available"`) {
		t.Fatalf("the first turn omits the state field:\n%s", message)
	}
}

// A plan without the delegation contract keeps the field out of the wire
// entirely, so historical runs render exactly as before.
func TestDelegationStateIsAbsentWithoutTheContract(t *testing.T) {
	plan := delegationStatePlan()
	plan.DelegationContract = ""
	message, err := roundMessage(run{plan: plan, checkpoint: checkpoint{ConversationID: 3}})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(message, "delegation_state") {
		t.Fatalf("a plan without the contract gained the field:\n%s", message)
	}
}
