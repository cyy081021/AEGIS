package exportcheck

import (
	"strings"
	"testing"
)

func capabilityText(r run) string {
	var b strings.Builder
	for _, n := range capabilityNotes(r) {
		b.WriteString(n.Text)
		b.WriteString("\n")
	}
	return b.String()
}

// transfer-divided-001 tried a control the coordinator may not run, because the
// state still described it. It learned the name and its input shape from the
// capability notes, used it correctly, was refused, and the run ended.
func TestCapabilityNotesOmitAControlTheCoordinatorMayNotRun(t *testing.T) {
	plan := Plan{
		ResultProfile:      "research-step",
		DelegationContract: SpecialistDelegationContract,
		Tools: []ToolPlan{
			{Control: "catalog", Tool: "http-probe"},
			{Control: "inspect_audit", Tool: "authz-matrix"},
		},
	}
	plan.CoordinatorControls = coordinatorControls("catalog")
	text := capabilityText(run{plan: plan})
	if !strings.Contains(text, `"catalog"`) {
		t.Fatalf("an allowed control was not described: %s", text)
	}
	if strings.Contains(text, "inspect_audit") {
		t.Fatalf("a control the coordinator may not run was described: %s", text)
	}
}

func TestCapabilityNotesDescribeEveryControlWhenUnrestricted(t *testing.T) {
	text := capabilityText(run{plan: Plan{
		ResultProfile:      "research-step",
		DelegationContract: SpecialistDelegationContract,
		Tools: []ToolPlan{
			{Control: "catalog", Tool: "http-probe"},
			{Control: "inspect_audit", Tool: "authz-matrix"},
		},
	}})
	for _, want := range []string{"catalog", "inspect_audit"} {
		if !strings.Contains(text, want) {
			t.Fatalf("an unrestricted plan lost the description of %s: %s", want, text)
		}
	}
}

// A plan that narrows the coordinator to nothing describes nothing either, and
// an empty list is not a missing capability.
func TestCapabilityNotesAreEmptyWhenTheCoordinatorMayRunNothing(t *testing.T) {
	plan := Plan{
		ResultProfile:      "research-step",
		DelegationContract: SpecialistDelegationContract,
		Tools:              []ToolPlan{{Control: "catalog", Tool: "http-probe"}},
	}
	plan.CoordinatorControls = coordinatorControls()
	if got := capabilityNotes(run{plan: plan}); len(got) != 0 {
		t.Fatalf("expected no capability notes, got %+v", got)
	}
}
