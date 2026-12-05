package exportcheck

import (
	"strings"
	"testing"
)

// transfer-divided-003: the specialist was asked to test the audit boundary and
// tried to derive its resource ID from an observation that compared two
// identities at once. That observation has no single response body, so the
// derivation was refused and the question stayed open. Nothing in the guidance
// said which observations can be a derivation source.
func TestResponseInputGuidanceSaysWhichObservationsCanBeASource(t *testing.T) {
	r := run{plan: Plan{Tools: []ToolPlan{
		{Control: "inspect_audit", Tool: "authz-matrix", ResponseInput: &HTTPResponseInput{Contract: HTTPResponseInputContract}},
	}}}
	got := responseInputGuidance(r)
	for _, want := range []string{"ONE raw HTTP response", "cannot be a derivation source"} {
		if !strings.Contains(got, want) {
			t.Fatalf("the guidance does not state %q: %s", want, got)
		}
	}
}

func TestResponseInputGuidanceIsEmptyWithoutAResponseInputControl(t *testing.T) {
	r := run{plan: Plan{Tools: []ToolPlan{{Control: "catalog", Tool: "http-probe"}}}}
	if got := responseInputGuidance(r); got != "" {
		t.Fatalf("expected no guidance, got %q", got)
	}
}
