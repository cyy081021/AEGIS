package coreb

import (
	"strings"
	"testing"

	"github.com/cyy081021/AEGIS/internal/agentconfig"
	"github.com/cyy081021/AEGIS/internal/agentruntime"
)

func TestSelectorPromptPinsPreserveHistoricalAssembly(t *testing.T) {
	snapshot := agentconfig.Snapshot{Profile: "test-selector", Version: 1}
	protocol := selectorJSONObjectProtocol()
	legacy, legacySystem, err := v2ProfileAtPolicy(snapshot, agentruntime.ContextSelection, protocol, 3)
	if err != nil {
		t.Fatal(err)
	}
	current, currentSystem, err := v2ProfileForProtocol(snapshot, agentruntime.ContextSelection, protocol)
	if err != nil {
		t.Fatal(err)
	}
	strict, strictSystem, err := v2Profile(snapshot, agentruntime.ContextSelection)
	if err != nil {
		t.Fatal(err)
	}
	if legacy.Policy.Version != 3 || legacy.Policy.SHA256 != "888d525ea6d43501e14e4163282385c46a055726df05bb039d9e2c6dedb96a79" ||
		legacy.Profile.Version != 2 || current.Policy.Version != 4 || current.Profile.Version != 3 ||
		strict.Policy != current.Policy || strict.Profile.Version != 1 ||
		legacy.Result != current.Result || strict.Result != current.Result || legacy.Protocol != current.Protocol {
		t.Fatalf("unexpected policy, profile or result pins: %#v %#v %#v", legacy, current, strict)
	}
	if !strings.HasPrefix(legacySystem, policyV3+"\n\n"+selectionJSONObjectPrompt()) ||
		strings.Contains(legacySystem, "context-selection-sufficiency@2") {
		t.Fatal("historical assembly drifted")
	}
	if !strings.HasPrefix(currentSystem, policyV4+"\n\n"+selectionJSONObjectPrompt()+selectionSufficiencyGuidanceV2) ||
		strings.Contains(currentSystem, "Research decisions require independent human review.") {
		t.Fatal("new JSON Object assembly did not use the narrower policy and guidance")
	}
	if !strings.HasPrefix(strictSystem, policyV4+"\n\n"+selectionPrompt) ||
		strings.Contains(strictSystem, "context-selection-sufficiency@2") {
		t.Fatal("the strict Selector's business prompt changed")
	}
	for _, rule := range []string{
		"Opposite clauses are enough to establish disagreement",
		"do not claim a verified conflict",
		"Without applicable precedence, record that gap",
		"known disagreement and the unresolved action separately as partial",
		"Cite it and update the action judgment",
		"Differences across editions alone are not a same-scope conflict",
	} {
		if !strings.Contains(currentSystem, rule) {
			t.Errorf("new guidance did not state %q", rule)
		}
	}
	if _, _, err := v2ProfileAtPolicy(snapshot, agentruntime.ContextSelection, protocol, 71); err == nil {
		t.Fatal("an unknown public policy version was accepted")
	}
}
