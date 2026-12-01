package exportcheck

import (
	"strings"
	"testing"
)

func TestControlInputsAreDeliveredInEachConversationFirstTurn(t *testing.T) {
	r := delegationTestRun(t)
	r.plan = controlInputsTestPlan()
	r.ConversationID = 0
	first, err := roundMessage(r)
	if err != nil || !strings.Contains(first, `"inputs":[`) || !strings.Contains(first, strings.Repeat("c", 64)) || !strings.Contains(first, FixedControlInputsContract) {
		t.Fatalf("first request did not deliver pinned inputs: %v %s", err, first)
	}
	r.ConversationID = 55
	followup, err := roundMessage(r)
	if err != nil || strings.Contains(followup, `"inputs":[`) || !strings.Contains(followup, `"available_controls"`) || !strings.Contains(followup, FixedControlInputsContract) {
		t.Fatalf("followup must retain controls and contract without repeating immutable bindings: %v %s", err, followup)
	}
	r.ConversationID = 0
	r.plan.ControlInputsContract = ""
	old, err := roundMessage(r)
	if err != nil || strings.Contains(old, `"inputs":[`) || strings.Contains(old, FixedControlInputsContract) {
		t.Fatalf("historical request received the new opt-in projection: %v %s", err, old)
	}
}
