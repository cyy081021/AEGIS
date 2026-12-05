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

// A response_input control substitutes only the resource ID. transfer-divided-002
// spent its one correctable refusal trying to reach an audit surface through a
// request control, because nothing said the path comes from the template.
func TestCapabilityNotesSayTheDerivedPathIsNotSelectable(t *testing.T) {
	plan := Plan{
		ResultProfile:      "research-step",
		DelegationContract: SpecialistDelegationContract,
		Tools: []ToolPlan{
			{Control: "inspect_item", Tool: "authz-matrix", ResponseInput: &HTTPResponseInput{Contract: HTTPResponseInputContract}},
			{Control: "catalog", Tool: "http-probe"},
		},
	}
	text := capabilityText(run{plan: plan})
	if !strings.Contains(text, "not selectable") {
		t.Fatalf("the derived-path limit is not stated: %s", text)
	}
	// A control with bound inputs must not be described as deriving anything.
	for _, line := range strings.Split(text, "\n") {
		if strings.Contains(line, `"catalog"`) && strings.Contains(line, "resource ID") {
			t.Fatalf("a bound-input control was described as deriving a request: %s", line)
		}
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
